package review_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/iilei/canned-schedules-companion/internal/review"
)

func TestMatchesAndClosing(t *testing.T) {
	t.Parallel()

	files := []review.Proposed{
		{Path: "schedules/a.canned-schedule.md", Canonical: "sha256:a"},
		{Path: "schedules/b.canned-schedule.md", Canonical: "sha256:b"},
		{Path: "schedules/c.canned-schedule.md", Canonical: "sha256:c"},
	}
	issues := []review.Candidate{
		{Issue: 12, Author: "alice", Canonical: "sha256:a"},
		{Issue: 15, Author: "bob", Canonical: "sha256:b"},
		{Issue: 16, Author: "carol", Canonical: "sha256:b"},
		{Issue: 20, Author: "dave", Canonical: "sha256:z"},
	}

	ms := review.Matches(files, issues)
	if len(ms) != 2 || ms[0].File.Path != files[0].Path || len(ms[1].Issues) != 2 {
		t.Fatalf("matches %+v", ms)
	}

	// b is held by two issues: neither is closed.
	if got := review.Closing(ms); !slices.Equal(got, []int{12}) {
		t.Errorf("closing %v", got)
	}

	note := review.LinkNote(review.GitLab, ms, false)
	if !strings.HasPrefix(note, review.LinkMarker) ||
		!strings.Contains(note, "`schedules/a.canned-schedule.md` is the schedule of #12, opened by @alice. "+
			"Merging this merge request closes #12.") ||
		!strings.Contains(note, "several open issues: #15 (@bob), #16 (@carol). None of them is closed") {
		t.Errorf("note:\n%s", note)
	}
}

func TestLinkNoteWithoutMatches(t *testing.T) {
	t.Parallel()

	if got := review.LinkNote(review.GitHub, nil, false); got != "" {
		t.Errorf("no note is started to say nothing matches: %q", got)
	}

	if got := review.LinkNote(review.GitHub, nil, true); !strings.Contains(got,
		"No open issue has sealed the schedules of this pull request (any more).") {
		t.Errorf("an earlier note is updated: %q", got)
	}
}

func TestProposedNote(t *testing.T) {
	t.Parallel()

	if got := review.ProposedNote(review.GitLab, 34, "bob"); !strings.HasPrefix(got, review.ProposedMarker(
		review.GitLab, 34)) || !strings.Contains(got, "Proposed in !34 by @bob") {
		t.Errorf("GitLab: %q", got)
	}

	if got := review.ProposedNote(review.GitHub, 34, "bob"); !strings.Contains(got, "Proposed in #34 by @bob") {
		t.Errorf("GitHub: %q", got)
	}

	// Each request keeps its own note on the issue.
	if review.ProposedMarker(review.GitLab, 3) == review.ProposedMarker(review.GitLab, 34)[:len(
		review.ProposedMarker(review.GitLab, 3))] {
		t.Error("the marker of !3 must not be a prefix of !34's")
	}
}

func TestSetCloses(t *testing.T) {
	t.Parallel()

	block := review.ClosesMarker + "\nCloses #12\nCloses #14"

	for _, c := range []struct {
		name, in, want string
		issues         []int
	}{
		{"empty description", "", block, []int{12, 14}},
		{"appended", "Covers the night.\n", "Covers the night.\n\n" + block, []int{12, 14}},
		{"replaced", "Text\n\n" + review.ClosesMarker + "\nCloses #9", "Text\n\n" + block, []int{12, 14}},
		{"removed", "Text\n\n" + review.ClosesMarker + "\nCloses #9\n", "Text", nil},
		{"text after the block stays", review.ClosesMarker + "\nCloses #9\nThanks!", "Thanks!", nil},
		{"CRLF", "Text\r\n", "Text\n\n" + block, []int{12, 14}},
		{"nothing to do", "Text", "Text", nil},
	} {
		if got := review.SetCloses(c.in, c.issues); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}
