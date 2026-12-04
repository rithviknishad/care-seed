// Package webui holds the web build of web/ (Hello and the care_seed_fe plug), embedded in the
// binary. "npm run build" in web/ writes it to dist/; without it the binary still builds, and its
// pages say what is missing.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Hello is the build of Hello (dist/hello), or nil.
func Hello() fs.FS { return sub("dist/hello") }

// Plug is the build of the care_seed_fe plug (dist/plug), or nil.
func Plug() fs.FS { return sub("dist/plug") }

func sub(dir string) fs.FS {
	if _, err := fs.Stat(dist, dir); err != nil {
		return nil
	}
	f, _ := fs.Sub(dist, dir)
	return f
}
