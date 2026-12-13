package github_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/iilei/canned-schedules-companion/internal/forge/github"
)

// TestDescriptionEdits: the editors come from GraphQL, oldest first whatever order GitHub sends, and an editor GitHub
// doesn't name (a deleted account) is "".
func TestDescriptionEdits(t *testing.T) {
	t.Parallel()

	var vars map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/graphql" || r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer secret" {
			http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, http.StatusNotFound)

			return
		}

		var in struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}

		_ = json.NewDecoder(r.Body).Decode(&in)
		vars = in.Variables

		_, _ = w.Write([]byte(`{"data": {"repository": {"issue": {"userContentEdits": {"nodes": [
			{"editedAt": "2026-12-13T10:05:00Z", "editor": {"login": "carol"}},
			{"editedAt": "2026-12-13T10:01:00Z", "editor": {"login": "bob"}},
			{"editedAt": "2026-12-13T10:03:00Z", "editor": null}
		]}}}}}`))
	}))
	defer srv.Close()

	c := &github.Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "secret", UserAgent: "test"}

	got, err := c.DescriptionEdits(context.Background(), "o/r", 7)
	if err != nil {
		t.Fatal(err)
	}

	if !slices.Equal(got, []string{"bob", "", "carol"}) {
		t.Errorf("editors %q", got)
	}

	if vars["owner"] != "o" || vars["name"] != "r" || vars["number"] != float64(7) {
		t.Errorf("variables %v", vars)
	}
}

func TestDescriptionEditsErrors(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data": null, "errors": [{"message": "Resource not accessible by integration"}]}`))
	}))
	defer srv.Close()

	c := &github.Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "secret", UserAgent: "test"}

	if _, err := c.DescriptionEdits(context.Background(), "o/r", 7); err == nil ||
		!strings.Contains(err.Error(), "Resource not accessible") {
		t.Errorf("want GraphQL's message, got %v", err)
	}

	if _, err := c.DescriptionEdits(context.Background(), "o/r/x", 7); err == nil {
		t.Error("want OWNER/REPO")
	}
}

// TestGraphQLOnEnterpriseServer: next to <host>/api/v3 the endpoint is <host>/api/graphql.
func TestGraphQLOnEnterpriseServer(t *testing.T) {
	t.Parallel()

	var path string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		_, _ = w.Write([]byte(`{"data": {"repository": {"issue": {"userContentEdits": {"nodes": []}}}}}`))
	}))
	defer srv.Close()

	c := &github.Client{HTTP: srv.Client(), BaseURL: srv.URL + "/api/v3/", Token: "secret", UserAgent: "test"}
	if _, err := c.DescriptionEdits(context.Background(), "o/r", 7); err != nil || path != "/api/graphql" {
		t.Errorf("path %q, %v", path, err)
	}
}

// TestCommentsAndComment: Comments lists the author's marked comments; Comment always adds a new one.
func TestCommentsAndComment(t *testing.T) {
	t.Parallel()

	f := &fake{}
	f.add(bot, marker+"\nfirst")
	f.add("mallory", marker+"\nnot ours")
	f.add(bot, "plain")

	srv := httptest.NewServer(f)
	defer srv.Close()

	c := &github.Client{HTTP: srv.Client(), BaseURL: srv.URL, Token: "secret", UserAgent: "test"}

	got, err := c.Comments(context.Background(), "o/r", 7, bot, marker)
	if err != nil || len(got) != 1 || got[0].Body != marker+"\nfirst" || got[0].URL == "" {
		t.Fatalf("comments %+v, %v", got, err)
	}

	link, err := c.Comment(context.Background(), "o/r", 7, marker+"\nsecond")
	if err != nil || link == "" || len(f.comments) != 4 {
		t.Fatalf("comment %q, %v, %d comments", link, err, len(f.comments))
	}

	if got, _ := c.Comments(context.Background(), "o/r", 7, bot, marker); len(got) != 2 {
		t.Errorf("the new comment is listed after the first: %+v", got)
	}
}
