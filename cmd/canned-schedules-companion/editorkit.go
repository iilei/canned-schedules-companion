package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	cs "github.com/iilei/canned-schedules"

	"github.com/iilei/canned-schedules-companion/internal/editorkit"
)

// editorKitCheck compares a catalog's committed editor kit with the one the catalog's flags give (local).
func editorKitCheck(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("editor-kit check", flag.ContinueOnError)
	fs.SetOutput(stderr)

	ev := addEvalFlags(fs)

	if err := fs.Parse(args); err != nil {
		return exitUsage
	}

	dir := cs.EditorKitDir

	switch fs.NArg() {
	case 0:
	case 1:
		dir = fs.Arg(0)
	default:
		fmt.Fprintln(stderr, "canned-schedules-companion: editor-kit check takes one directory, the kit's")

		return exitUsage
	}

	opts, err := ev.options()
	if err != nil {
		fmt.Fprintln(stderr, "canned-schedules-companion:", err)

		return exitUsage
	}

	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		fmt.Fprintf(
			stderr,
			"canned-schedules-companion: no editor kit in %s: write it with canned-schedules editor-kit "+
				"--output-dir %s and the catalog's flags, then commit it\n",
			dir,
			dir,
		)

		return exitUsage
	}

	r, err := editorkit.Check(os.DirFS(dir), opts)
	if err != nil {
		fmt.Fprintf(stderr, "canned-schedules-companion: %s: %v\n", dir, err)

		if errors.Is(err, editorkit.ErrNoKit) {
			return exitInvalid
		}

		return exitUsage
	}

	for _, d := range r.Diagnostics {
		fmt.Fprintf(stderr, "%s[%s]: %s\n", d.Severity, d.Code, d.Message)
	}

	switch {
	case r.Invalid():
		fmt.Fprintln(
			stderr,
			"canned-schedules-companion: the catalog's flags give no valid config, so there is no kit "+
				"to compare with",
		)

		return exitInvalid
	case !r.Stale():
		fmt.Fprintf(stdout, "the editor kit in %s matches the catalog's config (canned-schedules %s)\n", dir, r.Version)

		return exitOK
	}

	fmt.Fprintf(stderr, "the editor kit in %s doesn't match the catalog's config:\n", dir)

	for _, l := range []struct {
		what  string
		paths []string
	}{{"changed", r.Changed}, {"missing", r.Missing}, {"not in the kit", r.Extra}} {
		for _, p := range l.paths {
			fmt.Fprintf(stderr, "  %s: %s/%s\n", l.what, dir, p)
		}
	}

	fmt.Fprintf(stderr, "Write it again with the catalog's flags and commit it: canned-schedules editor-kit "+
		"--output-dir %s plus the flags of canned-schedules.args (mise run schedule:editor-kit in a repo set up like "+
		"the consumer example).\n", dir)

	if core := coreVersion(); r.Version != core {
		fmt.Fprintf(stderr, "The kit was made with canned-schedules %s, this check builds it with %s: if the "+
			"difference comes from that, pin the same canned-schedules version for the catalog's tools and the "+
			"companion's release.\n", r.Version, core)
	}

	return exitInvalid
}
