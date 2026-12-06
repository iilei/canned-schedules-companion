// Package editorkit checks a catalog's committed editor kit (.editor-support) against the config the catalog's flags
// describe: the local part of the editor kit's drift check.
package editorkit

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"slices"

	cs "github.com/iilei/canned-schedules"
)

// ErrNoKit means the directory holds no editor kit: no VERSION file naming a canned-schedules version.
var ErrNoKit = errors.New("no editor kit")

// Result is what differs between a committed kit and the kit its config gives.
type Result struct {
	// Version is the canned-schedules version the committed kit names; the kit is built again with it, so only a
	// changed config or generator shows.
	Version string
	// Missing are files the kit should have but the directory lacks, Extra the other way round, Changed files with
	// other content; slash-separated paths inside the kit, sorted.
	Missing, Extra, Changed []string
	// Diagnostics are the config's problems; with errors among them nothing was compared.
	Diagnostics []cs.Diagnostic
}

// Stale reports whether the committed kit differs from the one its config gives.
func (r *Result) Stale() bool { return len(r.Missing)+len(r.Extra)+len(r.Changed) > 0 }

// Invalid reports whether the config has errors, so nothing could be compared.
func (r *Result) Invalid() bool {
	return slices.ContainsFunc(r.Diagnostics, func(d cs.Diagnostic) bool { return d.Severity == cs.SeverityError })
}

// Check compares the kit in kit (the kit's directory) with the one opts.Config gives, built with the version the
// committed kit names.
func Check(kit fs.FS, opts *cs.Options) (*Result, error) {
	stamp, err := fs.ReadFile(kit, "VERSION")
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrNoKit, err)
	}

	r := &Result{Version: cs.EditorKitVersion(stamp)}
	if r.Version == "" {
		return nil, fmt.Errorf("%w: VERSION doesn't name a canned-schedules version", ErrNoKit)
	}

	want, diags, err := cs.EditorKit(opts, r.Version)
	if err != nil {
		return nil, err
	}

	r.Diagnostics = diags
	if r.Invalid() {
		return r, nil
	}

	have := map[string]bool{}

	err = fs.WalkDir(kit, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		have[path] = true

		w, ok := want[path]
		if !ok {
			r.Extra = append(r.Extra, path)

			return nil
		}

		if !d.Type().IsRegular() {
			r.Changed = append(r.Changed, path) // a link or device where the kit has a file

			return nil
		}

		got, err := fs.ReadFile(kit, path)
		if err != nil {
			return err
		}

		if !bytes.Equal(got, w) {
			r.Changed = append(r.Changed, path)
		}

		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, path := range slices.Sorted(maps.Keys(want)) {
		if !have[path] {
			r.Missing = append(r.Missing, path)
		}
	}

	slices.Sort(r.Extra)
	slices.Sort(r.Changed)

	return r, nil
}
