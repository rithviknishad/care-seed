// Package setup is the welcome flow's back end: its state, the solution templates, the answers
// given in Hello, and the script that sets Care up from them inside the care-api container.
package setup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/stack"
)

// Phase is where the welcome flow is (plan 11 §3.1).
type Phase string

const (
	Open     Phase = "open"     // no Care account yet: Hello is open to the first visitor
	Applying Phase = "applying" // the setup script runs
	Ready    Phase = "ready"    // the account and the clinic exist; Hello signs its visitor in once
	Done     Phase = "done"     // Care is set up; Hello is closed
)

// State is /var/lib/care/setup.json. Only the agent changes it once Care runs, so "care update" or
// a backup never overwrites it with an older copy.
type State struct {
	Phase Phase `json:"state"`
	// Assistant is "pending" until the operator finishes the Setup Assistant inside Care.
	Assistant string `json:"assistant,omitempty"`
	Template  string `json:"template,omitempty"`
	Facility  struct {
		ID   string `json:"id,omitempty"`
		Name string `json:"name,omitempty"`
	} `json:"facility,omitzero"`
	// District is the Care organisation of the clinic's district: new patients' default address.
	District string    `json:"district,omitempty"`
	ReadyAt  time.Time `json:"ready_at,omitzero"`
}

// HelloOpen reports whether / and /login go to Hello.
func (s State) HelloOpen() bool { return s.Phase == Open || s.Phase == Applying }

// Load reads the state. A missing file gives the zero State (Phase "").
func Load() (State, error) {
	var s State
	b, err := os.ReadFile(paths.P(paths.Setup))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	return s, json.Unmarshal(b, &s)
}

// Save writes the state.
func (s State) Save() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	_, err = files.Write(paths.P(paths.Setup), append(b, '\n'), 0o644)
	return err
}

// Begin decides the state of a box that has none: done if Care already has a superuser (a box
// set up before Hello existed, or restored from a backup), open otherwise. It changes nothing
// when the box already has a state.
func Begin(ctx context.Context) (State, error) {
	s, err := Load()
	if err != nil || s.Phase != "" {
		return s, err
	}
	n, err := stack.Superusers(ctx)
	switch {
	case err == nil && n > 0:
		s.Phase = Done
	case err == nil, !files.Exists(paths.P(paths.DBData + "/PG_VERSION")):
		s.Phase = Open
	default:
		// The database exists but does not answer yet: decide once it does.
		return s, nil
	}
	return s, s.Save()
}

// MarkDoneIfAdmin closes Hello when Care has a superuser, for example after a restore.
func MarkDoneIfAdmin(ctx context.Context) error {
	s, err := Load()
	if err != nil || s.Phase == Done || !stack.HasSuperuser(ctx) {
		return err
	}
	s.Phase = Done
	return s.Save()
}

// SyncHello makes Caddy's flag file match the state: it exists while Hello is open.
func SyncHello(s State) {
	p := paths.P(paths.Hello)
	if s.HelloOpen() {
		files.Write(p, []byte("1\n"), 0o644)
	} else {
		os.Remove(p)
	}
}
