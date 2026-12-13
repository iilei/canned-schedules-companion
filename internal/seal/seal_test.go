package seal_test

import (
	"strings"
	"testing"

	"github.com/iilei/canned-schedules-companion/internal/seal"
)

var (
	digestA = "sha256:" + strings.Repeat("a", 64)
	digestB = "sha256:" + strings.Repeat("b", 64)
)

func TestReady(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		body        string
		box, ticked bool
	}{
		{"# S\n\n- [ ] Ready\n", true, false},
		{"# S\n\n- [x] Ready\n", true, true},
		{"# S\r\n\r\n* [X] Ready  \r\n", true, true},
		{"- [x] Ready", true, true},
		{"# S\n", false, false},
		{"  - [x] Ready\n", false, false},         // nested: not the issue's box
		{"> - [x] Ready\n", false, false},         // quoted
		{"- [x] Ready now\n", false, false},       // another item
		{"- [x] ready\n", false, false},           // the template's spelling only
		{"```\n- [x] Ready\n```\n", false, false}, // code
		{"~~~~\n```\n- [x] Ready\n~~~~\n- [ ] Ready\n", true, false},
		{"- [ ] Ready\n- [x] Ready\n", true, false}, // the first decides
	} {
		if box, ticked := seal.Ready(c.body); box != c.box || ticked != c.ticked {
			t.Errorf("%q: box %v ticked %v, want %v %v", c.body, box, ticked, c.box, c.ticked)
		}
	}
}

func TestParse(t *testing.T) {
	t.Parallel()

	for _, kind := range []string{seal.KindSeal, seal.KindUnseal, seal.KindAfterSeal} {
		r, ok := seal.Parse(seal.Marker(kind, digestA) + "\r\ntext")
		if !ok || r.Kind != kind || r.Digest != digestA {
			t.Errorf("%s: %+v, %v", kind, r, ok)
		}
	}

	for _, bad := range []string{
		"text\n" + seal.Marker(seal.KindSeal, digestA), // not the first line
		seal.Marker("sealed", digestA),
		seal.Marker(seal.KindSeal, "sha256:abc"),
		seal.Marker(seal.KindSeal, strings.ToUpper(digestA)),
		"<!-- canned-schedules:issue-preview sha256=… -->",
	} {
		if _, ok := seal.Parse(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestCurrentAndDecide(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name    string
		records []seal.Record
		ticked  bool
		digest  string
		want    seal.Action
	}{
		{"nothing yet, not ticked", nil, false, digestA, seal.None},
		{"ticked", nil, true, digestA, seal.Seal},
		{"ticked, invalid", nil, true, "", seal.None},
		{"sealed, same", []seal.Record{{seal.KindSeal, digestA}}, true, digestA, seal.None},
		{"sealed, changed", []seal.Record{{seal.KindSeal, digestA}}, true, digestB, seal.AfterSeal},
		{"sealed, now invalid", []seal.Record{{seal.KindSeal, digestA}}, true, "", seal.AfterSeal},
		{
			"changed, flagged",
			[]seal.Record{{seal.KindSeal, digestA}, {seal.KindAfterSeal, digestB}},
			true, digestB,
			seal.None,
		},
		{
			"changed back",
			[]seal.Record{{seal.KindSeal, digestA}, {seal.KindAfterSeal, digestB}},
			true, digestA,
			seal.None,
		},
		{"unticked", []seal.Record{{seal.KindSeal, digestA}}, false, digestB, seal.Unseal},
		{
			"unsealed, ticked again",
			[]seal.Record{{seal.KindSeal, digestA}, {seal.KindUnseal, digestA}},
			true, digestB,
			seal.Seal,
		},
	} {
		if got := seal.Decide(seal.Current(c.records), c.ticked, c.digest); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	// An invalid schedule after the seal is flagged once, like any other change.
	flagged, _ := seal.Parse(seal.AfterSealComment(digestA, "", seal.NewPeople("bob", nil), "merge request"))
	if got := seal.Decide(seal.Current([]seal.Record{{seal.KindSeal, digestA}, flagged}), true, ""); got != seal.None {
		t.Errorf("an invalid schedule flagged once is flagged again: %v", got)
	}
}

func TestPeople(t *testing.T) {
	t.Parallel()

	p := seal.NewPeople("alice", []string{"bob", "alice", "", "bob", "carol"})
	if p.Creator != "alice" || strings.Join(p.Editors, ",") != "bob,alice,carol" || p.Actor != "carol" {
		t.Errorf("%+v", p)
	}

	if p := seal.NewPeople("alice", nil); p.Actor != "alice" || len(p.Editors) != 0 {
		t.Errorf("created ticked: %+v", p)
	}
}

func TestComments(t *testing.T) {
	t.Parallel()

	p := seal.NewPeople("alice", []string{"bob", "carol"})
	v := seal.Version{
		Tool: "canned-schedules-companion@0.4.1", Core: "v0.3.10", Schema: "2026-11-18", Options: "0123",
	}

	c := seal.Comment(digestA, p, v, "merge request")

	for _, want := range []string{
		seal.Marker(seal.KindSeal, digestA) + "\n",
		"**Sealed:** @carol ticked Ready",
		"- Opened by `alice`\n- Edited by `bob`, `carol`\n- Ready ticked by `carol`\n",
		"- Checked with canned-schedules-companion 0.4.1 (canned-schedules 0.3.10), schema 2026-11-18, " +
			"options sha256:0123\n",
		"A merge request that adds this schedule closes the issue.",
	} {
		if !strings.Contains(c, want) {
			t.Errorf("seal comment lacks %q:\n%s", want, c)
		}
	}

	// Only the actor is notified.
	if strings.Count(c, "@") != 1 {
		t.Errorf("one mention only:\n%s", c)
	}

	if u := seal.UnsealComment(digestA, p); !strings.HasPrefix(u, seal.Marker(seal.KindUnseal, digestA)) ||
		!strings.Contains(u, "@carol unticked Ready") {
		t.Errorf("unseal: %s", u)
	}

	if a := seal.AfterSealComment(digestA, digestB, p, "pull request"); !strings.HasPrefix(
		a,
		seal.Marker(
			seal.KindAfterSeal,
			digestB,
		),
	) || !strings.Contains(a, "@carol edited the issue after Ready was ticked") ||
		!strings.Contains(a, "the one a pull request has to match") {
		t.Errorf("after seal: %s", a)
	}

	if a := seal.AfterSealComment(
		digestA,
		"",
		p,
		"merge request",
	); !strings.Contains(
		a,
		"now holds no valid schedule",
	) {
		t.Errorf("after seal, invalid: %s", a)
	}
}
