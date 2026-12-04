package stack

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rithviknishad/care-seed/internal/host"
)

// CareURL is where the agent reaches the API (published on loopback only).
const CareURL = "http://127.0.0.1:9000"

// CareReady reports whether Care is ready: the API answers its ping, beat has migrated the
// database (the API can answer while migrations still run), and podman has seen both healthy
// (which is when systemd reports their units active).
func CareReady(ctx context.Context) bool {
	return apiAnswers(ctx) && Healthy(ctx, "care-beat") && Healthy(ctx, "care-api")
}

// Healthy reports whether podman's last health check of a container passed.
func Healthy(ctx context.Context, container string) bool {
	out, err := host.Run(ctx, "podman", "inspect", "--format", "{{.State.Health.Status}}", container)
	return err == nil && strings.TrimSpace(out) == "healthy"
}

func apiAnswers(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, CareURL+"/ping/", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// Unit is the state of one container unit.
type Unit struct {
	Name   string `json:"name"`
	State  string `json:"state"`            // systemd: active, activating, failed, inactive
	Health string `json:"health,omitempty"` // podman: healthy, starting, unhealthy
}

// Units returns the state of every container unit.
func Units(ctx context.Context) []Unit {
	var out []Unit
	for _, c := range Containers {
		u := Unit{Name: "care-" + c}
		s, _ := host.Run(ctx, "systemctl", "show", "-p", "ActiveState", "--value", u.Name+".service")
		u.State = strings.TrimSpace(s)
		if u.State == "active" || u.State == "activating" {
			h, err := host.Run(ctx, "podman", "inspect", "--format", "{{.State.Health.Status}}", u.Name)
			if err == nil {
				u.Health = strings.TrimSpace(h)
			}
		}
		out = append(out, u)
	}
	return out
}

// CrashLooping returns a container unit that is failing now and that systemd restarted at least
// n times since it was last started by hand, with the end of its log.
func CrashLooping(ctx context.Context, n int) (string, string) {
	for _, c := range Containers {
		unit := "care-" + c + ".service"
		out, _ := host.Run(ctx, "systemctl", "show", "-p", "NRestarts", "-p", "SubState", unit)
		props := map[string]string{}
		for _, line := range strings.Split(out, "\n") {
			if k, v, ok := strings.Cut(strings.TrimSpace(line), "="); ok {
				props[k] = v
			}
		}
		restarts, _ := strconv.Atoi(props["NRestarts"])
		failing := props["SubState"] == "auto-restart" || props["SubState"] == "failed"
		if restarts >= n && failing {
			// The container's own output, without systemd's lines about the unit.
			log, _ := host.Run(ctx, "journalctl", "-u", unit, "-n", "60", "--no-pager", "-o", "cat")
			var lines []string
			for _, l := range strings.Split(log, "\n") {
				if l != "" && !strings.Contains(l, unit) && !strings.Contains(l, "care-"+c+".service") {
					lines = append(lines, l)
				}
			}
			if len(lines) > 10 {
				lines = lines[len(lines)-10:]
			}
			return "care-" + c, strings.Join(lines, "\n")
		}
	}
	return "", ""
}

// Failing returns the container units that are failed or waiting to restart after a failure.
func Failing(ctx context.Context) []string {
	var out []string
	for _, c := range Containers {
		unit := "care-" + c + ".service"
		sub, _ := host.Run(ctx, "systemctl", "show", "-p", "SubState", "--value", unit)
		if s := strings.TrimSpace(sub); s == "auto-restart" || s == "failed" {
			out = append(out, unit)
		}
	}
	return out
}

// HasSuperuser reports whether Care has a superuser yet.
func HasSuperuser(ctx context.Context) bool {
	n, err := Superusers(ctx)
	return err == nil && n > 0
}

// Superusers counts Care's superusers. It fails while the database is not running, and reports 0
// while Care has not made its tables yet.
func Superusers(ctx context.Context) (int, error) {
	out, err := host.Run(ctx, "podman", "exec", "care-db", "psql", "-U", "care", "-d", "care", "-tAc",
		"select count(*) from users_user where is_superuser and not deleted")
	if err != nil {
		if strings.Contains(out+err.Error(), "does not exist") {
			return 0, nil
		}
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(out))
}
