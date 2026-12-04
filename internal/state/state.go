// Package state keeps what CARE Seed resolved and did: /var/lib/care/state.json.
package state

import (
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// Pins are the exact versions a box runs: container images by name ("care", "postgres", …),
// as name@sha256 references, and the FE bundle digest.
type Pins struct {
	Images map[string]string `json:"images"`
	FE     string            `json:"fe"` // sha256:… of the care_fe-build manifest
}

// Clone returns a deep copy.
func (p Pins) Clone() Pins {
	c := Pins{Images: map[string]string{}, FE: p.FE}
	for k, v := range p.Images {
		c.Images[k] = v
	}
	return c
}

// Equal reports whether p and q pin the same versions.
func (p Pins) Equal(q Pins) bool {
	if p.FE != q.FE || len(p.Images) != len(q.Images) {
		return false
	}
	for k, v := range p.Images {
		if q.Images[k] != v {
			return false
		}
	}
	return true
}

type State struct {
	Current  Pins  `json:"current"`
	Previous *Pins `json:"previous,omitempty"`

	SetupDone   bool      `json:"setup_done"`
	InstalledAt time.Time `json:"installed_at"`
	UpdatedAt   time.Time `json:"updated_at,omitzero"`
	CheckedAt   time.Time `json:"checked_at,omitzero"`
	BackupAt    time.Time `json:"backup_at,omitzero"`
	// Available is what the last check found, if it differs from Current.
	Available *Pins `json:"available,omitempty"`
}

// Load reads the state; a missing file gives an empty state.
func Load() (State, error) {
	var s State
	b, err := os.ReadFile(paths.P(paths.State))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	err = json.Unmarshal(b, &s)
	return s, err
}

// Save writes the state.
func (s State) Save() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	_, err = files.Write(paths.P(paths.State), append(b, '\n'), 0o644)
	return err
}
