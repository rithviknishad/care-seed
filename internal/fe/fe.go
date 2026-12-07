// Package fe puts upstream's prebuilt care_fe on the box: it downloads the care_fe-build OCI
// artifact, unpacks it under /var/lib/care/fe/<digest>/, writes runtime-env.js into it, and
// points the symlink current at the bundle Caddy serves.
package fe

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/oci"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// ArtifactType is what care_fe's release workflow sets on the bundle (care_fe#17245).
const ArtifactType = "application/vnd.ohcnetwork.care-fe.build.v1"

// Dir returns the directory of the bundle with digest.
func Dir(digest string) string {
	return filepath.Join(paths.P(paths.FE), strings.TrimPrefix(digest, "sha256:"))
}

// Have reports whether the bundle with digest is unpacked.
func Have(digest string) bool {
	return files.Exists(filepath.Join(Dir(digest), "index.html"))
}

// SeedDir is where an image keeps the bundle it was built with (read-only on the box).
func SeedDir(digest string) string {
	return filepath.Join(paths.P(paths.SeedFE), strings.TrimPrefix(digest, "sha256:"))
}

// Fetch puts the bundle ref@digest in place, unless it is already there: from the image's copy when
// it has this one (no network needed), else downloaded and unpacked.
func Fetch(ctx context.Context, c *oci.Client, ref, digest string) error {
	if Have(digest) {
		return nil
	}
	if seed := SeedDir(digest); files.Exists(filepath.Join(seed, "index.html")) {
		return copyBundle(seed, Dir(digest))
	}
	return fetchInto(ctx, c, ref, digest, Dir(digest))
}

// FetchSeed downloads the bundle into an image ("care up --image").
func FetchSeed(ctx context.Context, c *oci.Client, ref, digest string) error {
	return fetchInto(ctx, c, ref, digest, SeedDir(digest))
}

// copyBundle copies an unpacked bundle (regular files and directories only).
func copyBundle(from, to string) error {
	tmp := to + ".partial"
	os.RemoveAll(tmp)
	err := filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		dst := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o644)
	})
	if err != nil {
		os.RemoveAll(tmp)
		return err
	}
	os.RemoveAll(to)
	return os.Rename(tmp, to)
}

func fetchInto(ctx context.Context, c *oci.Client, ref, digest, final string) error {
	r, err := oci.Parse(ref)
	if err != nil {
		return err
	}
	pinned := r.Pin(digest)
	raw, _, _, err := c.Manifest(ctx, pinned)
	if err != nil {
		return err
	}
	var m oci.ManifestDoc
	if err := json.Unmarshal(raw, &m); err != nil {
		return fmt.Errorf("%s: %w", pinned, err)
	}
	if len(m.Layers) != 1 {
		return fmt.Errorf("%s: expected one layer (the bundle), found %d", pinned, len(m.Layers))
	}
	layer := m.Layers[0]
	if layer.Size > 256<<20 {
		return fmt.Errorf("%s: the bundle is %d bytes; refusing more than 256 MiB", pinned, layer.Size)
	}
	body, err := c.Blob(ctx, pinned, layer.Digest)
	if err != nil {
		return err
	}
	defer body.Close()

	tmp := final + ".partial"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	if err := untar(oci.Verify(io.LimitReader(body, layer.Size+1), layer.Digest), tmp); err != nil {
		os.RemoveAll(tmp)
		return fmt.Errorf("%s: %w", pinned, err)
	}
	if !files.Exists(filepath.Join(tmp, "index.html")) {
		os.RemoveAll(tmp)
		return fmt.Errorf("%s: the bundle has no index.html", pinned)
	}
	// _headers is for static hosts (Netlify, Cloudflare Pages); its HSTS preload line must not
	// apply to a box on a LAN. Caddy does not read it; remove it so nobody copies it by mistake.
	os.Remove(filepath.Join(tmp, "_headers"))
	os.RemoveAll(final)
	return os.Rename(tmp, final)
}

// untar unpacks a gzip tar into dir: regular files and directories only, nothing outside dir.
func untar(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return err
		}
		name := filepath.Clean(strings.TrimPrefix(h.Name, "./"))
		if name == "." {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") {
			return fmt.Errorf("unsafe path %q in the bundle", h.Name)
		}
		target := filepath.Join(dir, name)
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
			if err != nil {
				return err
			}
			if _, err := io.Copy(f, io.LimitReader(tr, h.Size)); err != nil {
				f.Close()
				return err
			}
			if err := f.Close(); err != nil {
				return err
			}
		default:
			// Links and devices have no place in a static bundle.
			return fmt.Errorf("unsupported entry %q (type %c) in the bundle", h.Name, h.Typeflag)
		}
	}
	// Read to the end so the digest check runs.
	_, err = io.Copy(io.Discard, r)
	return err
}

// PlugURL is where the agent serves the care_seed_fe plug (the Setup Assistant and "This box").
const PlugURL = "/_seed/plug/assets/remoteEntry.js"

// Defaults are the runtime settings every CARE Seed box needs (plan 11 §8). Solution templates,
// this box's setup, and the operator's fe_env are layered on top.
func Defaults() map[string]any {
	return map[string]any{
		// Same origin: the API is behind the same Caddy, under whatever name staff typed.
		"REACT_CARE_API_URL": "",
		"REACT_ENABLED_APPS": "seed/care_seed_fe@" + PlugURL,
		// Patients' OTP sign-in needs SMS, which a box has not.
		"REACT_DISABLE_PATIENT_LOGIN": "true",
		// No calls to the online app store.
		"REACT_APP_STORE_API_URL": "",
		// Hello sets up the state and the district only.
		"REACT_PATIENT_REG_MIN_GEO_ORG_LEVELS_REQUIRED": "2",
		"REACT_DEFAULT_PAYMENT_METHOD":                  "cash",
		"REACT_PAYMENT_LOCATION_REQUIRED":               "false",
	}
}

// ErrorReportsOff turns off the web app's error reports. An empty DSN falls back to upstream's, so
// this is a valid DSN on a host that never resolves (RFC 6761); care_fe wants both settings or
// neither.
var ErrorReportsOff = map[string]any{
	"REACT_SENTRY_DSN":         "https://off@sentry.invalid/0",
	"REACT_SENTRY_ENVIRONMENT": "off",
}

// WriteRuntimeEnv writes runtime-env.js into the bundle with digest: the defaults, then each
// layer in order.
func WriteRuntimeEnv(digest string, layers ...map[string]any) (bool, error) {
	merged := Defaults()
	for _, env := range layers {
		for k, v := range env {
			merged[k] = v
		}
	}
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString("// Written by CARE Seed. Change fe_env in /etc/care/config.yaml and run \"sudo care up\".\n")
	b.WriteString("window.__CARE_RUNTIME_ENV__ = {\n")
	for _, k := range keys {
		v, err := json.Marshal(merged[k])
		if err != nil {
			return false, fmt.Errorf("fe_env.%s: %w", k, err)
		}
		fmt.Fprintf(&b, "  %q: %s,\n", k, v)
	}
	b.WriteString("};\n")
	return files.Write(filepath.Join(Dir(digest), "runtime-env.js"), []byte(b.String()), 0o644)
}

// Current returns the digest that current points to, or "".
func Current() string {
	t, err := os.Readlink(filepath.Join(paths.P(paths.FE), "current"))
	if err != nil {
		return ""
	}
	return "sha256:" + filepath.Base(t)
}

// Switch points current at the bundle with digest, atomically. The link is relative so it
// resolves inside the Caddy container too.
func Switch(digest string) error {
	if !Have(digest) {
		return fmt.Errorf("bundle %s is not on the box", digest)
	}
	base := paths.P(paths.FE)
	tmp := filepath.Join(base, ".current.tmp")
	os.Remove(tmp)
	if err := os.Symlink(strings.TrimPrefix(digest, "sha256:"), tmp); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(base, "current"))
}

// Prune removes bundles other than keep.
func Prune(keep ...string) error {
	base := paths.P(paths.FE)
	want := map[string]bool{}
	for _, k := range keep {
		if k != "" {
			want[strings.TrimPrefix(k, "sha256:")] = true
		}
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if e.IsDir() && !want[e.Name()] {
			if err := os.RemoveAll(filepath.Join(base, e.Name())); err != nil {
				return err
			}
		}
	}
	return nil
}
