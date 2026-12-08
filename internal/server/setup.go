package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/box"
	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/fe"
	"github.com/rithviknishad/care-seed/internal/setup"
	"github.com/rithviknishad/care-seed/internal/stack"
	"github.com/rithviknishad/care-seed/internal/webui"
)

// The setup API (plan 11 §4), under /_seed/setup/. Until the first account exists it is open to
// the first visitor, who claims it with a cookie (as in Home Assistant; there is no setup code,
// an accepted risk). After that, its calls need a Care superuser's access token.

const (
	claimCookie  = "seed_setup"
	claimIdle    = 15 * time.Minute
	handoffValid = 30 * time.Minute
)

type step struct {
	ID    string `json:"id"`
	State string `json:"state"` // pending, running, done, error
	Done  int    `json:"done,omitempty"`
	Total int    `json:"total,omitempty"`
}

type job struct {
	Steps []step             `json:"steps"`
	Error *setup.ScriptError `json:"error"`
	// Ready is true once Hello can sign its visitor in.
	Ready bool `json:"ready"`
}

type handoff struct {
	access, refresh, language, next string
	until                           time.Time
}

type setupAPI struct {
	mu       sync.Mutex
	claim    [32]byte // sha256 of the claimer's cookie; zero when nobody holds it
	lastSeen time.Time
	job      *job
	running  bool
	// password is kept in memory only, while the claim holds, so "Try again" needs no retyping.
	password  string
	handoff   *handoff
	authCache map[[32]byte]cachedUser
	migr      struct {
		at          time.Time
		done, total int
	}
	storage *storageJob // H2: the data disk being set up
	// caddyRestart is set while Caddy restarts for new certificates after H0 sets the clock.
	caddyRestart bool
}

type careUser struct {
	Username    string `json:"username"`
	FirstName   string `json:"first_name"`
	IsSuperuser bool   `json:"is_superuser"`
}

type cachedUser struct {
	user  careUser
	until time.Time
}

func newSetupAPI() *setupAPI { return &setupAPI{authCache: map[[32]byte]cachedUser{}} }

func (s *setupAPI) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /_seed/setup/state", s.getState)
	mux.HandleFunc("POST /_seed/setup/claim", s.postClaim)
	mux.HandleFunc("POST /_seed/setup/clock", s.claimed(s.postClock))
	mux.HandleFunc("GET /_seed/setup/disks", s.claimed(s.getDisks))
	mux.HandleFunc("POST /_seed/setup/storage", s.claimed(s.postStorage))
	mux.HandleFunc("GET /_seed/setup/templates", s.claimed(s.getTemplates))
	mux.HandleFunc("GET /_seed/setup/regions", s.claimed(s.getRegions))
	mux.HandleFunc("GET /_seed/setup/answers", s.claimed(s.getAnswers))
	mux.HandleFunc("PUT /_seed/setup/answers", s.claimed(s.putAnswers))
	mux.HandleFunc("POST /_seed/setup/apply", s.claimed(s.postApply))
	mux.HandleFunc("GET /_seed/setup/progress", s.claimed(s.getProgress))
	mux.HandleFunc("POST /_seed/setup/handoff", s.claimed(s.postHandoff))
	mux.HandleFunc("GET /_seed/setup/summary", s.superuser(s.getSummary))
	mux.HandleFunc("POST /_seed/setup/team", s.superuser(s.postTeam))
	mux.HandleFunc("POST /_seed/setup/finish", s.superuser(s.postFinish))
	mux.HandleFunc("GET /_seed/box/settings", s.superuser(s.getSettings))
	mux.HandleFunc("PUT /_seed/box/settings", s.superuser(s.putSettings))
}

// --- responses

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, errCode, message string) {
	writeJSON(w, code, map[string]any{"error": map[string]any{"code": errCode, "message": message}})
}

func invalid(w http.ResponseWriter, fields map[string]string) {
	writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": map[string]any{"code": "invalid", "fields": fields}})
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}

// --- the claim

func hashToken(t string) [32]byte { return sha256.Sum256([]byte(t)) }

// holds reports whether r carries the current claim. Call with s.mu held.
func (s *setupAPI) holds(r *http.Request) bool {
	c, err := r.Cookie(claimCookie)
	if err != nil || s.claim == [32]byte{} {
		return false
	}
	h := hashToken(c.Value)
	return subtle.ConstantTimeCompare(h[:], s.claim[:]) == 1
}

// lapsed reports whether the claim is free: nobody holds it, or its holder has gone quiet (and
// is not waiting for the setup to finish). Call with s.mu held.
func (s *setupAPI) lapsed() bool {
	return s.claim == [32]byte{} || (!s.running && s.handoff == nil && time.Since(s.lastSeen) > claimIdle)
}

// sameOrigin defends the cookie against other sites: a custom header forces a CORS preflight,
// and the Origin, when sent, must be this host.
func sameOrigin(r *http.Request) bool {
	if r.Method == http.MethodGet {
		return true
	}
	if r.Header.Get("X-Seed") != "1" {
		return false
	}
	o := r.Header.Get("Origin")
	return o == "" || strings.TrimPrefix(strings.TrimPrefix(o, "https://"), "http://") == r.Host
}

func (s *setupAPI) claimed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !sameOrigin(r) {
			fail(w, http.StatusForbidden, "origin", "This request did not come from Hello.")
			return
		}
		st, err := setup.Load()
		if err != nil {
			fail(w, http.StatusInternalServerError, "state", err.Error())
			return
		}
		if st.Phase == setup.Done || st.Phase == "" {
			fail(w, http.StatusGone, "closed", "Care is set up. Sign in to Care.")
			return
		}
		s.mu.Lock()
		ok := s.holds(r)
		if ok {
			s.lastSeen = time.Now()
		}
		s.mu.Unlock()
		if !ok {
			fail(w, http.StatusForbidden, "not_claimed", "Start again from the first screen.")
			return
		}
		h(w, r)
	}
}

func (s *setupAPI) postClaim(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		fail(w, http.StatusForbidden, "origin", "This request did not come from Hello.")
		return
	}
	st, _ := setup.Load()
	if !st.HelloOpen() {
		fail(w, http.StatusGone, "closed", "Care is set up. Sign in to Care.")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.holds(r) {
		s.lastSeen = time.Now()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		return
	}
	if !s.lapsed() {
		fail(w, http.StatusConflict, "claimed", "Someone else is setting up this box.")
		return
	}
	var b [32]byte
	rand.Read(b[:])
	token := hex.EncodeToString(b[:])
	s.claim, s.lastSeen, s.job, s.password = hashToken(token), time.Now(), nil, ""
	http.SetCookie(w, &http.Cookie{
		Name: claimCookie, Value: token, Path: "/_seed/setup",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// reset frees the claim ("care setup reset" on the box).
func (s *setupAPI) reset(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	s.claim, s.job, s.handoff, s.password = [32]byte{}, nil, nil, ""
	s.mu.Unlock()
	st, _ := setup.Load()
	if st.Phase == setup.Applying || st.Phase == setup.Ready {
		st.Phase = setup.Open
		st.Save()
		setup.SyncHello(st)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// --- open endpoints

func (s *setupAPI) getState(w http.ResponseWriter, r *http.Request) {
	st, err := setup.Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, "state", err.Error())
		return
	}
	cfg, _ := config.Load()
	_, addrs, _ := stack.Addresses(cfg)
	urls := make([]string, 0, len(addrs))
	for _, a := range addrs {
		if a != "localhost" {
			urls = append(urls, "https://"+a)
		}
	}
	s.mu.Lock()
	claimed, you := !s.lapsed(), s.holds(r)
	var storage map[string]any
	if s.storage != nil {
		storage = s.storage.snapshot()
	}
	restarting := s.caddyRestart
	s.mu.Unlock()
	clock := clockState(r.Context())
	clock["restarting"] = restarting
	phase := st.Phase
	if phase == "" {
		phase = setup.Open
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"state":     phase,
		"claimed":   claimed,
		"you":       you,
		"care":      map[string]any{"ready": stack.CareReady(r.Context())},
		"addresses": urls,
		"assistant": st.Assistant,
		"board":     boardState(),
		"clock":     clock,
		"storage":   storage,
	})
}

func (s *setupAPI) getTemplates(w http.ResponseWriter, r *http.Request) {
	var list []map[string]any
	for _, t := range setup.Templates() {
		rooms, beds := t.LocationNames()
		preview := []string{plural(len(t.Departments), "department"), plural(len(rooms), "room")}
		if len(beds) > 0 {
			preview[1] += ", " + plural(len(beds), "bed")
		}
		if n := len(t.Forms()); n > 0 {
			preview = append(preview, plural(n, "form"))
		}
		meds := plural(len(t.Medicines()), "medicine")
		if t.Prices {
			meds += " with prices"
		}
		preview = append(preview, meds)
		list = append(list, map[string]any{
			"id": t.ID, "label": t.Label, "noun": t.Noun, "summary": t.Summary, "icon": t.Icon,
			"placeholder": t.Facility.Placeholder, "preview": preview,
		})
	}
	writeJSON(w, http.StatusOK, list)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func (s *setupAPI) getRegions(w http.ResponseWriter, r *http.Request) {
	rg := setup.Region()
	type state struct {
		Name      string   `json:"name"`
		Districts []string `json:"districts"`
	}
	states := make([]state, 0, len(rg.States))
	for _, st := range rg.States {
		states = append(states, state{st.Name, st.Districts})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"country": "IN", "country_name": rg.Country, "phone_prefix": "+91",
		"pincode_pattern": rg.PincodePattern, "states": states,
	})
}

func (s *setupAPI) getAnswers(w http.ResponseWriter, r *http.Request) {
	a, err := setup.LoadAnswers()
	if err != nil {
		fail(w, http.StatusInternalServerError, "answers", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"answers": a})
}

func (s *setupAPI) putAnswers(w http.ResponseWriter, r *http.Request) {
	var a setup.Answers
	if err := readJSON(r, &a); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	a.Normalize()
	if e := a.Check(false); len(e) > 0 {
		invalid(w, e)
		return
	}
	if err := a.Save(); err != nil {
		fail(w, http.StatusInternalServerError, "answers", err.Error())
		return
	}
	// The error-reports question comes while Care is being set up: apply it at once.
	if a.ErrorReports != nil {
		if err := setErrorReports(*a.ErrorReports); err != nil {
			fail(w, http.StatusInternalServerError, "config", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"answers": a, "fields": map[string]string{}})
}

// setErrorReports saves the choice in config.yaml and rewrites the web app's runtime-env.js.
func setErrorReports(on bool) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if cfg.SendsErrorReports() != on {
		cfg.ErrorReports = &on
		if err := cfg.Save(); err != nil {
			return err
		}
	}
	if d := fe.Current(); d != "" {
		_, err = box.WriteRuntimeEnv(cfg, d)
	}
	return err
}

func (s *setupAPI) postApply(w http.ResponseWriter, r *http.Request) {
	if board.Load().DiskState() == board.DiskNeeded {
		fail(w, http.StatusConflict, "needs_disk", "Choose the disk for Care's data first.")
		return
	}
	var body struct {
		Password string `json:"password"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	a, err := setup.LoadAnswers()
	if err != nil {
		fail(w, http.StatusInternalServerError, "answers", err.Error())
		return
	}
	a.Normalize()
	e := a.Check(true)
	if body.Password == "" {
		s.mu.Lock()
		body.Password = s.password
		s.mu.Unlock()
	}
	if msg := setup.CheckPassword(body.Password, a.Account); msg != "" {
		e["account.password"] = msg
	}
	if len(e) > 0 {
		invalid(w, e)
		return
	}
	st, _ := setup.Load()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running || st.Phase == setup.Ready {
		writeJSON(w, http.StatusAccepted, map[string]any{"job": "apply"})
		return
	}
	st.Phase = setup.Applying
	if err := st.Save(); err != nil {
		fail(w, http.StatusInternalServerError, "state", err.Error())
		return
	}
	s.job = &job{Steps: []step{{"database", "pending", 0, 0}, {"migrate", "pending", 0, 0}, {"clinic", "pending", 0, 0}, {"signin", "pending", 0, 0}}}
	s.running, s.password = true, body.Password
	go s.apply(a, body.Password)
	writeJSON(w, http.StatusAccepted, map[string]any{"job": "apply"})
}

func (s *setupAPI) setStep(id, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job == nil {
		return
	}
	for i := range s.job.Steps {
		if s.job.Steps[i].ID == id {
			s.job.Steps[i].State = state
		}
	}
}

// apply waits for Care, runs the setup script, and readies the hand-off.
func (s *setupAPI) apply(a setup.Answers, password string) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Minute)
	defer cancel()
	failWith := func(e *setup.ScriptError) {
		log.Printf("setup: %s %s", e.Message, e.Details)
		s.mu.Lock()
		s.running = false
		if s.job != nil {
			s.job.Error = e
			for i := range s.job.Steps {
				if s.job.Steps[i].State == "running" {
					s.job.Steps[i].State = "error"
				}
			}
		}
		s.mu.Unlock()
		if st, err := setup.Load(); err == nil && st.Phase == setup.Applying {
			st.Phase = setup.Open
			st.Save()
		}
	}

	// On a box made from an image: the box account "care", to sign in to the box over SSH.
	if err := board.SetUpAccount(ctx, password, a.Box.UsesPassword(), a.Box.SSHKey); err != nil {
		log.Printf("setup: the box account: %v", err)
	}

	s.setStep("database", "running")
	s.setStep("migrate", "running")
	for !stack.CareReady(ctx) {
		if stack.Healthy(ctx, "care-db") {
			s.setStep("database", "done")
		}
		select {
		case <-ctx.Done():
			failWith(&setup.ScriptError{Message: "Care did not get ready in time.", Details: "See: sudo care logs"})
			return
		case <-time.After(3 * time.Second):
		}
	}
	s.setStep("database", "done")
	s.setStep("migrate", "done")

	t := setup.Get(a.Template)
	in := setup.Input{Mode: "apply", Template: t, Answers: &a, Password: password, Aliases: setup.Region().Aliases(a.Facility.State)}
	s.setStep("clinic", "running")
	raw, err := setup.Run(ctx, in, func(id, state string) {
		if id == "clinic" && state == "done" {
			s.setStep("clinic", "done")
			s.setStep("signin", "running")
		}
	})
	if err != nil {
		e, ok := setup.IsScriptError(err)
		if !ok {
			e = &setup.ScriptError{Message: "Something went wrong while setting up Care.", Details: err.Error()}
		}
		failWith(e)
		return
	}
	var res struct {
		Facility struct{ ID, Name string } `json:"facility"`
		District string                    `json:"district"`
		Access   string                    `json:"access"`
		Refresh  string                    `json:"refresh"`
	}
	if err := json.Unmarshal(raw, &res); err != nil || res.Access == "" {
		failWith(&setup.ScriptError{Message: "The setup script gave an answer Hello does not understand.", Details: fmt.Sprint(err)})
		return
	}

	st, _ := setup.Load()
	st.Phase, st.Assistant, st.Template, st.District = setup.Ready, "pending", t.ID, res.District
	st.Facility.ID, st.Facility.Name = res.Facility.ID, res.Facility.Name
	st.ReadyAt = time.Now().UTC()
	if err := st.Save(); err != nil {
		failWith(&setup.ScriptError{Message: "Could not save the setup.", Details: err.Error()})
		return
	}
	setup.SyncHello(st)
	// The solution's settings and the district go into the web app's runtime-env.js.
	if cfg, err := config.Load(); err == nil {
		if _, err := box.WriteRuntimeEnv(cfg, fe.Current()); err != nil {
			log.Printf("setup: writing runtime-env.js: %v", err)
		}
	}

	next := "/facility/" + res.Facility.ID + "/overview"
	if webui.Plug() != nil {
		next = "/admin/seed/welcome"
	}
	s.mu.Lock()
	s.handoff = &handoff{access: res.Access, refresh: res.Refresh, language: a.Language, next: next, until: time.Now().Add(handoffValid)}
	s.running, s.password = false, ""
	if s.job != nil {
		s.setStepLocked("signin", "done")
		s.job.Ready = true
	}
	s.mu.Unlock()
	log.Printf("setup: %s is set up", res.Facility.Name)
}

func (s *setupAPI) setStepLocked(id, state string) {
	for i := range s.job.Steps {
		if s.job.Steps[i].ID == id {
			s.job.Steps[i].State = state
		}
	}
}

func (s *setupAPI) getProgress(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	var j job
	if s.job != nil {
		j = *s.job
		j.Steps = append([]step(nil), s.job.Steps...)
	}
	s.mu.Unlock()
	if j.Steps == nil {
		fail(w, http.StatusNotFound, "no_job", "Nothing is being set up. Enter your password again.")
		return
	}
	for i := range j.Steps {
		if j.Steps[i].ID == "migrate" && j.Steps[i].State == "running" {
			j.Steps[i].Done, j.Steps[i].Total = s.migrations(r.Context())
		}
	}
	writeJSON(w, http.StatusOK, j)
}

// migrations counts the migrations beat has applied (its "Applying …" lines) against the number
// of migration files in the Care image. Either may be 0 when unknown.
func (s *setupAPI) migrations(ctx context.Context) (done, total int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.migr.at) < 2*time.Second {
		return s.migr.done, s.migr.total
	}
	s.migr.at = time.Now()
	if s.migr.total == 0 {
		out, err := exec.CommandContext(ctx, "podman", "exec", "care-beat", "sh", "-c",
			`find /app -path '*/migrations/[0-9]*.py' -not -path '*/.venv/*' | wc -l`).Output()
		if err == nil {
			s.migr.total, _ = strconv.Atoi(strings.TrimSpace(string(out)))
		}
	}
	out, err := exec.CommandContext(ctx, "journalctl", "-u", "care-beat.service", "-o", "cat", "--no-pager", "-g", "^  Applying ").Output()
	if err == nil {
		s.migr.done = strings.Count(string(out), "Applying ")
	}
	if s.migr.done > s.migr.total {
		s.migr.total = 0
	}
	return s.migr.done, s.migr.total
}

func (s *setupAPI) postHandoff(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	h := s.handoff
	if h != nil && time.Now().Before(h.until) {
		s.handoff, s.claim, s.job = nil, [32]byte{}, nil
	}
	s.mu.Unlock()
	if h == nil || time.Now().After(h.until) {
		fail(w, http.StatusGone, "expired", "Sign in to Care with your username and password.")
		return
	}
	st, _ := setup.Load()
	st.Phase = setup.Done
	st.Save()
	// Care holds the answers now.
	setup.RemoveAnswers()
	http.SetCookie(w, &http.Cookie{Name: claimCookie, Path: "/_seed/setup", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode})
	writeJSON(w, http.StatusOK, map[string]any{"access": h.access, "refresh": h.refresh, "language": h.language, "next": h.next})
}

// tick closes a hand-off nobody took, and Hello with it.
func (s *setupAPI) tick() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.handoff != nil && time.Now().After(s.handoff.until) {
		s.handoff, s.claim = nil, [32]byte{}
	}
	idle := s.handoff == nil && !s.running
	st, err := setup.Load()
	if err != nil {
		return
	}
	// A ready box whose tokens are gone (expired, or the agent restarted) is done: its operator
	// signs in to Care with the password they chose.
	if st.Phase == setup.Ready && idle {
		st.Phase = setup.Done
		st.Save()
	}
	if st.Phase == setup.Done {
		setup.RemoveAnswers()
	}
	if st.Phase == setup.Applying && idle {
		st.Phase = setup.Open
		st.Save()
	}
}

// --- endpoints for Care's superusers (the Setup Assistant and "This box")

func (s *setupAPI) superuser(h func(http.ResponseWriter, *http.Request, careUser)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || token == "" {
			fail(w, http.StatusUnauthorized, "unauthorized", "Sign in to Care first.")
			return
		}
		u, err := s.careUser(r.Context(), token)
		if err != nil {
			fail(w, http.StatusUnauthorized, "unauthorized", "Sign in to Care again.")
			return
		}
		if !u.IsSuperuser {
			fail(w, http.StatusForbidden, "forbidden", "Only Care's administrators can do this.")
			return
		}
		h(w, r, u)
	}
}

var errUnauthorized = errors.New("unauthorized")

// careUser asks Care who holds token, and remembers the answer for a minute.
func (s *setupAPI) careUser(ctx context.Context, token string) (careUser, error) {
	key := hashToken(token)
	s.mu.Lock()
	c, ok := s.authCache[key]
	if len(s.authCache) > 1000 {
		s.authCache = map[[32]byte]cachedUser{}
	}
	s.mu.Unlock()
	if ok && time.Now().Before(c.until) {
		return c.user, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, stack.CareURL+"/api/v1/users/getcurrentuser/", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return careUser{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return careUser{}, errUnauthorized
	}
	var u careUser
	if err := json.NewDecoder(resp.Body).Decode(&u); err != nil {
		return careUser{}, err
	}
	s.mu.Lock()
	s.authCache[key] = cachedUser{u, time.Now().Add(time.Minute)}
	s.mu.Unlock()
	return u, nil
}

func (s *setupAPI) getSummary(w http.ResponseWriter, r *http.Request, u careUser) {
	st, _ := setup.Load()
	t := setup.Get(st.Template)
	if t == nil {
		fail(w, http.StatusNotFound, "not_set_up", "This box was not set up with Hello.")
		return
	}
	rooms, beds := t.LocationNames()
	depts := []string{}
	for _, d := range t.Departments {
		depts = append(depts, d.Name)
	}
	type role struct {
		Key        string `json:"key"`
		Label      string `json:"label"`
		Department string `json:"department"`
	}
	roles := []role{}
	for _, r := range t.Roles {
		roles = append(roles, role{r.Key, r.Label, t.Department(r.Department)})
	}
	cfg, _ := config.Load()
	name, addrs, ip := stack.Addresses(cfg)
	finish := map[string]any{}
	for k, a := range map[string]setup.Action{"primary": t.Finish.Primary, "secondary": t.Finish.Secondary} {
		finish[k] = map[string]string{"label": a.Label, "icon": a.Icon, "path": strings.ReplaceAll(a.Path, "{facility}", st.Facility.ID)}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"first_name":  u.FirstName,
		"facility":    st.Facility,
		"assistant":   st.Assistant,
		"template":    map[string]any{"id": t.ID, "label": t.Label, "noun": t.Noun, "prices": t.Prices},
		"departments": depts,
		"rooms":       rooms,
		"beds":        beds,
		"forms":       t.Forms(),
		"medicines":   t.Medicines(),
		"settings":    t.Settings,
		"roles":       roles,
		"finish":      finish,
		"name":        name,
		"ip":          ip,
		"addresses":   addrs,
	})
}

func (s *setupAPI) postTeam(w http.ResponseWriter, r *http.Request, u careUser) {
	var body struct {
		Members []setup.Member `json:"members"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	st, _ := setup.Load()
	t := setup.Get(st.Template)
	if t == nil || st.Facility.ID == "" {
		fail(w, http.StatusConflict, "not_set_up", "This box was not set up with Hello.")
		return
	}
	if len(body.Members) == 0 || len(body.Members) > 50 {
		fail(w, http.StatusBadRequest, "bad_request", "Add 1 to 50 people at a time.")
		return
	}
	e := map[string]string{}
	seen := map[string]int{}
	for i := range body.Members {
		m := &body.Members[i]
		m.FirstName, m.LastName = strings.TrimSpace(m.FirstName), strings.TrimSpace(m.LastName)
		m.Phone = setup.Phone(m.Phone)
		at := fmt.Sprintf("members.%d.", i)
		if m.FirstName == "" {
			e[at+"first_name"] = "Enter at least a first name."
		}
		known := false
		for _, r := range t.Roles {
			known = known || r.Key == m.Role
		}
		if !known {
			e[at+"role"] = "Choose a role."
		}
		switch j, dup := seen[m.Phone]; {
		case !setup.IsMobile(m.Phone):
			e[at+"phone"] = "Enter a 10-digit mobile number."
		case dup:
			e[at+"phone"] = "Already used for " + body.Members[j].FirstName + ". Each person needs their own number."
		default:
			seen[m.Phone] = i
		}
		if m.Gender != "" && m.Gender != "female" && m.Gender != "male" && m.Gender != "transgender" && m.Gender != "non_binary" {
			e[at+"gender"] = "Choose one of the options."
		}
	}
	if len(e) > 0 {
		invalid(w, e)
		return
	}
	raw, err := setup.Run(r.Context(), setup.Input{Mode: "team", Template: t, Facility: st.Facility.ID, Members: body.Members, Actor: u.Username}, nil)
	if err != nil {
		se, ok := setup.IsScriptError(err)
		if ok && se.Field != "" {
			invalid(w, map[string]string{se.Field: se.Message})
			return
		}
		if ok {
			log.Printf("setup team: %s %s", se.Message, se.Details)
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": map[string]any{"code": "script", "message": se.Message, "details": se.Details}})
			return
		}
		fail(w, http.StatusInternalServerError, "script", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(raw)
}

func (s *setupAPI) postFinish(w http.ResponseWriter, r *http.Request, u careUser) {
	st, _ := setup.Load()
	st.Assistant = "done"
	if err := st.Save(); err != nil {
		fail(w, http.StatusInternalServerError, "state", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"assistant": "done"})
}

func (s *setupAPI) getSettings(w http.ResponseWriter, r *http.Request, u careUser) {
	cfg, err := config.Load()
	if err != nil {
		fail(w, http.StatusInternalServerError, "config", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"error_reports": cfg.SendsErrorReports()})
}

func (s *setupAPI) putSettings(w http.ResponseWriter, r *http.Request, u careUser) {
	var body struct {
		ErrorReports *bool `json:"error_reports"`
	}
	if err := readJSON(r, &body); err != nil || body.ErrorReports == nil {
		fail(w, http.StatusBadRequest, "bad_request", "Say whether to send error reports.")
		return
	}
	if err := setErrorReports(*body.ErrorReports); err != nil {
		fail(w, http.StatusInternalServerError, "config", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"error_reports": *body.ErrorReports})
}
