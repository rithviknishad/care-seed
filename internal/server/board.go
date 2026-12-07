package server

import (
	"context"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rithviknishad/care-seed/internal/board"
	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/pki"
	"github.com/rithviknishad/care-seed/internal/stack"
)

// Hello's board screens (plan 11 §6): H0 sets the box's clock from the browser when the box has
// no clock of its own and no network time, and H2 sets up the data disk of a board whose boot disk
// stays read-only.

// clockSkew is how far the box's clock may be from the browser's before Hello asks (H0).
const clockSkew = 5 * time.Minute

// storageJob is H2's work: erase the disk, move Care onto it, restart the box.
type storageJob struct {
	mu    sync.Mutex
	Disk  string `json:"disk"`
	Steps []step `json:"steps"`
	Error string `json:"error,omitempty"`
}

func (j *storageJob) set(id, state string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	for i := range j.Steps {
		switch {
		case j.Steps[i].ID == id:
			j.Steps[i].State = state
		case state == "running" && j.Steps[i].State == "running":
			j.Steps[i].State = "done"
		}
	}
}

func (j *storageJob) fail(err error) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.Error = err.Error()
	for i := range j.Steps {
		if j.Steps[i].State == "running" {
			j.Steps[i].State = "error"
		}
	}
}

func (j *storageJob) failed() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.Error != ""
}

func (j *storageJob) snapshot() map[string]any {
	j.mu.Lock()
	defer j.mu.Unlock()
	return map[string]any{"disk": j.Disk, "steps": append([]step(nil), j.Steps...), "error": j.Error}
}

// boardState is the board part of GET /state.
func boardState() map[string]any {
	b := board.Load()
	disk := b.DiskState()
	return map[string]any{"profile": b.ID, "name": b.Name, "storage": b.Storage, "disk": disk, "needs_disk": disk == board.DiskNeeded}
}

// ntpSynced reports whether the system clock is synchronised to network time.
func ntpSynced(ctx context.Context) bool {
	out, err := host.Run(ctx, "timedatectl", "show", "-p", "NTPSynchronized", "--value")
	return err == nil && strings.TrimSpace(out) == "yes"
}

func clockState(ctx context.Context) map[string]any {
	return map[string]any{"synced": ntpSynced(ctx), "unix_ms": time.Now().UnixMilli()}
}

func (s *setupAPI) getDisks(w http.ResponseWriter, r *http.Request) {
	if board.Load().DiskState() != board.DiskNeeded {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	disks, err := board.Disks(r.Context())
	if err != nil {
		fail(w, http.StatusInternalServerError, "disks", err.Error())
		return
	}
	list := make([]map[string]any, 0, len(disks))
	for _, d := range disks {
		list = append(list, map[string]any{
			"id": d.ID, "size_bytes": d.Size, "model": d.Model, "transport": d.Transport,
			"has_partitions": d.HasPartitions, "small": d.Size < board.WarnDisk,
		})
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *setupAPI) postStorage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DiskID string `json:"disk_id"`
		Erase  bool   `json:"erase"`
	}
	if err := readJSON(r, &body); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	if !body.Erase {
		invalid(w, map[string]string{"disk.erase": "Tick the box to confirm that you want to erase this disk."})
		return
	}
	if board.Load().DiskState() != board.DiskNeeded {
		fail(w, http.StatusConflict, "no_disk_needed", "This box already has its data disk.")
		return
	}
	s.mu.Lock()
	if s.storage != nil && !s.storage.failed() {
		s.mu.Unlock()
		writeJSON(w, http.StatusAccepted, map[string]any{"job": "storage"})
		return
	}
	j := &storageJob{Disk: body.DiskID, Steps: []step{{ID: "erase", State: "pending"}, {ID: "copy", State: "pending"}, {ID: "restart", State: "pending"}}}
	s.storage = j
	s.mu.Unlock()
	go attachDisk(j)
	writeJSON(w, http.StatusAccepted, map[string]any{"job": "storage"})
}

// attachDisk sets the disk up, then restarts the box: from then on the boot disk is read-only and
// Care starts from its data disk.
func attachDisk(j *storageJob) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	log.Printf("storage: setting up %s as Care's data disk", j.Disk)
	if err := board.Attach(ctx, j.Disk, func(id string) { j.set(id, "running") }); err != nil {
		log.Printf("storage: %v", err)
		j.fail(err)
		return
	}
	// Hello sees "restart" running, then loses the box for a minute.
	time.Sleep(3 * time.Second)
	units := []string{"care.target"}
	for _, c := range stack.Containers {
		units = append(units, "care-"+c+".service")
	}
	stack.Systemctl(ctx, append([]string{"stop"}, units...)...)
	board.Forget(ctx)
	log.Printf("storage: done; restarting the box")
	if err := stack.Systemctl(ctx, "reboot"); err != nil {
		j.fail(fmt.Errorf("the disk is ready, but the box did not restart: %w. Restart it (unplug it for a moment)", err))
	}
}

// postClock sets the box's clock from the browser's (H0), when the box has no network time and its
// clock is off by more than clockSkew. Caddy's certificates were made with the wrong time: it makes
// new ones.
func (s *setupAPI) postClock(w http.ResponseWriter, r *http.Request) {
	var body struct {
		UnixMS int64 `json:"unix_ms"`
	}
	if err := readJSON(r, &body); err != nil || body.UnixMS <= 0 {
		fail(w, http.StatusBadRequest, "bad_request", "unix_ms is missing")
		return
	}
	if ntpSynced(r.Context()) {
		writeJSON(w, http.StatusOK, map[string]any{"synced": true, "changed": false})
		return
	}
	want := time.UnixMilli(body.UnixMS)
	if math.Abs(float64(time.Until(want))) < float64(clockSkew) {
		writeJSON(w, http.StatusOK, map[string]any{"synced": false, "changed": false})
		return
	}
	if err := setClock(r.Context(), want); err != nil {
		fail(w, http.StatusInternalServerError, "clock", err.Error())
		return
	}
	log.Printf("clock: set from the browser to %s", want.UTC().Format(time.RFC3339))
	// A root certificate made while the clock ran ahead would not be valid yet: make it again
	// (nobody trusts it yet; Hello's trust step comes later).
	if c, err := pki.Load(); err == nil && c.NotBefore.After(time.Now()) {
		os.Remove(paths.P(paths.CACert))
		os.Remove(paths.P(paths.CAKey))
		pki.Ensure(host.Hostname())
	}
	// Caddy's intermediate and leaf certificates carry the old time: let it make new ones. Hello
	// waits for clock.restarting to clear before it loads the page again.
	s.mu.Lock()
	s.caddyRestart = true
	s.mu.Unlock()
	go func() {
		time.Sleep(time.Second)
		ctx := context.Background()
		os.RemoveAll(filepath.Join(paths.P(paths.CaddyData), "caddy/certificates/local"))
		for _, f := range []string{"intermediate.crt", "intermediate.key"} {
			os.Remove(filepath.Join(paths.P(paths.CaddyData), "caddy/pki/authorities/local", f))
		}
		if err := stack.Systemctl(ctx, "restart", "care-caddy.service"); err != nil {
			log.Printf("clock: restarting Caddy: %v", err)
		}
		time.Sleep(2 * time.Second) // Caddy listens a moment after its container starts
		s.mu.Lock()
		s.caddyRestart = false
		s.mu.Unlock()
	}()
	saveClock()
	writeJSON(w, http.StatusOK, map[string]any{"synced": false, "changed": true})
}

func setClock(ctx context.Context, t time.Time) error {
	_, err := host.Run(ctx, "date", "-u", "-s", "@"+fmt.Sprint(t.Unix()))
	return err
}

// The last time a read-only box saw, kept on its data disk: its RAM root forgets the OS's own copy
// (fake-hwclock, timesyncd) at every start, and boards like the Radxa ZERO 3E have no clock that
// runs while they are off.
var clockFile = paths.Var + "/clock"

// keepsClock reports whether this box keeps its own clock file.
func keepsClock() bool {
	b := board.Load()
	return b.ReadOnlyRoot() && b.DiskState() == board.DiskOK
}

func saveClock() {
	if keepsClock() {
		files.Write(paths.P(clockFile), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644)
	}
}

// restoreClock moves the clock forward to the last time this box saw, when it starts behind it and
// network time has not set it.
func restoreClock(ctx context.Context) {
	if !keepsClock() || ntpSynced(ctx) {
		return
	}
	b, err := os.ReadFile(paths.P(clockFile))
	if err != nil {
		return
	}
	last, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	if err != nil || !time.Now().Before(last) {
		return
	}
	if err := setClock(ctx, last); err == nil {
		log.Printf("clock: moved forward to %s, the last time this box saw", last.Format(time.RFC3339))
	}
}
