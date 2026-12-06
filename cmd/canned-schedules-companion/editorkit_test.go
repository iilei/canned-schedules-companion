package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cs "github.com/iilei/canned-schedules"
)

func writeKit(t *testing.T, dir string, opts *cs.Options) {
	t.Helper()

	files, _, err := cs.EditorKit(opts, coreVersion())
	if err != nil {
		t.Fatal(err)
	}

	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), dirMode); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(path, data, fileMode); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEditorKitCheck(t *testing.T) {
	t.Parallel()

	dir := filepath.Join(t.TempDir(), ".editor-support")
	states := []string{
		"--set-config-at", "states", "--set-config-value",
		`[{"id":"Nobody","display-name":"Nobody"},{"id":"Team-EU","display-name":"Team EU"}]`,
	}

	writeKit(t, dir, &cs.Options{Config: []cs.ConfigOverride{{Path: states[1], Value: states[3]}}})

	var stdout, stderr bytes.Buffer
	if code := run(append(append([]string{"editor-kit", "check"}, states...), dir), &stdout, &stderr); code != exitOK {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}

	if !strings.Contains(stdout.String(), "matches the catalog's config") {
		t.Errorf("stdout: %s", stdout.String())
	}

	// Without the states the kit is stale: exit 1, the files named, and how to fix it.
	stdout.Reset()
	stderr.Reset()

	if code := run([]string{"editor-kit", "check", dir}, &stdout, &stderr); code != exitInvalid {
		t.Fatalf("exit %d for a stale kit: %s", code, stderr.String())
	}

	for _, want := range []string{"doesn't match", "changed: " + dir + "/nano/canned-schedule.nanorc", "editor-kit --output-dir"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr.String())
		}
	}
}

func TestEditorKitCheckProblems(t *testing.T) {
	t.Parallel()

	empty := t.TempDir()
	notKit := t.TempDir()

	if err := os.WriteFile(filepath.Join(notKit, "VERSION"), []byte("hello\n"), fileMode); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		args []string
		code int
	}{
		{[]string{filepath.Join(empty, "nowhere")}, exitUsage},
		{[]string{empty, empty}, exitUsage},
		{[]string{"--set-config-at", "states", empty}, exitUsage},
		{[]string{empty}, exitInvalid},
		{[]string{notKit}, exitInvalid},
		{[]string{"--set-config-at", "states", "--set-config-value", "[]", notKit}, exitInvalid},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"editor-kit", "check"}, c.args...), &stdout, &stderr); code != c.code {
			t.Errorf("%v: exit %d, want %d: %s", c.args, code, c.code, stderr.String())
		}
	}
}
