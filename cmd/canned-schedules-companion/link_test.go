package main

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	cs "github.com/iilei/canned-schedules"

	"github.com/iilei/canned-schedules-companion/internal/preview"
	"github.com/iilei/canned-schedules-companion/internal/seal"
)

// linkNote is a note in fakeLinkLab.
type linkNote struct {
	Author string `json:"-"`
	Body   string `json:"body"`
	ID     int64  `json:"id"`
}

// fakeLinkLab is a GitLab project group/catalog with merge request !2 by bob and open issues with the Schedule label:
// enough for review post to link issues. Notes are kept per issue ("issues/12") and for the request
// ("merge_requests/2").
type fakeLinkLab struct {
	notes       map[string][]linkNote
	issues      map[int]string // number → author
	description string
	writes      []string
	mu          sync.Mutex
	nextID      int64
}

func (f *fakeLinkLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()

	const project = "/projects/group%2Fcatalog/"

	path := r.URL.EscapedPath()
	rest, ok := strings.CutPrefix(path, project)

	switch {
	case r.Header.Get("PRIVATE-TOKEN") != "secret":
		w.WriteHeader(http.StatusUnauthorized)
	case path == "/user":
		_, _ = w.Write([]byte(`{"username": "review_bot"}`))
	case !ok:
		http.Error(w, "unexpected "+path, http.StatusNotFound)
	case rest == "merge_requests/2" && r.Method == http.MethodGet:
		_ = json.NewEncoder(w).Encode(map[string]any{
			"title": "Schedule: Night Shift", "sha": "abc", "labels": []string{}, "description": f.description,
			"author": map[string]string{"username": "bob"}, "web_url": "https://gitlab.example/mr/2",
		})
	case rest == "merge_requests/2" && r.Method == http.MethodPut:
		var in map[string]string

		_ = json.NewDecoder(r.Body).Decode(&in)
		f.description = in["description"]
		f.writes = append(f.writes, "description")
		_, _ = w.Write([]byte("{}"))
	case rest == "issues" && r.Method == http.MethodGet:
		if r.URL.Query().Get("labels") != "Schedule" || r.URL.Query().Get("state") != "opened" {
			http.Error(w, "unexpected query "+r.URL.RawQuery, http.StatusBadRequest)

			return
		}

		list := []map[string]any{}
		for _, n := range slices.Sorted(maps.Keys(f.issues)) {
			list = append(list, map[string]any{"iid": n, "author": map[string]string{"username": f.issues[n]}})
		}

		_ = json.NewEncoder(w).Encode(list)
	case rest == "uploads" && r.Method == http.MethodPost:
		_, _ = w.Write([]byte(`{"url": "/uploads/0123/week.svg"}`))
	case strings.HasSuffix(rest, "/notes") && r.Method == http.MethodGet:
		list := []map[string]any{}
		for _, n := range f.notes[strings.TrimSuffix(rest, "/notes")] {
			list = append(list, map[string]any{
				"id": n.ID, "body": n.Body, "author": map[string]string{"username": n.Author},
			})
		}

		_ = json.NewEncoder(w).Encode(list)
	case strings.Contains(rest, "/notes"):
		f.writeNote(w, r, rest)
	case r.Method == http.MethodGet: // the issue or request itself, for its web address
		_, _ = w.Write([]byte(`{"web_url": "https://gitlab.example/` + rest + `"}`))
	default:
		http.Error(w, "unexpected "+r.Method+" "+path, http.StatusNotFound)
	}
}

// writeNote creates or updates a note by review_bot.
func (f *fakeLinkLab) writeNote(w http.ResponseWriter, r *http.Request, rest string) {
	var in struct {
		Body string `json:"body"`
	}

	_ = json.NewDecoder(r.Body).Decode(&in)

	thing, id, _ := strings.Cut(rest, "/notes")
	id = strings.TrimPrefix(id, "/")

	if r.Method == http.MethodPost {
		f.nextID++
		f.notes[thing] = append(f.notes[thing], linkNote{ID: f.nextID, Author: "review_bot", Body: in.Body})
		f.writes = append(f.writes, "create "+thing)
		_, _ = w.Write([]byte(`{"id": ` + strconv.FormatInt(f.nextID, 10) + `}`))

		return
	}

	for i, n := range f.notes[thing] {
		if strconv.FormatInt(n.ID, 10) == id {
			f.notes[thing][i].Body = in.Body
		}
	}

	f.writes = append(f.writes, "update "+thing)
	_, _ = w.Write([]byte(`{"id": ` + id + `}`))
}

// sealOf is the seal comment the issue preview leaves when Ready is ticked on an issue holding src.
func sealOf(t *testing.T, src string) string {
	t.Helper()

	r, err := cs.Evaluate([]byte(src), nil)
	if err != nil || !r.Valid() {
		t.Fatalf("evaluate: %v", err)
	}

	canonical, err := r.Canonical()
	if err != nil {
		t.Fatal(err)
	}

	return seal.Comment(preview.CanonicalDigest(canonical), "", seal.NewPeople("alice", nil), seal.Version{
		Tool: "test",
	}, "merge request")
}

func TestReviewLinksIssues(t *testing.T) {
	t.Setenv("GITLAB_TOKEN", "secret")

	// The issue as Alice wrote it, with prose; the merge request's file is its canonical form, as the playground
	// and the direct links carry it.
	issue := "# Night Shift\n\nWe need cover overnight.\n\n> [!SCHEDULE-STATE] Medium\n> - `22:00` to `06:00` MON-FRI\n"

	r, err := cs.Evaluate([]byte(issue), nil)
	if err != nil {
		t.Fatal(err)
	}

	canonical, err := r.Canonical()
	if err != nil {
		t.Fatal(err)
	}

	other := "# Day Shift\n\n> [!SCHEDULE-STATE] Medium\n> - `06:00` to `14:00` MON-FRI\n"

	f := &fakeLinkLab{
		description: "Covers the night.",
		issues:      map[int]string{12: "alice", 13: "carol", 14: "dave", 15: "erin"},
		notes: map[string][]linkNote{
			"issues/12": {{ID: 1, Author: "preview_bot", Body: sealOf(t, issue)}},
			"issues/13": {{ID: 2, Author: "preview_bot", Body: sealOf(t, other)}},
			// The same digest, but not from the preview's account: it vouches for nothing.
			"issues/14": {{ID: 3, Author: "dave", Body: sealOf(t, issue)}},
			// Sealed, then Ready was unticked: no longer final.
			"issues/15": {
				{ID: 4, Author: "preview_bot", Body: sealOf(t, issue)},
				{ID: 5, Author: "preview_bot", Body: seal.UnsealComment(preview.CanonicalDigest(canonical),
					seal.NewPeople("erin", nil))},
			},
		},
		nextID: 10,
	}
	srv := httptest.NewServer(f)

	defer srv.Close()

	dir := t.TempDir()
	t.Chdir(dir)
	writeSchedule(t, dir, "night-shift.canned-schedule.md", string(canonical))

	file := "schedules/night-shift.canned-schedule.md"

	var stdout, stderr bytes.Buffer
	if code := run([]string{"review", "render", "--out-dir", "out", file}, &stdout, &stderr); code != exitOK {
		t.Fatalf("render: exit %d: %s", code, stderr.String())
	}

	post := []string{
		"review", "post", "--forge", "gitlab", "--repo", "group/catalog", "--merge-request", "2", "--api-url",
		srv.URL, "--issue-label", "Schedule", "--preview-author", "preview_bot", "out",
	}

	postReviewTo(t, post...)

	link := f.notes["merge_requests/2"]
	if len(link) != 2 || !strings.Contains(link[1].Body, "is the schedule of #12, opened by @alice") ||
		strings.Contains(link[1].Body, "#13") || strings.Contains(link[1].Body, "#14") ||
		strings.Contains(link[1].Body, "#15") {
		t.Fatalf("notes on the request: %+v", link)
	}

	if n := f.notes["issues/12"]; len(n) != 2 || !strings.Contains(n[1].Body, "Proposed in !2 by @bob") {
		t.Errorf("notes on #12: %+v", n)
	}

	if want := "Covers the night.\n\n<!-- canned-schedules:closes -->\nCloses #12"; f.description != want {
		t.Errorf("description %q", f.description)
	}

	// Again: nothing changed, nothing written.
	before := len(f.writes)

	postReviewTo(t, post...)

	if len(f.writes) != before {
		t.Errorf("a second run wrote %q", f.writes[before:])
	}

	// The schedule changes in the request: no issue holds it now, the note says so and the merge closes nothing.
	writeSchedule(t, dir, "night-shift.canned-schedule.md", strings.Replace(string(canonical), "22:00", "21:00", 1))

	if code := run([]string{"review", "render", "--out-dir", "out", file}, &stdout, &stderr); code != exitOK {
		t.Fatalf("render changed: exit %d: %s", code, stderr.String())
	}

	postReviewTo(t, post...)

	if link = f.notes["merge_requests/2"]; !strings.Contains(link[1].Body, "No open issue has sealed") {
		t.Errorf("note after the change: %q", link[1].Body)
	}

	if f.description != "Covers the night." {
		t.Errorf("description after the change %q", f.description)
	}
}
