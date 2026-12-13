package review

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Forges, as review post names them.
const (
	GitHub = "github"
	GitLab = "gitlab"
)

// LinkMarker starts the note on a merge request that names the issues its schedules come from.
const LinkMarker = "<!-- canned-schedules:issue-link "

// ClosesMarker starts the block the review keeps at the end of a merge request's description: "Closes #N" lines,
// one per issue the merge closes. Only the review writes it, and it replaces or removes it as the schedules change.
const ClosesMarker = "<!-- canned-schedules:closes -->"

// proposedPrefix starts the note on an issue that names a merge request proposing its schedule; ProposedMarker adds
// the request.
const proposedPrefix = "<!-- canned-schedules:proposed-in "

// Proposed is a valid schedule file of a merge request and the digest of its canonical form.
type Proposed struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Canonical string `json:"canonical"`
}

// Candidate is an open issue whose preview comment vouches for a valid schedule: the issue's number, who opened it
// and the digest of the schedule's canonical form.
type Candidate struct {
	Author    string
	Canonical string
	Issue     int
}

// Match is a proposed file and the issues that hold the same schedule.
type Match struct {
	File   Proposed
	Issues []Candidate
}

// Matches pairs each proposed file with the candidates whose schedule has the same canonical form, in the files'
// order; files without a candidate are left out.
func Matches(files []Proposed, issues []Candidate) []Match {
	var out []Match

	for _, f := range files {
		m := Match{File: f}

		for _, c := range issues {
			if c.Canonical == f.Canonical {
				m.Issues = append(m.Issues, c)
			}
		}

		if len(m.Issues) > 0 {
			out = append(out, m)
		}
	}

	return out
}

// Closing are the issues the merge closes: those matched by exactly one issue each, sorted, without repeats. A file
// whose schedule several issues hold closes none of them, since nobody can tell which one it answers.
func Closing(ms []Match) []int {
	var out []int

	for _, m := range ms {
		if len(m.Issues) == 1 {
			out = append(out, m.Issues[0].Issue)
		}
	}

	slices.Sort(out)

	return slices.Compact(out)
}

// LinkNote is the note on a merge request about the issues its schedules come from. hadNote says whether the request
// has one already: without matches, a request that never had one gets none (""), one that had gets a note saying
// that no issue has sealed its schedules any more.
func LinkNote(forge string, ms []Match, hadNote bool) string {
	if len(ms) == 0 && !hadNote {
		return ""
	}

	var b strings.Builder

	b.WriteString(LinkMarker + "-->\n")

	if len(ms) == 0 {
		b.WriteString("No open issue has sealed the schedules of this " + request(forge) + " (any more).\n")

		return b.String()
	}

	for _, m := range ms {
		if len(m.Issues) == 1 {
			c := m.Issues[0]
			fmt.Fprintf(&b, "- `%s` is the schedule of #%d, opened by @%s. Merging this %s closes #%d.\n",
				m.File.Path, c.Issue, c.Author, request(forge), c.Issue)

			continue
		}

		refs := make([]string, 0, len(m.Issues))
		for _, c := range m.Issues {
			refs = append(refs, fmt.Sprintf("#%d (@%s)", c.Issue, c.Author))
		}

		fmt.Fprintf(&b, "- `%s` is the schedule of several open issues: %s. None of them is closed by the merge; "+
			"close the ones it answers by hand.\n", m.File.Path, strings.Join(refs, ", "))
	}

	return b.String()
}

// ProposedMarker is the marker of the note on an issue that names merge request number, so each request keeps its
// own note on the issue.
func ProposedMarker(forge string, number int) string {
	return proposedPrefix + Ref(forge, number) + " "
}

// ProposedNote is the note on an issue whose schedule merge request number, opened by author, proposes.
func ProposedNote(forge string, number int, author string) string {
	return ProposedMarker(forge, number) + "-->\n" +
		fmt.Sprintf("Proposed in %s by @%s, from their own account. The issue closes when it is merged.\n",
			Ref(forge, number), author)
}

// Ref is how a forge writes a reference to merge request number within the project: !N on GitLab, #N on GitHub.
func Ref(forge string, number int) string {
	if forge == GitHub {
		return "#" + strconv.Itoa(number)
	}

	return "!" + strconv.Itoa(number)
}

func request(forge string) string {
	if forge == GitHub {
		return "pull request"
	}

	return "merge request"
}

// SetCloses replaces the review's block at the end of description with one "Closes #N" line per issue, or removes
// it when issues is empty. Both forges close a referenced issue when the request is merged into the default branch.
// Text outside the block stays as the author wrote it.
func SetCloses(description string, issues []int) string {
	lines := strings.Split(strings.ReplaceAll(description, "\r\n", "\n"), "\n")
	kept := lines

	if i := slices.Index(lines, ClosesMarker); i >= 0 {
		end := i + 1
		for end < len(lines) && strings.HasPrefix(lines[end], "Closes #") {
			end++
		}

		kept = append(slices.Clone(lines[:i]), lines[end:]...)
	}

	out := strings.TrimRight(strings.Join(kept, "\n"), "\n")

	if len(issues) == 0 {
		return out
	}

	var b strings.Builder

	if out != "" {
		b.WriteString(out + "\n\n")
	}

	b.WriteString(ClosesMarker)

	for _, n := range issues {
		b.WriteString("\nCloses #" + strconv.Itoa(n))
	}

	return b.String()
}
