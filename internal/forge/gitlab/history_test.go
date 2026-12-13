package gitlab_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// historyLab is issue 3 of group/catalog with user and system notes over two pages.
type historyLab struct {
	notes   []map[string]any
	created []string
}

func (h *historyLab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	const issue = "/api/v4/projects/group%2Fcatalog/issues/3"

	switch path := r.URL.EscapedPath(); {
	case r.Header.Get("PRIVATE-TOKEN") != "secret":
		w.WriteHeader(http.StatusUnauthorized)
	case path == issue:
		_, _ = w.Write([]byte(`{"web_url": "https://gitlab.example/group/catalog/-/issues/3"}`))
	case path == issue+"/notes" && r.Method == http.MethodGet:
		page := r.URL.Query().Get("page")
		if r.URL.Query().Get("sort") != "asc" {
			http.Error(w, "want oldest first", http.StatusBadRequest)

			return
		}

		// Page 1 is full (per_page 100), so the client reads page 2.
		var list []map[string]any
		if page == "1" {
			for range 100 {
				list = append(list, map[string]any{"id": 1, "body": "+1", "author": map[string]string{"username": "x"}})
			}
		} else {
			list = h.notes
		}

		_ = json.NewEncoder(w).Encode(list)
	case path == issue+"/notes" && r.Method == http.MethodPost:
		var in map[string]string

		_ = json.NewDecoder(r.Body).Decode(&in)
		h.created = append(h.created, in["body"])
		_, _ = fmt.Fprintf(w, `{"id": %d}`, 40+len(h.created))
	default:
		http.Error(w, "unexpected "+r.Method+" "+path, http.StatusNotFound)
	}
}

func sysNote(user, body string) map[string]any {
	return map[string]any{"id": 2, "body": body, "system": true, "author": map[string]string{"username": user}}
}

func TestDescriptionEditsFromSystemNotes(t *testing.T) {
	t.Parallel()

	h := &historyLab{notes: []map[string]any{
		sysNote("bob", "changed the description"),
		sysNote("bob", "added ~123 label"),
		sysNote("carol", "marked the checklist item **Ready** as completed"),
		sysNote("dave", "marked the task **Ready** as incomplete"),
		{"id": 3, "body": "changed the description", "author": map[string]string{"username": "mallory"}},
	}}

	got, err := client(t, h).DescriptionEdits(context.Background(), "group/catalog", 3)
	if err != nil {
		t.Fatal(err)
	}

	// Only GitLab's own notes count: a user's note that reads like one is a comment.
	if !slices.Equal(got, []string{"bob", "carol", "dave"}) {
		t.Errorf("editors %q", got)
	}
}

func TestCommentsAndComment(t *testing.T) {
	t.Parallel()

	const m = "<!-- canned-schedules:"

	h := &historyLab{notes: []map[string]any{
		{"id": 7, "body": m + "seal x -->", "author": map[string]string{"username": "bot"}},
		{"id": 8, "body": m + "seal y -->", "author": map[string]string{"username": "mallory"}},
	}}
	c := client(t, h)

	got, err := c.Comments(context.Background(), "group/catalog", 3, "bot", m)
	if err != nil || len(got) != 1 || !strings.HasSuffix(got[0].URL, "/issues/3#note_7") {
		t.Fatalf("comments %+v, %v", got, err)
	}

	link, err := c.Comment(context.Background(), "group/catalog", 3, "sealed")
	if err != nil || !strings.HasSuffix(link, "#note_41") || !slices.Equal(h.created, []string{"sealed"}) {
		t.Errorf("comment %q, %v, created %q", link, err, h.created)
	}
}
