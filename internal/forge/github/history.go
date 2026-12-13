package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/iilei/canned-schedules-companion/internal/forge"
)

const editsQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    issue(number: $number) {
      userContentEdits(last: 100) { nodes { editedAt editor { login } } }
    }
  }
}`

var errGraphQL = errors.New("GraphQL")

// edit is one of userContentEdits' nodes.
type edit struct {
	EditedAt time.Time `json:"editedAt"`
	Editor   *struct {
		Login string `json:"login"`
	} `json:"editor"`
}

// Comments lists the issue's comments by author that start with marker, oldest first.
func (c *Client) Comments(ctx context.Context, repo string, issue int, author, marker string) ([]forge.Comment, error) {
	base, err := repoPath(repo)
	if err != nil {
		return nil, err
	}

	marked, err := c.marked(ctx, base, &Upsert{Issue: issue, Author: author, Marker: marker})
	if err != nil {
		return nil, err
	}

	out := make([]forge.Comment, 0, len(marked))
	for _, m := range marked {
		out = append(out, forge.Comment{Body: m.Body, URL: m.HTMLURL})
	}

	return out, nil
}

// Comment adds a new comment to the issue and returns its page. Comments written this way are never edited: they
// record.
func (c *Client) Comment(ctx context.Context, repo string, issue int, body string) (string, error) {
	base, err := repoPath(repo)
	if err != nil {
		return "", err
	}

	var got comment

	path := fmt.Sprintf("%s/issues/%d/comments", base, issue)
	if err := c.do(ctx, http.MethodPost, path, map[string]string{fieldBody: body}, &got); err != nil {
		return "", err
	}

	return got.HTMLURL, nil
}

// DescriptionEdits lists who edited the issue's description, oldest first, from GitHub's own record of the edits
// (GraphQL userContentEdits; the REST API has none). An editor GitHub doesn't name (a deleted account) is "". Only
// the newest 100 edits are read (one page).
func (c *Client) DescriptionEdits(ctx context.Context, repo string, issue int) ([]string, error) {
	owner, name, ok := strings.Cut(repo, "/")
	if !ok || owner == "" || name == "" || strings.Contains(name, "/") {
		return nil, fmt.Errorf("%q: %w", repo, errRepo)
	}

	var got struct {
		Data struct {
			Repository *struct {
				Issue *struct {
					UserContentEdits struct {
						Nodes []edit `json:"nodes"`
					} `json:"userContentEdits"`
				} `json:"issue"`
			} `json:"repository"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}

	payload := map[string]any{
		"query":     editsQuery,
		"variables": map[string]any{"owner": owner, "name": name, "number": issue},
	}

	if err := c.doURL(ctx, http.MethodPost, graphQLURL(c.BaseURL), payload, &got); err != nil {
		return nil, err
	}

	if len(got.Errors) > 0 {
		return nil, fmt.Errorf("%w: %s", errGraphQL, got.Errors[0].Message)
	}

	if got.Data.Repository == nil || got.Data.Repository.Issue == nil {
		return nil, fmt.Errorf("%w: %s#%d not found", errGraphQL, repo, issue)
	}

	nodes := got.Data.Repository.Issue.UserContentEdits.Nodes
	slices.SortStableFunc(nodes, func(a, b edit) int { return a.EditedAt.Compare(b.EditedAt) })

	who := make([]string, 0, len(nodes))

	for _, n := range nodes {
		login := ""
		if n.Editor != nil {
			login = n.Editor.Login
		}

		who = append(who, login)
	}

	return who, nil
}

// graphQLURL is the GraphQL endpoint next to a REST base: api.github.com/graphql, or on GitHub Enterprise Server
// <host>/api/graphql next to <host>/api/v3.
func graphQLURL(rest string) string {
	rest = strings.TrimRight(rest, "/")
	if base, ok := strings.CutSuffix(rest, "/api/v3"); ok {
		return base + "/api/graphql"
	}

	return rest + "/graphql"
}
