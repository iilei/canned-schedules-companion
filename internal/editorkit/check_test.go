package editorkit_test

import (
	"errors"
	"slices"
	"testing"
	"testing/fstest"

	cs "github.com/iilei/canned-schedules"

	"github.com/iilei/canned-schedules-companion/internal/editorkit"
)

var onCall = &cs.Options{Config: []cs.ConfigOverride{{
	Path:  "states",
	Value: `[{"id":"Nobody","display-name":"Nobody"},{"id":"Team-EU","display-name":"Team EU"}]`,
}}}

// kit is the kit for opts as canned-schedules 0.3.8 would write it.
func kit(t *testing.T, opts *cs.Options) fstest.MapFS {
	t.Helper()

	files, diags, err := cs.EditorKit(opts, "0.3.8")
	if err != nil || len(diags) > 0 {
		t.Fatalf("err %v, diagnostics %v", err, diags)
	}

	m := fstest.MapFS{}
	for name, data := range files {
		m[name] = &fstest.MapFile{Data: data}
	}

	return m
}

func TestCheckMatches(t *testing.T) {
	t.Parallel()

	r, err := editorkit.Check(kit(t, onCall), onCall)
	if err != nil || r.Stale() || r.Invalid() || r.Version != "0.3.8" {
		t.Fatalf("err %v, result %+v", err, r)
	}
}

// The states changed after the kit was written: every file that carries them or the config's digest differs.
func TestCheckStaleConfig(t *testing.T) {
	t.Parallel()

	r, err := editorkit.Check(kit(t, nil), onCall)
	if err != nil || !r.Stale() || len(r.Missing)+len(r.Extra) > 0 {
		t.Fatalf("err %v, result %+v", err, r)
	}

	for _, want := range []string{"VERSION", "canned-schedules.vsix", "nano/canned-schedule.nanorc"} {
		if !slices.Contains(r.Changed, want) {
			t.Errorf("changed %v lacks %s", r.Changed, want)
		}
	}
}

func TestCheckMissingAndExtra(t *testing.T) {
	t.Parallel()

	k := kit(t, onCall)
	delete(k, "nano/canned-schedule.nanorc")
	k["notes.txt"] = &fstest.MapFile{Data: []byte("mine")}

	r, err := editorkit.Check(k, onCall)
	if err != nil || !slices.Equal(r.Missing, []string{"nano/canned-schedule.nanorc"}) ||
		!slices.Equal(r.Extra, []string{"notes.txt"}) || len(r.Changed) > 0 {
		t.Fatalf("err %v, result %+v", err, r)
	}
}

func TestCheckNoKit(t *testing.T) {
	t.Parallel()

	for name, k := range map[string]fstest.MapFS{
		"empty":     {},
		"not a kit": {"VERSION": {Data: []byte("1.2.3\n")}},
		"injected":  {"VERSION": {Data: []byte("canned-schedules 1.2.3; rm -rf /\n")}},
		"v prefix":  {"VERSION": {Data: []byte("canned-schedules v1.2.3\n")}},
	} {
		if _, err := editorkit.Check(k, nil); !errors.Is(err, editorkit.ErrNoKit) {
			t.Errorf("%s: err = %v, want ErrNoKit", name, err)
		}
	}
}

func TestCheckInvalidConfig(t *testing.T) {
	t.Parallel()

	r, err := editorkit.Check(kit(t, nil), &cs.Options{Config: []cs.ConfigOverride{{Path: "states", Value: "[]"}}})
	if err != nil || !r.Invalid() || r.Stale() {
		t.Fatalf("err %v, result %+v", err, r)
	}
}
