package gitlab

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/iilei/canned-schedules-companion/internal/forge"
)

// The system notes GitLab writes when someone changes an issue's description: an edit, or a click on a task list
// item's box (GitLab 19: "marked the checklist item **Ready** as completed"; older releases said "task").
var descriptionNotes = []string{"changed the description", "marked the checklist item ", "marked the task "}

// Comments lists the issue's notes by author that start with marker, oldest first.
func (c *Client) Comments(ctx context.Context, repo string, issue int, author, marker string) ([]forge.Comment, error) {
	path, webURL, err := c.issuePath(ctx, repo, issue)
	if err != nil {
		return nil, err
	}

	marked, err := c.marked(ctx, path, &forge.Upsert{Author: author, Marker: marker})
	if err != nil {
		return nil, err
	}

	out := make([]forge.Comment, 0, len(marked))
	for _, n := range marked {
		out = append(out, forge.Comment{Body: n.Body, URL: noteURL(webURL, n.ID)})
	}

	return out, nil
}

// Comment adds a new note to the issue and returns its page. Notes written this way are never edited: they record.
func (c *Client) Comment(ctx context.Context, repo string, issue int, body string) (string, error) {
	path, webURL, err := c.issuePath(ctx, repo, issue)
	if err != nil {
		return "", err
	}

	var got note
	if err := c.do(ctx, http.MethodPost, path+"/notes", map[string]string{"body": body}, &got); err != nil {
		return "", err
	}

	return noteURL(webURL, got.ID), nil
}

// DescriptionEdits lists who changed the issue's description, oldest first, from GitLab's system notes: its own
// record, written by GitLab, not by a job.
func (c *Client) DescriptionEdits(ctx context.Context, repo string, issue int) ([]string, error) {
	project, err := projectPath(repo)
	if err != nil {
		return nil, err
	}

	var who []string

	for page := 1; ; page++ {
		var notes []note

		path := fmt.Sprintf("%s/issues/%d/notes?sort=asc&order_by=created_at&per_page=%d&page=%d", project, issue,
			perPage, page)
		if err := c.do(ctx, http.MethodGet, path, nil, &notes); err != nil {
			return nil, err
		}

		for _, n := range notes {
			if n.System && isDescriptionNote(n.Body) {
				who = append(who, n.Author.Username)
			}
		}

		if len(notes) < perPage {
			return who, nil
		}
	}
}

func isDescriptionNote(body string) bool {
	for _, p := range descriptionNotes {
		if strings.HasPrefix(body, p) {
			return true
		}
	}

	return false
}

// issuePath is the issue's API path and its web page.
//
//nolint:nonamedreturns // Two strings of the same type, named for the reader.
func (c *Client) issuePath(ctx context.Context, repo string, issue int) (path, webURL string, err error) {
	project, err := projectPath(repo)
	if err != nil {
		return "", "", err
	}

	path = project + "/issues/" + strconv.Itoa(issue)

	var info struct {
		WebURL string `json:"web_url"`
	}

	if err := c.do(ctx, http.MethodGet, path, nil, &info); err != nil {
		return "", "", err
	}

	return path, info.WebURL, nil
}
