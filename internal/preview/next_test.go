package preview_test

import (
	"net/url"
	"strings"
	"testing"

	cs "github.com/iilei/canned-schedules"

	"github.com/iilei/canned-schedules-companion/internal/playground"
	"github.com/iilei/canned-schedules-companion/internal/preview"
)

const nightIssue = "# Night Shift\n\nWe need cover overnight.\n\n> [!SCHEDULE-STATE] Medium\n" +
	"> - `22:00` to `06:00` MON-FRI\n"

func next(t *testing.T, forge string, exists bool) *preview.Next {
	t.Helper()

	n, err := preview.NewNext(&playground.Options{Forge: forge, Project: "group/catalog", Branch: "main"},
		func(string) bool { return exists })
	if err != nil {
		t.Fatal(err)
	}

	return n
}

func renderNext(t *testing.T, src string, n *preview.Next) string {
	t.Helper()

	res, err := preview.Render(
		[]byte(src),
		"request.md",
		&cs.Options{Preview: &cs.PreviewOptions{}},
		nil,
		n,
		false,
		"test",
	)
	if err != nil {
		t.Fatal(err)
	}

	return string(res.Files[preview.Comment])
}

func canonicalOf(t *testing.T, src string) string {
	t.Helper()

	r, err := cs.Evaluate([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}

	c, err := r.Canonical()
	if err != nil {
		t.Fatal(err)
	}

	return string(c)
}

func TestNextNewFile(t *testing.T) {
	t.Parallel()

	c := renderNext(t, nightIssue, next(t, playground.GitLab, false))
	canonical := canonicalOf(t, nightIssue)

	digest, ok := preview.ParseCanonical(c)
	if !ok || digest != preview.CanonicalDigest([]byte(canonical)) {
		t.Errorf("canonical line: %q, %v", digest, ok)
	}

	want := "https://gitlab.com/group/catalog/-/new/main?file_name=schedules/night-shift.canned-schedule.md&content=" +
		strings.ReplaceAll(url.QueryEscape(canonical), "+", "%20")
	if !strings.Contains(c, "**Next step:** [Create a merge request]("+want+") that adds "+
		"`schedules/night-shift.canned-schedule.md` with this schedule, from your own account.\n") {
		t.Errorf("want the prefilled new-file link, got:\n%s", c)
	}

	if strings.Contains(c, "Schedule to copy") {
		t.Error("a prefilled link needs nothing to copy")
	}

	if gh := renderNext(t, nightIssue, next(t, playground.GitHub, false)); !strings.Contains(gh,
		"[Create a pull request](https://github.com/group/catalog/new/main?filename=schedules/") {
		t.Errorf("GitHub: %s", gh)
	}
}

func TestNextExistingFile(t *testing.T) {
	t.Parallel()

	c := renderNext(t, nightIssue, next(t, playground.GitLab, true))

	if !strings.Contains(c, "`schedules/night-shift.canned-schedule.md` is in the catalog already. Copy the "+
		"schedule below, [open the file for editing](https://gitlab.com/group/catalog/-/edit/main/schedules/"+
		"night-shift.canned-schedule.md)") {
		t.Errorf("want the edit link, got:\n%s", c)
	}

	if !strings.Contains(c, "<details><summary>Schedule to copy</summary>\n\n~~~~~~~~markdown\n"+
		canonicalOf(t, nightIssue)+"~~~~~~~~\n") {
		t.Errorf("want the canonical form to copy, got:\n%s", c)
	}

	// Whether the file exists changes the comment, so it is part of the stamp.
	a, _ := preview.ParseStamp(c)
	b, _ := preview.ParseStamp(renderNext(t, nightIssue, next(t, playground.GitLab, false)))

	if a.Args == b.Args {
		t.Error("the stamp must change when the file comes or goes")
	}
}

func TestNextTooLong(t *testing.T) {
	t.Parallel()

	var b strings.Builder

	b.WriteString("# Long Rota\n")

	for range 160 {
		b.WriteString("\n> [!SCHEDULE-STATE] Medium\n> - `01:00` to `02:00` MON\n")
	}

	c := renderNext(t, b.String(), next(t, playground.GitLab, false))

	if !strings.Contains(c, "this schedule is too long for a prefilled link. Copy it below, [create "+
		"`schedules/long-rota.canned-schedule.md`](https://gitlab.com/group/catalog/-/new/main?file_name="+
		"schedules/long-rota.canned-schedule.md&content=)") || !strings.Contains(c, "Schedule to copy") {
		t.Errorf("want the empty new-file page and the text to copy, got:\n%s", c)
	}
}

func TestNextOnlyForValid(t *testing.T) {
	t.Parallel()

	c := renderNext(t, "# Night Shift!\n", next(t, playground.GitLab, false))
	if strings.Contains(c, "Next step") || strings.Contains(c, preview.CanonicalMarker) {
		t.Errorf("an invalid schedule gets no next step and no digest:\n%s", c)
	}
}

func TestNextAndFiddleExclude(t *testing.T) {
	t.Parallel()

	u, _ := url.Parse("https://schedules.example.com/")
	if _, err := preview.Render([]byte(nightIssue), "request.md", &cs.Options{Preview: &cs.PreviewOptions{}}, u,
		next(t, playground.GitLab, false), false, "test"); err == nil {
		t.Error("a playground link and direct links exclude each other")
	}
}

func TestNewNextCatalogDir(t *testing.T) {
	t.Parallel()

	for _, dir := range []string{"../up", "/abs", ".hidden", "a//b"} {
		if _, err := preview.NewNext(&playground.Options{
			Forge: playground.GitLab, Project: "g/p", Branch: "main", CatalogDir: dir,
		}, nil); err == nil {
			t.Errorf("--catalog-dir %q must be refused", dir)
		}
	}
}

func TestParseCanonical(t *testing.T) {
	t.Parallel()

	d := preview.CanonicalDigest([]byte("x"))

	for in, ok := range map[string]bool{
		"marker\n" + preview.CanonicalLine(d) + "\nrest":                           true,
		"marker\r\n" + preview.CanonicalLine(d) + "\r\nrest":                       true,
		"marker\nrest\n" + preview.CanonicalLine(d):                                false, // only the second line
		"marker\n" + preview.CanonicalLine("sha256:abc"):                           false,
		"marker\n" + preview.CanonicalLine(strings.ToUpper(d)):                     false,
		"marker\n" + preview.CanonicalMarker + d + " trailing " + "-->":            false,
		"marker\n" + preview.CanonicalLine(strings.Replace(d, "sha256", "md5", 1)): false,
	} {
		if got, gotOK := preview.ParseCanonical(in); gotOK != ok || (ok && got != d) {
			t.Errorf("%q: %q, %v; want %v", in, got, gotOK, ok)
		}
	}
}

// TestReadyGate: with ready, the next step waits for the issue's Ready box.
func TestReadyGate(t *testing.T) {
	t.Parallel()

	opts := &cs.Options{Preview: &cs.PreviewOptions{}}
	u, _ := url.Parse("https://schedules.example.com/")

	comment := func(body string, ready bool) string {
		t.Helper()

		res, err := preview.Render([]byte(body), "request.md", opts, u, nil, ready, "test")
		if err != nil {
			t.Fatal(err)
		}

		return string(res.Files[preview.Comment])
	}

	if c := comment(nightIssue+"\n- [ ] Ready\n", true); !strings.Contains(c, "tick **Ready** at the end") ||
		strings.Contains(c, preview.ProposeLabel) {
		t.Errorf("unticked: want the request to tick, no link:\n%s", c)
	}

	if c := comment(nightIssue, true); !strings.Contains(c, "add the line `- [x] Ready`") {
		t.Errorf("no box: want the line to add:\n%s", c)
	}

	if c := comment(nightIssue+"\n- [x] Ready\n", true); !strings.Contains(c, preview.ProposeLabel) ||
		strings.Contains(c, "tick **Ready**") {
		t.Errorf("ticked: want the playground link:\n%s", c)
	}

	if c := comment(nightIssue, false); !strings.Contains(c, preview.ProposeLabel) {
		t.Errorf("without --ready the link shows at once:\n%s", c)
	}

	// The digest is there either way: it is what Ready seals.
	if _, ok := preview.ParseCanonical(comment(nightIssue+"\n- [ ] Ready\n", true)); !ok {
		t.Error("the canonical digest belongs in the comment before the tick too")
	}

	a, _ := preview.ParseStamp(comment(nightIssue, true))
	b, _ := preview.ParseStamp(comment(nightIssue, false))

	if a.Args == b.Args {
		t.Error("--ready changes the comment, so it belongs in the stamp")
	}
}
