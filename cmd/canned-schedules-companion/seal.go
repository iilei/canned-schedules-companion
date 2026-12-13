package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/iilei/canned-schedules-companion/internal/forge"
	"github.com/iilei/canned-schedules-companion/internal/preview"
	"github.com/iilei/canned-schedules-companion/internal/seal"
)

// sealClient is what the Ready seal needs from a forge besides the issue and its labels.
type sealClient interface {
	Comments(ctx context.Context, repo string, issue int, author, marker string) ([]forge.Comment, error)
	Comment(ctx context.Context, repo string, issue int, body string) (string, error)
	DescriptionEdits(ctx context.Context, repo string, issue int) ([]string, error)
}

// sealRun is one run's view of the seal: the issue as read, the comment preview render wrote, and who posts.
type sealRun struct {
	issue  *forge.Issue
	stamp  preview.Stamp
	author string
	dir    string
	raw    []byte
	valid  bool
}

// syncSeal seals, unseals or flags the issue's schedule as its Ready box and the bot's earlier seal comments say,
// and keeps --sealed-label in step. Every seal comment is new and never edited, so the issue keeps the record.
func syncSeal(ctx context.Context, f *postFlags, c client, s *sealRun, stdout io.Writer) error {
	if f.sealedLabel == "" {
		return nil
	}

	sc, ok := c.(sealClient)
	if !ok {
		return errors.New("this forge client can't seal")
	}

	digest := ""
	if s.valid {
		digest, _ = preview.ParseCanonical(string(s.raw))
	}

	_, ticked := seal.Ready(s.issue.Body)

	comments, err := sc.Comments(ctx, f.repo, f.issue, s.author, seal.Prefix)
	if err != nil {
		return err
	}

	var records []seal.Record

	for _, cm := range comments {
		if r, ok := seal.Parse(cm.Body); ok {
			records = append(records, r)
		}
	}

	state := seal.Current(records)
	action := seal.Decide(state, ticked, digest)

	if action != seal.None {
		if state, err = postSeal(ctx, f, sc, s, state, action, digest, stdout); err != nil {
			return err
		}
	}

	return syncSealedLabel(ctx, f, c, s.issue, state.Sealed != "", stdout)
}

// postSeal writes the comment action calls for and returns the state after it.
func postSeal(ctx context.Context, f *postFlags, sc sealClient, s *sealRun, state seal.State, action seal.Action,
	digest string, stdout io.Writer,
) (seal.State, error) {
	edits, err := sc.DescriptionEdits(ctx, f.repo, f.issue)
	if err != nil {
		return state, err
	}

	people := seal.NewPeople(s.issue.Author, edits)

	var body, what string

	switch action {
	case seal.Seal:
		v := seal.Version{Tool: s.stamp.Tool, Core: coreVersion(), Schema: schemaVersion(s.dir), Options: s.stamp.Args}
		body, what = seal.Comment(digest, people, v, mergeRequestWord(f.forge)), "sealed "+digest
		state = seal.State{Sealed: digest}
	case seal.Unseal:
		body, what = seal.UnsealComment(state.Sealed, people), "unsealed "+state.Sealed
		state = seal.State{}
	default:
		body, what = seal.AfterSealComment(
			state.Sealed,
			digest,
			people,
			mergeRequestWord(f.forge),
		), "flagged an edit after the seal"
		state.Flagged = digest
	}

	where := fmt.Sprintf("%s#%d", f.repo, f.issue)
	if f.dryRun {
		fmt.Fprintf(stdout, "would have %s on %s (@%s)\n", what, where, people.Actor)

		return state, nil
	}

	link, err := sc.Comment(ctx, f.repo, f.issue, body)
	if err != nil {
		return state, err
	}

	fmt.Fprintf(stdout, "%s on %s (@%s): %s\n", what, where, people.Actor, link)

	return state, nil
}

// syncSealedLabel makes --sealed-label say whether the issue is sealed; the review searches it.
func syncSealedLabel(ctx context.Context, f *postFlags, c client, issue *forge.Issue, sealed bool,
	stdout io.Writer,
) error {
	g := *f
	g.label = f.sealedLabel

	return syncLabel(ctx, &g, c, issue, sealed, stdout)
}

// schemaVersion reads the schema-version from the schedule.json preview render wrote ("" without one).
func schemaVersion(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, preview.ScheduleJSON)) //nolint:gosec // The directory is the caller's.
	if err != nil {
		return ""
	}

	var out struct {
		SchemaVersion string `json:"schema-version"`
	}

	if json.Unmarshal(raw, &out) != nil {
		return ""
	}

	return out.SchemaVersion
}

// mergeRequestWord is what the forge calls a merge request.
func mergeRequestWord(name string) string {
	if strings.EqualFold(name, forgeGitHub) {
		return "pull request"
	}

	return "merge request"
}
