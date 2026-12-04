package server

import (
	"encoding/base64"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"strings"

	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/pki"
	"github.com/rithviknishad/care-seed/internal/setup"
)

// spa serves a single-page app built by Vite: its hashed assets for a year, and index.html (never
// cached) for every other path under prefix.
func spa(files fs.FS, prefix string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if files == nil {
			http.Error(w, "This build of CARE Seed has no web pages (run npm run build in web/).", http.StatusNotFound)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/_seed/hello/")
		if strings.HasPrefix(name, "assets/") {
			if _, err := fs.Stat(files, name); err == nil {
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				http.ServeFileFS(w, r, files, name)
				return
			}
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		http.ServeFileFS(w, r, files, "index.html")
	})
}

// plugFiles serves the care_seed_fe plug: remoteEntry.js must be fresh after an update; the
// other files have hashed names.
func plugFiles(files fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if files == nil {
			http.NotFound(w, r)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/_seed/plug/")
		if _, err := fs.Stat(files, name); err != nil || name == "." {
			http.NotFound(w, r)
			return
		}
		if strings.HasSuffix(name, "remoteEntry.js") {
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeFileFS(w, r, files, name)
	})
}

// solution tells the plug which of Care's links this box's solution hides.
func solution(w http.ResponseWriter, r *http.Request) {
	st, _ := setup.Load()
	hidden := []string{}
	if t := setup.Get(st.Template); t != nil && t.HiddenNav != nil {
		hidden = t.HiddenNav
	}
	writeJSON(w, http.StatusOK, map[string]any{"template": st.Template, "assistant": st.Assistant, "hidden_nav_items": hidden})
}

// caProfile is the root certificate as an iPhone and iPad profile (unsigned: iOS says so, and
// installs it).
func caProfile(w http.ResponseWriter, r *http.Request) {
	c, err := pki.Load()
	if err != nil {
		http.Error(w, "no root certificate yet", http.StatusServiceUnavailable)
		return
	}
	name := "Care · " + host.Hostname()
	fp := strings.ReplaceAll(pki.Fingerprint(c), ":", "")
	uuid := func(s string) string {
		return fmt.Sprintf("%s-%s-%s-%s-%s", s[0:8], s[8:12], s[12:16], s[16:20], s[20:32])
	}
	w.Header().Set("Content-Type", "application/x-apple-aspen-config")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="care-%s.mobileconfig"`, host.Hostname()))
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>PayloadContent</key>
	<array>
		<dict>
			<key>PayloadCertificateFileName</key>
			<string>care-%[1]s.cer</string>
			<key>PayloadContent</key>
			<data>%[2]s</data>
			<key>PayloadDisplayName</key>
			<string>%[3]s</string>
			<key>PayloadIdentifier</key>
			<string>network.ohc.care.seed.ca.%[4]s</string>
			<key>PayloadType</key>
			<string>com.apple.security.root</string>
			<key>PayloadUUID</key>
			<string>%[5]s</string>
			<key>PayloadVersion</key>
			<integer>1</integer>
		</dict>
	</array>
	<key>PayloadDescription</key>
	<string>Lets this device open Care on %[1]s without a warning.</string>
	<key>PayloadDisplayName</key>
	<string>%[3]s</string>
	<key>PayloadIdentifier</key>
	<string>network.ohc.care.seed.%[4]s</string>
	<key>PayloadType</key>
	<string>Configuration</string>
	<key>PayloadUUID</key>
	<string>%[6]s</string>
	<key>PayloadVersion</key>
	<integer>1</integer>
</dict>
</plist>
`, host.Hostname(), base64.StdEncoding.EncodeToString(pki.DER(c)), name, strings.ToLower(fp[:16]), uuid(fp[:32]), uuid(fp[32:64]))
}
