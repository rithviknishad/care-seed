// Package server is "care serve": the agent behind Caddy at /_seed/. It answers on a unix
// socket only, and keeps the box's addresses, buckets and the starting page current.
package server

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/box"
	"github.com/rithviknishad/care-seed/internal/buildinfo"
	"github.com/rithviknishad/care-seed/internal/config"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/pki"
	"github.com/rithviknishad/care-seed/internal/setup"
	"github.com/rithviknishad/care-seed/internal/stack"
	"github.com/rithviknishad/care-seed/internal/state"
	"github.com/rithviknishad/care-seed/internal/webui"
)

//go:embed web
var web embed.FS

var pages = template.Must(template.ParseFS(web, "web/*.html"))

// Serve runs until ctx ends.
func Serve(ctx context.Context) error {
	if err := os.MkdirAll(paths.P(paths.Run), 0o755); err != nil {
		return err
	}
	sock := paths.P(paths.Socket)
	os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		return err
	}
	os.Chmod(sock, 0o660)

	api := newSetupAPI()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_seed/ca.crt", caCert)
	mux.HandleFunc("GET /_seed/ca.mobileconfig", caProfile)
	mux.HandleFunc("GET /_seed/starting", page("starting.html"))
	mux.HandleFunc("GET /_seed/{$}", page("box.html"))
	mux.HandleFunc("GET /_seed/api/status", status)
	static, _ := fs.Sub(web, "web")
	mux.Handle("GET /_seed/static/", http.StripPrefix("/_seed/", http.FileServerFS(static)))
	// Hello (the welcome before Care) and the care_seed_fe plug (inside Care), built from web/.
	mux.Handle("GET /_seed/hello/", spa(webui.Hello(), "/_seed/hello/"))
	mux.Handle("GET /_seed/hello", http.RedirectHandler("/_seed/hello/", http.StatusFound))
	mux.Handle("GET /_seed/trust", spa(webui.Hello(), "/_seed/trust"))
	mux.Handle("GET /_seed/plug/", plugFiles(webui.Plug()))
	mux.HandleFunc("GET /_seed/plug/solution.json", solution)
	api.routes(mux)
	// Not under /_seed/, so Caddy never forwards it: only "care setup reset" on the box calls it.
	mux.HandleFunc("POST /local/setup/reset", api.reset)

	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	restoreClock(ctx)
	go watch(ctx, api)
	go func() {
		<-ctx.Done()
		sh, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sh)
	}()
	log.Printf("care-seed %s serving on %s", buildinfo.Version, sock)
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// watch keeps the box consistent: the starting page while Care is not ready, Hello until the
// first account exists, the buckets, and Caddy's addresses when DHCP moves the box.
func watch(ctx context.Context, api *setupAPI) {
	bucketsOK := false
	var lastCheck, lastBucketLog time.Time
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		ready := stack.CareReady(ctx)
		box.SetStarting(!ready)
		api.tick()
		if st, err := setup.Begin(ctx); err == nil {
			setup.SyncHello(st)
		}
		if !bucketsOK && ready {
			err := ensureBuckets(ctx)
			bucketsOK = err == nil
			if err != nil && time.Since(lastBucketLog) > time.Minute {
				log.Printf("buckets: %v", err)
				lastBucketLog = time.Now()
			}
		}
		if time.Since(lastCheck) > time.Minute {
			lastCheck = time.Now()
			saveClock()
			if err := refreshAddresses(ctx); err != nil {
				log.Printf("addresses: %v", err)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func ensureBuckets(ctx context.Context) error {
	sec, err := config.LoadSecrets()
	if err != nil {
		return err
	}
	s3 := stack.S3{Endpoint: "http://127.0.0.1:7070", AccessKey: sec["BUCKET_KEY"], Secret: sec["BUCKET_SECRET"], Region: stack.Region}
	if err := s3.EnsureBuckets(ctx); err != nil {
		return err
	}
	log.Printf("buckets ready")
	return nil
}

// refreshAddresses re-renders the Caddyfile (only it depends on the LAN IPs) and reloads Caddy
// when it changed.
func refreshAddresses(ctx context.Context) error {
	b, err := box.Load()
	if err != nil || len(b.State.Current.Images) == 0 {
		return err
	}
	out, err := stack.Render(stack.NewModel(b.Cfg, b.State.Current, host.MemoryMB()))
	if err != nil {
		return err
	}
	caddyfile := paths.CaddyDir + "/Caddyfile"
	changed, err := stack.Write(map[string][]byte{caddyfile: out[caddyfile]})
	if err != nil || len(changed) == 0 {
		return err
	}
	log.Printf("addresses changed; reloading Caddy")
	return stack.ReloadCaddy(ctx)
}

func caCert(w http.ResponseWriter, r *http.Request) {
	c, err := pki.Load()
	if err != nil {
		http.Error(w, "no root certificate yet", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="care-%s.crt"`, host.Hostname()))
	w.Header().Set("Cache-Control", "no-store")
	w.Write(pki.DER(c))
}

// Status is what the box page and "care status" show.
type Status struct {
	Version     string       `json:"version"`
	Name        string       `json:"name"`
	Addresses   []string     `json:"addresses"`
	Ready       bool         `json:"ready"`
	Setup       setup.Phase  `json:"setup"`
	Current     state.Pins   `json:"current"`
	Available   bool         `json:"update_available"`
	BackupAt    time.Time    `json:"backup_at,omitzero"`
	UpdatedAt   time.Time    `json:"updated_at,omitzero"`
	Units       []stack.Unit `json:"units"`
	Fingerprint string       `json:"ca_fingerprint,omitempty"`
}

// CurrentStatus collects the status.
func CurrentStatus(ctx context.Context) Status {
	s := Status{Version: buildinfo.Version}
	b, err := box.Load()
	if err == nil {
		s.Name, s.Addresses, _ = stack.Addresses(b.Cfg)
		s.Current = b.State.Current
		s.Available = b.State.Available != nil
		s.BackupAt, s.UpdatedAt = b.State.BackupAt, b.State.UpdatedAt
	}
	if st, err := setup.Load(); err == nil {
		s.Setup = st.Phase
	}
	s.Ready = stack.CareReady(ctx)
	s.Units = stack.Units(ctx)
	if c, err := pki.Load(); err == nil {
		s.Fingerprint = pki.Fingerprint(c)
	}
	return s
}

func status(w http.ResponseWriter, r *http.Request) {
	s := CurrentStatus(r.Context())
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(s)
}

func page(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := CurrentStatus(r.Context())
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if name == "starting.html" {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		data := map[string]any{"S": s, "Host": host, "Short": shortDigest}
		if err := pages.ExecuteTemplate(w, name, data); err != nil {
			log.Printf("page %s: %v", name, err)
		}
	}
}

func shortDigest(ref string) string {
	if i := strings.Index(ref, "sha256:"); i >= 0 && len(ref) >= i+19 {
		return ref[i+7 : i+19]
	}
	return ref
}
