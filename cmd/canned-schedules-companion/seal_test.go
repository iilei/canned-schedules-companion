package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	cs "github.com/iilei/canned-schedules"

	"github.com/iilei/canned-schedules-companion/internal/preview"
	"github.com/iilei/canned-schedules-companion/internal/seal"
)

// sealLab is a GitLab issue 7 in group/catalog, opened by alice, with its notes (GitLab's system notes included) in
// creation order.
type sealLab struct {
	body   string
	labels []string
	notes  []map[string]any
	mu     sync.Mutex
}

func (s *sealLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()

	const issue = "/projects/group%2Fcatalog/issues/7"

	switch path := r.URL.EscapedPath(); {
	case r.Header.Get("PRIVATE-TOKEN") != "secret":
		w.WriteHeader(http.StatusUnauthorized)
	case path == "/user":
		_, _ = w.Write([]byte(`{"username": "project_1_bot"}`))
	case path == "/projects/group%2Fcatalog/uploads":
		_, _ = w.Write([]byte(`{"url": "/uploads/abc/schedule.svg"}`))
	case path == issue && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"description": s.body, "labels": s.labels, "author": map[string]string{"username": "alice"},
			"web_url": "https://gitlab.example/group/catalog/-/issues/7",
		})
	case path == issue && r.Method == http.MethodPut:
		var in map[string]string

		_ = json.NewDecoder(r.Body).Decode(&in)

		if l := in["add_labels"]; l != "" {
			s.labels = append(s.labels, l)
		}

		if l := in["remove_labels"]; l != "" {
			s.labels = slices.DeleteFunc(s.labels, func(x string) bool { return x == l })
		}

		_, _ = w.Write([]byte("{}"))
	case path == issue+"/notes" && r.Method == http.MethodGet:
		if r.URL.Query().Get("page") != "1" {
			_, _ = w.Write([]byte("[]"))

			return
		}

		_ = json.NewEncoder(w).Encode(s.notes)
	case strings.HasPrefix(path, issue+"/notes"):
		var in map[string]string

		_ = json.NewDecoder(r.Body).Decode(&in)

		id := len(s.notes) + 1
		if r.Method == http.MethodPost {
			s.notes = append(s.notes, map[string]any{
				"id": id, "body": in["body"], "author": map[string]string{"username": "project_1_bot"},
			})
		} else {
			id, _ = strconv.Atoi(strings.TrimPrefix(path, issue+"/notes/"))
			for _, n := range s.notes {
				if n["id"] == id {
					n["body"] = in["body"]
				}
			}
		}

		_, _ = fmt.Fprintf(w, `{"id": %d}`, id)
	default:
		http.Error(w, "unexpected "+r.Method+" "+path, http.StatusNotFound)
	}
}

// edit changes the description as user did, with the system note GitLab writes for it.
func (s *sealLab) edit(user, body, note string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.body = body
	s.notes = append(s.notes, map[string]any{
		"id": len(s.notes) + 1, "body": note, "system": true, "author": map[string]string{"username": user},
	})
}

// bot lists the bot's notes, oldest first.
func (s *sealLab) bot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()

	var out []string

	for _, n := range s.notes {
		if n["author"].(map[string]string)["username"] == "project_1_bot" { //nolint:forcetypeassert // Our own data.
			out = append(out, n["body"].(string)) //nolint:forcetypeassert // Our own data.
		}
	}

	return out
}

func TestPreviewSeal(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "secret")

	const schedule = "# Night Shift\n\n> [!SCHEDULE-STATE] Medium\n> - `22:00` to `06:00` MON-FRI\n"

	lab := &sealLab{body: schedule + "\n- [ ] Ready\n"}
	srv := httptest.NewServer(lab)

	defer srv.Close()

	dir := t.TempDir()
	in, out := filepath.Join(dir, "issue.md"), filepath.Join(dir, "out")

	check := func(want int) string {
		t.Helper()

		lab.mu.Lock()
		body := lab.body
		lab.mu.Unlock()

		if err := os.WriteFile(in, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}

		var stdout, stderr bytes.Buffer
		if code := run([]string{"preview", "render", "--ready", "--out-dir", out, in}, &stdout, &stderr); code != want {
			t.Fatalf("render: exit %d: %s", code, stderr.String())
		}

		stdout.Reset()

		if code := run([]string{
			"preview", "post", "--forge", "gitlab", "--repo", "group/catalog", "--issue", "7", "--api-url", srv.URL,
			"--label", "Schedule", "--sealed-label", "Schedule ready", out,
		}, &stdout, &stderr); code != exitOK {
			t.Fatalf("post: exit %d: %s", code, stderr.String())
		}

		return stdout.String()
	}

	kinds := func() []string {
		var ks []string

		for _, b := range lab.bot() {
			if r, ok := seal.Parse(b); ok {
				ks = append(ks, r.Kind)
			}
		}

		return ks
	}

	// Valid, not ready: the preview asks for the tick, nothing is sealed.
	check(exitOK)

	if bot := lab.bot(); len(bot) != 1 || !strings.Contains(bot[0], "tick **Ready**") || len(kinds()) != 0 ||
		!slices.Equal(lab.labels, []string{"Schedule"}) {
		t.Fatalf("before Ready: notes %q, labels %q", bot, lab.labels)
	}

	// Carol ticks the box: sealed, with everyone named and only Carol mentioned.
	lab.edit("bob", schedule+"\nCould we start earlier?\n\n- [ ] Ready\n", "changed the description")
	lab.edit("carol", schedule+"\nCould we start earlier?\n\n- [x] Ready\n",
		"marked the checklist item **Ready** as completed")

	if o := check(exitOK); !strings.Contains(o, "sealed sha256:") {
		t.Errorf("tick: %s", o)
	}

	bot := lab.bot()
	sealNote := bot[len(bot)-1]

	for _, want := range []string{
		"@carol ticked Ready", "Opened by `alice`", "Edited by `bob`, `carol`",
		"Checked with canned-schedules-companion ",
	} {
		if !strings.Contains(sealNote, want) {
			t.Errorf("seal lacks %q:\n%s", want, sealNote)
		}
	}

	if !slices.Contains(lab.labels, "Schedule ready") || strings.Contains(bot[0], "tick **Ready**") {
		t.Errorf("after the tick: labels %q, preview %s", lab.labels, bot[0])
	}

	// The same text again: nothing new.
	check(exitOK)

	if !slices.Equal(kinds(), []string{seal.KindSeal}) {
		t.Errorf("a second run sealed again: %q", kinds())
	}

	// Prose changes after the seal are fine; a schedule change is flagged once, mentioning its editor.
	lab.edit("dave", schedule+"\nThanks!\n\n- [x] Ready\n", "changed the description")
	check(exitOK)

	changed := strings.Replace(schedule, "22:00", "21:00", 1) + "\n- [x] Ready\n"
	lab.edit("erin", changed, "changed the description")
	check(exitOK)
	check(exitOK)

	if k := kinds(); !slices.Equal(k, []string{seal.KindSeal, seal.KindAfterSeal}) {
		t.Fatalf("after the change: %q", k)
	}

	if bot := lab.bot(); !strings.Contains(bot[len(bot)-1], "@erin edited the issue after Ready was ticked") ||
		!slices.Contains(lab.labels, "Schedule ready") {
		t.Errorf("flag: %s, labels %q", bot[len(bot)-1], lab.labels)
	}

	// Frank unticks: the seal ends and the label goes.
	lab.edit("frank", strings.Replace(changed, "[x]", "[ ]", 1), "marked the checklist item **Ready** as incomplete")
	check(exitOK)

	if k := kinds(); !slices.Equal(k, []string{seal.KindSeal, seal.KindAfterSeal, seal.KindUnseal}) ||
		slices.Contains(lab.labels, "Schedule ready") {
		t.Errorf("untick: %q, labels %q", k, lab.labels)
	}

	if bot := lab.bot(); !strings.Contains(bot[len(bot)-1], "@frank unticked Ready") {
		t.Errorf("unseal: %s", bot[len(bot)-1])
	}
}

// sealCheck renders the issue's text as it stands and posts with the seal on, as the wrappers run both.
func sealCheck(t *testing.T, lab *sealLab, url string) string {
	t.Helper()

	dir := t.TempDir()
	in, out := filepath.Join(dir, "issue.md"), filepath.Join(dir, "out")

	lab.mu.Lock()
	body := lab.body
	lab.mu.Unlock()

	if err := os.WriteFile(in, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	if code := run(
		[]string{"preview", "render", "--ready", "--out-dir", out, in},
		&stdout,
		&stderr,
	); code > exitInvalid {
		t.Fatalf("render: exit %d: %s", code, stderr.String())
	}

	stdout.Reset()

	if code := run([]string{
		"preview", "post", "--forge", "gitlab", "--repo", "group/catalog", "--issue", "7", "--api-url", url,
		"--label", "Schedule", "--sealed-label", "Schedule ready", out,
	}, &stdout, &stderr); code != exitOK {
		t.Fatalf("post: exit %d: %s", code, stderr.String())
	}

	return stdout.String()
}

// botNote adds a note as the bot, as an earlier release would have written it.
func (s *sealLab) botNote(body string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	s.notes = append(s.notes, map[string]any{
		"id": len(s.notes) + 1, "body": body, "author": map[string]string{"username": "project_1_bot"},
	})
}

// TestSealCarryOver: a seal checked under other rules is carried over while the issue holds the same schedule, and
// lapses otherwise until Ready is unticked and ticked again.
func TestSealCarryOver(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "secret")

	const schedule = "# Night Shift\n\n> [!SCHEDULE-STATE] Medium\n> - `22:00` to `06:00` MON-FRI\n"

	r, err := cs.Evaluate([]byte(schedule), nil)
	if err != nil {
		t.Fatal(err)
	}

	canonical, err := r.Canonical()
	if err != nil {
		t.Fatal(err)
	}

	digest := preview.CanonicalDigest(canonical)

	lab := &sealLab{body: schedule + "\n- [x] Ready\n"}
	srv := httptest.NewServer(lab)

	defer srv.Close()

	// Sealed by v0.5.x, which recorded no rules: the same schedule now, so the seal is carried over, once.
	lab.botNote(seal.Comment(digest, "", seal.NewPeople("alice", nil), seal.Version{Tool: "old"}, "merge request"))

	if o := sealCheck(t, lab, srv.URL); !strings.Contains(o, "carried the seal of "+digest) {
		t.Fatalf("old seal: %s", o)
	}

	bot := lab.bot()
	if c := bot[len(bot)-1]; !strings.Contains(c, "**Seal carried over:**") || strings.Contains(c, "@") ||
		!strings.Contains(c, "rules=sha256:") {
		t.Errorf("carry-over note: %s", c)
	}

	if o := sealCheck(
		t,
		lab,
		srv.URL,
	); strings.Contains(o, "carried") ||
		!slices.Contains(lab.labels, "Schedule ready") {
		t.Errorf("carried over again: %s, labels %q", o, lab.labels)
	}

	// Sealed under other rules, and the schedule changed since: the seal lapses and the label goes.
	other := "sha256:" + strings.Repeat("1", 64)
	lab.botNote(seal.Comment(digest, other, seal.NewPeople("alice", nil), seal.Version{Tool: "old"}, "merge request"))
	lab.edit("bob", strings.Replace(schedule, "22:00", "21:00", 1)+"\n- [x] Ready\n", "changed the description")

	if o := sealCheck(t, lab, srv.URL); !strings.Contains(o, "let the seal of "+digest+" lapse") {
		t.Fatalf("lapse: %s", o)
	}

	bot = lab.bot()
	if c := bot[len(bot)-1]; !strings.Contains(c, "**Seal lapsed:**") || !strings.Contains(c, "@bob, to seal it") ||
		slices.Contains(lab.labels, "Schedule ready") {
		t.Errorf("lapse note: %s, labels %q", c, lab.labels)
	}

	// Still ticked: nothing happens until the untick.
	if o := sealCheck(t, lab, srv.URL); strings.Contains(o, "sealed") {
		t.Errorf("a lapsed seal must wait for the untick: %s", o)
	}

	lab.edit("carol", strings.Replace(lab.body, "[x]", "[ ]", 1), "marked the checklist item **Ready** as incomplete")

	if o := sealCheck(t, lab, srv.URL); !strings.Contains(o, "acknowledged the untick") {
		t.Fatalf("untick: %s", o)
	}

	lab.edit("carol", strings.Replace(lab.body, "[ ]", "[x]", 1), "marked the checklist item **Ready** as completed")

	if o := sealCheck(t, lab, srv.URL); !strings.Contains(o, "sealed sha256:") ||
		!slices.Contains(lab.labels, "Schedule ready") {
		t.Errorf("tick after the lapse: %s, labels %q", o, lab.labels)
	}
}
