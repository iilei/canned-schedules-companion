// Package seal is the Ready seal's local part: whether an issue's Ready box is ticked, what the bot's earlier seal
// comments say, what a run should do about it, and the comments' texts. A seal is the digest of the schedule's
// canonical form at the moment someone ticked Ready, so prose may change after it and the schedule may not. It reads
// and writes text only; the forge step posts.
package seal

import (
	"regexp"
	"slices"
	"strings"
)

// Prefix starts every comment of this step; the kind and the digest follow.
const Prefix = "<!-- canned-schedules:"

// The comment kinds, as they follow Prefix.
const (
	// KindSeal seals a schedule: someone ticked Ready while the issue held it.
	KindSeal = "seal"
	// KindUnseal ends a seal: someone unticked Ready.
	KindUnseal = "unseal"
	// KindAfterSeal flags an edit that changed the schedule after the seal.
	KindAfterSeal = "after-seal"
)

const markerEnd = " -->"

// The actions Decide returns.
const (
	// None leaves the seal as it is.
	None Action = iota
	// Seal posts a seal for the current schedule.
	Seal
	// Unseal posts that Ready was unticked.
	Unseal
	// AfterSeal flags an edit that changed the sealed schedule.
	AfterSeal
)

// readyBox matches the Ready box: a top-level task list item whose text is exactly "Ready".
var readyBox = regexp.MustCompile(`^[-*+] \[([ xX])\] Ready[ \t]*$`)

var digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Action is what a run does about the seal.
type Action int

// Record is one of the bot's seal comments, oldest first as the forge lists them.
type Record struct {
	Kind   string
	Digest string
}

// State is what the bot's seal comments say: the digest sealed now ("" for none) and the last edit flagged after it.
type State struct {
	Sealed  string
	Flagged string
}

// People are the issue's authors as the forge's history reports them.
type People struct {
	// Creator opened the issue.
	Creator string
	// Actor made the change this run answers: the last editor, or the creator when nobody edited.
	Actor string
	// Editors changed its description, in order, without repeats (the creator included when they edited).
	Editors []string
}

// Version is the readable part of a seal: what checked the schedule.
type Version struct {
	// Tool is the program and its version, e.g. canned-schedules-companion@0.4.1.
	Tool string
	// Core is the canned-schedules version it carries.
	Core string
	// Schema is the output's schema-version.
	Schema string
	// Options is the digest of the run's options.
	Options string
}

// Ready reports whether body has a Ready box (box) and whether it is ticked. Only a top-level task list item counts,
// outside fenced code: "- [x] Ready". With several boxes the first decides.
//
//nolint:nonamedreturns // Two booleans, named for the reader.
func Ready(body string) (box, ticked bool) {
	fence := ""

	for line := range strings.Lines(body) {
		line = strings.TrimRight(line, "\r\n")
		trimmed := strings.TrimLeft(line, " ")

		if f := fenceOf(trimmed); f != "" {
			switch {
			case fence == "":
				fence = f
			case strings.HasPrefix(trimmed, fence) && strings.Trim(trimmed, fence[:1]) == "":
				fence = ""
			}

			continue
		}

		if fence != "" {
			continue
		}

		if m := readyBox.FindStringSubmatch(line); m != nil {
			return true, m[1] != " "
		}
	}

	return false, false
}

// fenceOf is the opening run of a code fence (three or more backticks or tildes), or "".
func fenceOf(line string) string {
	for _, c := range []string{"`", "~"} {
		n := len(line) - len(strings.TrimLeft(line, c))
		if n >= 3 { //nolint:mnd // CommonMark's shortest fence.
			return line[:n]
		}
	}

	return ""
}

// Marker is the first line of a comment of kind about digest.
func Marker(kind, digest string) string {
	return Prefix + kind + " " + digest + markerEnd
}

// Parse reads a comment's first line as a Record, or reports false for any other comment.
func Parse(comment string) (Record, bool) {
	line, _, _ := strings.Cut(comment, "\n")

	rest, ok := strings.CutPrefix(strings.TrimRight(line, "\r"), Prefix)
	if !ok {
		return Record{}, false
	}

	rest, ok = strings.CutSuffix(rest, markerEnd)
	if !ok {
		return Record{}, false
	}

	kind, digest, ok := strings.Cut(rest, " ")
	if !ok || !slices.Contains([]string{KindSeal, KindUnseal, KindAfterSeal}, kind) || !digestRe.MatchString(digest) {
		return Record{}, false
	}

	return Record{Kind: kind, Digest: digest}, true
}

// Current reads the state from the bot's seal comments, oldest first.
func Current(records []Record) State {
	var s State

	for _, r := range records {
		switch r.Kind {
		case KindSeal:
			s = State{Sealed: r.Digest}
		case KindUnseal:
			s = State{}
		case KindAfterSeal:
			s.Flagged = r.Digest
		}
	}

	return s
}

// Decide is what a run does, from the state, whether Ready is ticked and the digest of the schedule's canonical form
// now ("" when the issue holds no valid schedule).
func Decide(s State, ticked bool, digest string) Action {
	switch {
	case s.Sealed == "" && ticked && digest != "":
		return Seal
	case s.Sealed != "" && !ticked:
		return Unseal
	case s.Sealed != "" && digest != s.Sealed && flagKey(digest) != s.Flagged:
		return AfterSeal
	default:
		return None
	}
}

// flagKey is the digest an after-seal comment records: the schedule's, or the sealed digest's opposite for an issue
// that holds no valid schedule any more, so that state is flagged once too.
func flagKey(digest string) string {
	if digest == "" {
		return "sha256:" + strings.Repeat("0", 64) //nolint:mnd // A SHA-256 digest's length in hex.
	}

	return digest
}

// NewPeople builds People from the creator and the authors of the description's edits, oldest first.
func NewPeople(creator string, edits []string) People {
	p := People{Creator: creator, Actor: creator}

	for _, e := range edits {
		if e == "" {
			continue
		}

		if !slices.Contains(p.Editors, e) {
			p.Editors = append(p.Editors, e)
		}

		p.Actor = e
	}

	return p
}

// Text is the version in words: "canned-schedules-companion 0.4.1 (canned-schedules 0.3.10), schema 2026-11-18,
// options sha256:…".
func (v Version) Text() string {
	parts := []string{strings.Replace(v.Tool, "@", " ", 1)}
	if v.Core != "" {
		parts[0] += " (canned-schedules " + strings.TrimPrefix(v.Core, "v") + ")"
	}

	if v.Schema != "" {
		parts = append(parts, "schema "+v.Schema)
	}

	if v.Options != "" {
		parts = append(parts, "options sha256:"+v.Options)
	}

	return strings.Join(parts, ", ")
}

// Comment is the comment that seals digest. Only the actor, who ticked Ready, is mentioned; the others are named
// without a notification.
func Comment(digest string, p People, v Version, mergeRequest string) string {
	var b strings.Builder

	b.WriteString(Marker(KindSeal, digest) + "\n")
	b.WriteString("**Sealed:** @" + p.Actor + " ticked Ready, so this schedule is final: `" + digest + "`, the " +
		"digest of its canonical form. Prose may still change; the schedule may not.\n\n")
	b.WriteString("- Opened by " + name(p.Creator) + "\n")

	if len(p.Editors) > 0 {
		names := make([]string, 0, len(p.Editors))
		for _, e := range p.Editors {
			names = append(names, name(e))
		}

		b.WriteString("- Edited by " + strings.Join(names, ", ") + "\n")
	}

	b.WriteString("- Ready ticked by " + name(p.Actor) + "\n")
	b.WriteString("- Checked with " + v.Text() + "\n\n")
	b.WriteString("A " + mergeRequest + " that adds this schedule closes the issue. To change the schedule, untick " +
		"Ready, edit it and tick Ready again.\n")

	return b.String()
}

// UnsealComment says that Ready was unticked, mentioning who did it.
func UnsealComment(sealed string, p People) string {
	return Marker(KindUnseal, sealed) + "\n" + "**Unsealed:** @" + p.Actor + " unticked Ready, so `" + sealed +
		"` is no longer final. Tick Ready again when the schedule is done.\n"
}

// AfterSealComment flags an edit that changed the sealed schedule (digest "" when the issue holds no valid schedule
// any more), mentioning who made it. mergeRequest is the forge's word for one ("merge request", "pull request").
func AfterSealComment(sealed, digest string, p People, mergeRequest string) string {
	now := "a different schedule (`" + digest + "`)"
	if digest == "" {
		now = "no valid schedule"
	}

	return Marker(KindAfterSeal, flagKey(digest)) + "\n" + "**Changed after the seal:** @" + p.Actor +
		" edited the issue after Ready was ticked, and it now holds " + now + ". The change isn't part of the " +
		"sealed schedule (`" + sealed + "`), which is still the one a " + mergeRequest + " has to match. To seal the " +
		"change, untick Ready, then tick it again.\n"
}

// name shows a login without notifying it.
func name(login string) string {
	if login == "" {
		return "someone the forge doesn't name"
	}

	return "`" + login + "`"
}
