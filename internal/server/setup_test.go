package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/setup"
)

func TestClaimAndAnswers(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	if err := (setup.State{Phase: setup.Open}).Save(); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	newSetupAPI().routes(mux)

	do := func(method, path, body string, cookie *http.Cookie, seed bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://care.local"+path, strings.NewReader(body))
		if seed {
			r.Header.Set("X-Seed", "1")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}

	if w := do("POST", "/_seed/setup/claim", "{}", nil, false); w.Code != http.StatusForbidden {
		t.Fatalf("claim without X-Seed: %d", w.Code)
	}
	w := do("POST", "/_seed/setup/claim", "{}", nil, true)
	if w.Code != http.StatusOK {
		t.Fatalf("first claim: %d %s", w.Code, w.Body)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure || cookies[0].Path != "/_seed/setup" {
		t.Fatalf("claim cookie: %+v", cookies)
	}
	mine := cookies[0]

	if w := do("POST", "/_seed/setup/claim", "{}", nil, true); w.Code != http.StatusConflict {
		t.Fatalf("second visitor: %d", w.Code)
	}
	if w := do("POST", "/_seed/setup/claim", "{}", mine, true); w.Code != http.StatusOK {
		t.Fatalf("claimer claims again: %d", w.Code)
	}
	if w := do("GET", "/_seed/setup/answers", "", nil, true); w.Code != http.StatusForbidden {
		t.Fatalf("answers without the claim: %d", w.Code)
	}
	if w := do("GET", "/_seed/setup/templates", "", mine, true); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"pharmacy"`) {
		t.Fatalf("templates: %d %s", w.Code, w.Body)
	}
	w = do("PUT", "/_seed/setup/answers", `{"facility":{"pincode":"12"}}`, mine, true)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "facility.pincode") {
		t.Fatalf("bad pincode: %d %s", w.Code, w.Body)
	}
	w = do("PUT", "/_seed/setup/answers", `{"language":"ml","template":"clinic","facility":{"name":"Sunrise Clinic","phone":"98765 43210"}}`, mine, true)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"+919876543210"`) {
		t.Fatalf("good answers: %d %s", w.Code, w.Body)
	}
	if a, _ := setup.LoadAnswers(); a.Language != "ml" || a.Facility.Phone != "+919876543210" {
		t.Fatalf("saved answers: %+v", a)
	}
	w = do("POST", "/_seed/setup/apply", `{"password":"x"}`, mine, true)
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "account.password") {
		t.Fatalf("apply with missing answers: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/_seed/setup/handoff", "{}", mine, true); w.Code != http.StatusGone {
		t.Fatalf("hand-off before setup: %d", w.Code)
	}
	if w := do("GET", "/_seed/setup/summary", "", nil, false); w.Code != http.StatusUnauthorized {
		t.Fatalf("summary without a Care token: %d", w.Code)
	}

	// Once Care is set up, Hello is closed.
	(setup.State{Phase: setup.Done}).Save()
	if w := do("GET", "/_seed/setup/answers", "", mine, true); w.Code != http.StatusGone {
		t.Fatalf("answers after setup: %d", w.Code)
	}
}

// The board screens' guards: a box that needs no data disk offers none, and erasing needs the tick.
// A ro-root box without its disk refuses to set Care up before H2.
func TestBoardScreens(t *testing.T) {
	paths.Root = t.TempDir()
	defer func() { paths.Root = "" }()
	if err := (setup.State{Phase: setup.Open}).Save(); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	newSetupAPI().routes(mux)
	do := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://care.local"+path, strings.NewReader(body))
		r.Header.Set("X-Seed", "1")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
	mine := do("POST", "/_seed/setup/claim", "{}", nil).Result().Cookies()[0]

	if w := do("POST", "/_seed/setup/clock", `{"unix_ms":1}`, nil); w.Code != http.StatusForbidden {
		t.Fatalf("clock without the claim: %d", w.Code)
	}
	if w := do("GET", "/_seed/setup/disks", "", mine); w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatalf("disks on a rw box: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/_seed/setup/storage", `{"disk_id":"sda","erase":false}`, mine); w.Code != http.StatusUnprocessableEntity {
		t.Fatalf("storage without the tick: %d %s", w.Code, w.Body)
	}
	if w := do("POST", "/_seed/setup/storage", `{"disk_id":"sda","erase":true}`, mine); w.Code != http.StatusConflict {
		t.Fatalf("storage on a rw box: %d %s", w.Code, w.Body)
	}

	// A ro-root board without its data disk.
	os.MkdirAll(paths.P(paths.ImageDir), 0o755)
	os.WriteFile(paths.P(paths.BoardFile), []byte("BOARD=radxa-zero3\nSTORAGE=ro-root\n"), 0o644)
	w := do("GET", "/_seed/setup/state", "", mine)
	if !strings.Contains(w.Body.String(), `"needs_disk":true`) || !strings.Contains(w.Body.String(), `"clock":{`) {
		t.Fatalf("state: %s", w.Body)
	}
	w = do("POST", "/_seed/setup/apply", `{"password":"x"}`, mine)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "needs_disk") {
		t.Fatalf("apply before the disk: %d %s", w.Code, w.Body)
	}
}
