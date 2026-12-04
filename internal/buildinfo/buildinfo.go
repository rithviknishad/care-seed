// Package buildinfo holds the version, set at build time:
// go build -ldflags "-X github.com/rithviknishad/care-seed/internal/buildinfo.Version=v0.4.0".
package buildinfo

var Version = "dev"
