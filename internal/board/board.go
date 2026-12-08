// Package board knows what kind of box this is: the board profile a CARE Seed image carries
// (boards/<board>.conf), and, on boards whose boot disk stays read-only (storage profile
// ro-root), Care's data disk and the read-only root.
//
// A box installed with install.sh has no profile: it is a "rw" box, like a Raspberry Pi image.
package board

import (
	"bufio"
	"bytes"
	"os"
	"strings"

	"github.com/rithviknishad/care-seed/internal/paths"
)

// Storage profiles.
const (
	RW     = "rw"      // Care writes to the boot disk
	ROROOT = "ro-root" // the boot disk stays read-only; Care's data, settings, containers and logs live on a data disk
)

// DataMount is where a ro-root box mounts its data disk. Care's settings, container storage and
// logs are bind-mounted from directories on it (see Mounts).
const DataMount = paths.Var

// Board is a board profile.
type Board struct {
	ID      string // rpi, radxa-zero3; empty without a profile
	Name    string
	Storage string
}

// Load reads the profile the image carries. Without one the box is a "rw" box.
func Load() Board {
	b := Board{Storage: RW}
	data, err := os.ReadFile(paths.P(paths.BoardFile))
	if err != nil {
		return b
	}
	v := Parse(data)
	b.ID, b.Name = v["BOARD"], v["NAME"]
	if v["STORAGE"] == ROROOT {
		b.Storage = ROROOT
	}
	return b
}

// Parse reads a profile: KEY=value lines, with # comments and optional quotes.
func Parse(data []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		}
		out[strings.TrimSpace(k)] = v
	}
	return out
}

// ReadOnlyRoot reports whether the board keeps its boot disk read-only.
func (b Board) ReadOnlyRoot() bool { return b.Storage == ROROOT }

// DataDisk is the mount point Care's units wait for: DataMount on a ro-root board, "" otherwise.
func (b Board) DataDisk() string {
	if b.ReadOnlyRoot() {
		return DataMount
	}
	return ""
}
