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

	for _, kind := range []string{seal.KindSeal, seal.KindUnseal, seal.KindAfterSeal, seal.KindLapse} {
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
		seal.Marker(seal.KindSeal, digestA+" rules=sha256:abc"),
		seal.Marker(seal.KindUnseal, digestA+" rules=sha256:"+strings.Repeat("1", 64)), // rules only on a seal
		seal.Marker(seal.KindSeal, digestA+" x y"),
		"<!-- canned-schedules:issue-preview sha256=… -->",
	} {
		if _, ok := seal.Parse(bad); ok {
			t.Errorf("%q must not parse", bad)
		}
	}
}

func TestCurrentAndDecide(t *testing.T) {
	t.Parallel()

	var (
		rulesA = "sha256:" + strings.Repeat("1", 64)
		rulesB = "sha256:" + strings.Repeat("2", 64)
		sealA  = seal.Record{Kind: seal.KindSeal, Digest: digestA, Rules: rulesA}
		old    = seal.Record{Kind: seal.KindSeal, Digest: digestA} // from before rules were recorded
		flagB  = seal.Record{Kind: seal.KindAfterSeal, Digest: digestB}
		lapseA = seal.Record{Kind: seal.KindLapse, Digest: digestA}
		unseal = seal.Record{Kind: seal.KindUnseal, Digest: digestA}
	)

	for _, c := range []struct {
		name    string
		records []seal.Record
		ticked  bool
		digest  string
		rules   string
		want    seal.Action
	}{
		{"nothing yet, not ticked", nil, false, digestA, rulesA, seal.None},
		{"ticked", nil, true, digestA, rulesA, seal.Seal},
		{"ticked, invalid", nil, true, "", "", seal.None},
		{"sealed, same", []seal.Record{sealA}, true, digestA, rulesA, seal.None},
		{"sealed, changed", []seal.Record{sealA}, true, digestB, rulesA, seal.AfterSeal},
		{"sealed, now invalid", []seal.Record{sealA}, true, "", "", seal.AfterSeal},
		{"changed, flagged", []seal.Record{sealA, flagB}, true, digestB, rulesA, seal.None},
		{"changed back", []seal.Record{sealA, flagB}, true, digestA, rulesA, seal.None},
		{"unticked", []seal.Record{sealA}, false, digestB, rulesA, seal.Unseal},
		{"unsealed, ticked again", []seal.Record{sealA, unseal}, true, digestB, rulesA, seal.Seal},
		// New rules.
		{"new rules, same schedule", []seal.Record{sealA}, true, digestA, rulesB, seal.CarryOver},
		{"new rules, other schedule", []seal.Record{sealA}, true, digestB, rulesB, seal.Lapse},
		{"new rules, flagged edit", []seal.Record{sealA, flagB}, true, digestB, rulesB, seal.Lapse},
		{"new rules, now invalid", []seal.Record{sealA}, true, "", "", seal.AfterSeal},
		{"new rules, unticked", []seal.Record{sealA}, false, digestA, rulesB, seal.Unseal},
		{"old seal, same schedule", []seal.Record{old}, true, digestA, rulesA, seal.CarryOver},
		{
			"carried over",
			[]seal.Record{old, {Kind: seal.KindSeal, Digest: digestA, Rules: rulesA}},
			true, digestA,
			rulesA, seal.None,
		},
		// A lapsed seal waits for the untick, then the next tick seals again.
		{"lapsed, still ticked", []seal.Record{sealA, lapseA}, true, digestB, rulesB, seal.None},
		{"lapsed, unticked", []seal.Record{sealA, lapseA}, false, digestB, rulesB, seal.Acknowledge},
		{"acknowledged, ticked", []seal.Record{sealA, lapseA, unseal}, true, digestB, rulesB, seal.Seal},
	} {
		if got := seal.Decide(seal.Current(c.records), c.ticked, c.digest, c.rules); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}

	// An invalid schedule after the seal is flagged once, like any other change.
	flagged, _ := seal.Parse(seal.AfterSealComment(digestA, "", seal.NewPeople("bob", nil), "merge request"))
	if got := seal.Decide(seal.Current([]seal.Record{sealA, flagged}), true, "", ""); got != seal.None {
		t.Errorf("an invalid schedule flagged once is flagged again: %v", got)
	}

	// The records the comments write read back as their records.
	v := seal.Version{Tool: "t"}
	for _, c := range []struct {
		comment string
		want    seal.Record
	}{
		{seal.Comment(digestA, rulesA, seal.NewPeople("a", nil), v, "merge request"), sealA},
		{seal.Comment(digestA, "", seal.NewPeople("a", nil), v, "merge request"), old},
		{seal.CarryOverComment(digestA, rulesB, v), seal.Record{Kind: seal.KindSeal, Digest: digestA, Rules: rulesB}},
		{seal.LapseComment(digestA, digestB, seal.NewPeople("a", nil), v), lapseA},
		{seal.AcknowledgeComment(digestA, seal.NewPeople("a", nil)), unseal},
	} {
		if got, ok := seal.Parse(c.comment); !ok || got != c.want {
			t.Errorf("%q: %+v, want %+v", c.comment, got, c.want)
		}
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

	c := seal.Comment(digestA, "", p, v, "merge request")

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
