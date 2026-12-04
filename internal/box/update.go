package box

import (
	"context"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/rithviknishad/care-seed/internal/backup"
	"github.com/rithviknishad/care-seed/internal/fe"
	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/host"
	"github.com/rithviknishad/care-seed/internal/paths"
	"github.com/rithviknishad/care-seed/internal/setup"
	"github.com/rithviknishad/care-seed/internal/stack"
	"github.com/rithviknishad/care-seed/internal/state"
)

// Change is one part whose version differs.
type Change struct {
	Part     string `json:"part"`
	From, To string
}

// Diff lists what differs between two pin sets.
func Diff(from, to state.Pins) []Change {
	var out []Change
	for name, ref := range to.Images {
		if from.Images[name] != ref {
			out = append(out, Change{name, from.Images[name], ref})
		}
	}
	if from.FE != to.FE {
		out = append(out, Change{"fe", from.FE, to.FE})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Part < out[j].Part })
	return out
}

// Check resolves the configured references and records what is available.
func (b *Box) Check(ctx context.Context) ([]Change, state.Pins, error) {
	pins, err := b.Resolve(ctx)
	if err != nil {
		return nil, pins, err
	}
	b.State.CheckedAt = time.Now().UTC()
	changes := Diff(b.State.Current, pins)
	if len(changes) > 0 {
		b.State.Available = &pins
	} else {
		b.State.Available = nil
	}
	return changes, pins, b.State.Save()
}

// SetStarting shows (or hides) the "Care is getting ready" page.
func SetStarting(on bool) {
	p := paths.P(paths.Starting)
	if on {
		files.Write(p, []byte("1\n"), 0o644)
	} else {
		os.Remove(p)
	}
}

// Update moves the box to pins: fetch while Care runs, back up, switch, wait. If Care does not
// come back, the box goes back to the pre-update backup (versions, database and files).
func (b *Box) Update(ctx context.Context, pins state.Pins, skipBackup bool) error {
	old := b.State.Current.Clone()
	if old.Equal(pins) {
		b.logf("Already up to date.")
		return nil
	}
	b.logf("Downloading the new versions (Care keeps running)…")
	if err := b.Fetch(ctx, pins); err != nil {
		return err
	}
	var pre *backup.Backup
	if !skipBackup {
		b.logf("Backing up before the update…")
		bk, err := backup.Create(ctx, b.Cfg.Backup.Dir, "pre-update", b.State)
		if err != nil {
			return fmt.Errorf("the backup before the update failed, so nothing changed: %w", err)
		}
		pre = &bk
		b.State.BackupAt = bk.Created
	}

	b.logf("Switching to the new versions…")
	SetStarting(true)
	// Stop Care before switching when it or what it stores into changes: the old API must not
	// answer the readiness check in place of the new one, and migrations need it stopped.
	for _, c := range Diff(old, pins) {
		if c.Part == "care" || c.Part == "postgres" || c.Part == "redis" || c.Part == "s3" {
			if err := stack.Systemctl(ctx, append([]string{"stop"}, stack.CareUnits...)...); err != nil {
				return b.rollback(ctx, old, pins, pre, err)
			}
			break
		}
	}
	if err := b.Apply(ctx, pins); err != nil {
		return b.rollback(ctx, old, pins, pre, err)
	}
	if err := b.WaitReady(ctx, 40*time.Minute); err != nil {
		return b.rollback(ctx, old, pins, pre, err)
	}
	SetStarting(false)

	prevPrev := b.State.Previous
	b.State.Previous = &old
	b.State.Available = nil
	b.State.UpdatedAt = time.Now().UTC()
	if err := b.State.Save(); err != nil {
		return err
	}
	b.cleanup(ctx, prevPrev)
	b.logf("Updated.")
	return nil
}

// rollback returns to the old versions after a failed update. If Care itself changed, its
// migrations may have run part way, so the database comes back from the pre-update backup.
func (b *Box) rollback(ctx context.Context, old, tried state.Pins, pre *backup.Backup, cause error) error {
	b.logf("The update failed (%v). Going back…", cause)
	if pre != nil && old.Images["care"] != tried.Images["care"] {
		if err := b.Restore(ctx, *pre); err != nil {
			return fmt.Errorf("update failed: %v; and going back failed too: %w", cause, err)
		}
	} else if err := b.Apply(ctx, old); err != nil {
		return fmt.Errorf("update failed: %v; and going back failed too: %w", cause, err)
	}
	return fmt.Errorf("update failed and the box went back to the previous versions: %w", cause)
}

// cleanup removes images and bundles that neither the current nor the previous pins use.
func (b *Box) cleanup(ctx context.Context, gone *state.Pins) {
	keep := map[string]bool{}
	for _, p := range []*state.Pins{&b.State.Current, b.State.Previous} {
		if p == nil {
			continue
		}
		for _, ref := range p.Images {
			keep[ref] = true
		}
	}
	if gone != nil {
		for _, ref := range gone.Images {
			if !keep[ref] {
				host.Run(ctx, "podman", "rmi", ref)
			}
		}
	}
	prev := ""
	if b.State.Previous != nil {
		prev = b.State.Previous.FE
	}
	fe.Prune(b.State.Current.FE, prev)
}

// Restore puts backup bk back: its versions, database, files, CA, secrets and config.
func (b *Box) Restore(ctx context.Context, bk backup.Backup) error {
	if len(bk.Pins.Images) == 0 || bk.Pins.FE == "" {
		return fmt.Errorf("%s does not say which versions made it", bk.Dir)
	}
	b.logf("Fetching the versions of the backup if needed…")
	if err := b.Fetch(ctx, bk.Pins); err != nil {
		return err
	}
	SetStarting(true)
	b.logf("Stopping Care…")
	if err := stack.Systemctl(ctx, append([]string{"stop"}, stack.CareUnits...)...); err != nil {
		return err
	}
	if err := stack.Systemctl(ctx, "start", "care-db.service", "care-s3.service"); err != nil {
		return err
	}
	b.logf("Restoring the database and files from %s…", bk.Dir)
	if err := backup.RestoreData(ctx, bk); err != nil {
		return err
	}
	cfg, err := Load()
	if err != nil {
		return err
	}
	b.Cfg = cfg.Cfg
	b.logf("Starting Care…")
	if err := b.Apply(ctx, bk.Pins, paths.Secrets); err != nil {
		return err
	}
	if err := stack.Systemctl(ctx, append([]string{"start", "--no-block"}, stack.CareUnits...)...); err != nil {
		return err
	}
	if err := b.WaitReady(ctx, 40*time.Minute); err != nil {
		return err
	}
	SetStarting(false)
	// The backup's Care has its own accounts: Hello must not offer to set it up again.
	if err := setup.MarkDoneIfAdmin(ctx); err != nil {
		return err
	}
	st, _ := setup.Load()
	setup.SyncHello(st)
	return nil
}
