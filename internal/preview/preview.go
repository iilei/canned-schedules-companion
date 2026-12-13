// Package preview is the local part of step 1, issue feedback: it evaluates a schedule proposal (an issue body) and
// produces the files a forge step posts or uploads, without touching the network or the file system.
package preview

import (
	"bytes"
	"errors"
	"net/url"
	"strings"

	cs "github.com/iilei/canned-schedules"
)

// WeekPlaceholder marks where the forge step puts the week, under the preview and above the next step; the step
// removes it when there is no image to show.
const WeekPlaceholder = "<!-- canned-schedules:week -->\n"

// File names in the output directory, the same as the consumer example's schedule:check task.
const (
	ReportMarkdown = "report.md"
	ReportJSON     = "report.json"
	Comment        = "comment.md"
	ScheduleJSON   = "schedule.json"
	ScheduleText   = "schedule.txt"
	ScheduleSVG    = "schedule.svg"
)

// minFence is the shortest fence around the text form; it grows past any tilde run inside.
const minFence = 8

// NoSchedule is the comment's text, after the marker line, for a proposal that holds no schedule directive: an issue
// that only asks about the syntax, or one whose schedule was edited away. Forge steps post it only over an earlier
// comment, so the issue keeps no stale preview, and never start a comment with it.
const NoSchedule = "This issue holds no schedule (any more), so there is nothing to check.\n"

// Names lists every file Render can produce, so a caller can remove stale ones first.
var Names = []string{ReportMarkdown, ReportJSON, Comment, ScheduleJSON, ScheduleText, ScheduleSVG}

var errFiddleAndNext = errors.New("a playground link and direct links exclude each other: the playground is the " +
	"next step where a team hosts one")

// Result is what Render produced: file name → content. A valid schedule has every file, an invalid one only the
// reports and the comment.
type Result struct {
	Files map[string][]byte
	Valid bool
	// Schedule is false for text without a schedule directive (Result.HasDirectives in the core): it gets the
	// reports and the NoSchedule comment, and is neither valid nor an error.
	Schedule bool
}

// Render evaluates src (named file in the reports) with opts, which must plan a preview (opts.Preview). A valid
// schedule's comment carries the digest of its canonical form (CanonicalLine) and a next step: with a fiddle base
// (a playground the team hosts, the recommended setup) a link to it with the canonical form, to propose it there;
// with next (a catalog without a playground) direct links to the forge's pages. An invalid schedule's comment links
// to the playground with the text as written, so it shows the errors at their lines. Next and fiddle exclude each
// other. With ready, the next step waits for the issue's Ready box (seal.Ready): until it is ticked, the comment asks
// for the tick instead. tool names the program and its version in the comment's stamp. The error is only for unusable options or
// a rendering bug; document problems are in the reports and the comment.
func Render(src []byte, file string, opts *cs.Options, fiddle *url.URL, next *Next, ready bool, tool string,
) (*Result, error) {
	if fiddle != nil && next != nil {
		return nil, errFiddleAndNext
	}

	r, err := cs.Evaluate(src, opts)
	if err != nil {
		return nil, err
	}

	rep := r.Report(file)
	res := &Result{Valid: r.Valid(), Schedule: r.HasDirectives(), Files: map[string][]byte{}}

	if res.Files[ReportMarkdown], err = rep.Markdown(); err != nil {
		return nil, err
	}

	if res.Files[ReportJSON], err = rep.JSON(); err != nil {
		return nil, err
	}

	stamp := Stamp{Body: BodyDigest(src), Tool: ToolName(tool), Args: ArgsDigest(opts, fiddle, stampExtra(next, r,
		ready)...)}

	if !res.Schedule {
		res.Valid = false
		res.Files[Comment] = []byte(stamp.Line() + "\n" + NoSchedule)

		return res, nil
	}

	if r.Valid() {
		if res.Files[ScheduleJSON], err = r.JSON(); err != nil {
			return nil, err
		}

		if res.Files[ScheduleText], err = r.Text(false); err != nil {
			return nil, err
		}

		if res.Files[ScheduleSVG], err = r.SVG(cs.SVGOptions{Theme: cs.ThemeAuto}); err != nil {
			return nil, err
		}
	}

	if !r.Valid() {
		res.Files[Comment] = comment(stamp, "", res.Files[ReportMarkdown], nil)
		if fiddle != nil {
			res.Files[Comment] = append(res.Files[Comment], fiddleLine(fiddle, src, opts, FiddleLabel)...)
		}

		return res, nil
	}

	gate := ""
	if ready {
		gate = readyHint(string(src))
	}

	if res.Files[Comment], err = validComment(r, res, stamp, opts, fiddle, next, gate); err != nil {
		return nil, err
	}

	return res, nil
}

// stampExtra is what else changes the comment: the direct links' setup and the Ready gate.
func stampExtra(next *Next, r *cs.Result, ready bool) []string {
	extra := next.key(r)
	if ready {
		extra = append(extra, "ready")
	}

	return extra
}

// validComment is a valid schedule's comment: the canonical form's digest, the report, the preview and the next step,
// or gate in its place while the Ready box waits for its tick.
func validComment(r *cs.Result, res *Result, stamp Stamp, opts *cs.Options, fiddle *url.URL, next *Next,
	gate string,
) ([]byte, error) {
	canonical, err := r.Canonical()
	if err != nil {
		return nil, err
	}

	c := comment(stamp, CanonicalDigest(canonical), res.Files[ReportMarkdown], res.Files[ScheduleText])

	switch {
	case gate != "":
		c = append(c, gate...)
	case fiddle != nil:
		c = append(c, fiddleLine(fiddle, canonical, opts, ProposeLabel)...)
	case next != nil:
		c = append(c, next.section(cs.FileName(r.Output.Name), canonical)...)
	}

	return c, nil
}

// comment is the stamped marker, the canonical form's digest (valid schedules only), the report and, for a valid
// schedule, the text form inside a fence, so nothing in it renders as Markdown. A forge step may append links to the
// files it uploaded.
func comment(stamp Stamp, canonical string, report, text []byte) []byte {
	var b bytes.Buffer

	b.WriteString(stamp.Line() + "\n")

	if canonical != "" {
		b.WriteString(CanonicalLine(canonical) + "\n")
	}

	b.Write(report)

	if text != nil {
		f := Fence(string(text))
		b.WriteString("\n<details open><summary>Preview</summary>\n\n" + f + "text\n")
		b.Write(text)
		b.WriteString(f + "\n\n</details>\n" + WeekPlaceholder)
	}

	return b.Bytes()
}

// IsNoSchedule reports whether comment is the NoSchedule comment Render wrote for text without a schedule.
func IsNoSchedule(comment []byte) bool {
	_, rest, ok := strings.Cut(string(comment), "\n")

	return ok && rest == NoSchedule
}

// Fence returns a tilde fence longer than any tilde run in text, at least minFence long.
func Fence(text string) string {
	longest, run := 0, 0

	for _, c := range text {
		if c == '~' {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}

	return strings.Repeat("~", max(minFence, longest+1))
}
