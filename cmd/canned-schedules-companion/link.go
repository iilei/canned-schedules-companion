package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/iilei/canned-schedules-companion/internal/forge"
	"github.com/iilei/canned-schedules-companion/internal/review"
	"github.com/iilei/canned-schedules-companion/internal/seal"
)

// maxCandidates caps how many labelled issues the review reads when it links issues: two requests each.
const maxCandidates = 200

// linkIssues ties a merge request to the issues its schedules come from: the open issues with --issue-label (the
// sealed label) whose seal (by --preview-author) is the same canonical form. It keeps a note on the request naming
// them, a note on each issue the request answers alone, and the "Closes #N" block at the end of the request's
// description, so the forge closes those issues on merge. Nothing is written when nothing changed.
func linkIssues(ctx context.Context, c reviewForge, f *reviewFlags, mr *forge.MergeRequest, proposed []review.Proposed,
	stdout io.Writer,
) error {
	if f.issueLabel == "" {
		return nil
	}

	candidates, err := candidateIssues(ctx, c, f, proposed)
	if err != nil {
		return err
	}

	ms := review.Matches(proposed, candidates)

	if err := upsertLinkNote(ctx, c, f, ms, stdout); err != nil {
		return err
	}

	closing := review.Closing(ms)

	for _, n := range closing {
		body := review.ProposedNote(f.forge, f.mergeRequest, mr.Author)
		if err := upsertIfChanged(ctx, c, f, n, false, review.ProposedMarker(f.forge, f.mergeRequest), body,
			fmt.Sprintf("%s#%d", f.repo, n), stdout); err != nil {
			return err
		}
	}

	current := strings.TrimRight(strings.ReplaceAll(mr.Description, "\r\n", "\n"), "\n")
	if want := review.SetCloses(mr.Description, closing); want != current {
		fmt.Fprintf(stdout, "%s%s the closing references in the description of %s: %v\n", would(f.dryRun),
			pastOr(f.dryRun, "set", "set"), f.where(), closing)

		if !f.dryRun {
			return c.SetMergeRequestDescription(ctx, f.repo, f.mergeRequest, want)
		}
	}

	return nil
}

// candidateIssues reads the sealed digest of each labelled open issue from the issue preview's seal comments: only
// a schedule someone marked Ready counts, as it was then, whatever the issue says now. Without a proposed file there
// is nothing to look for, so no issue is read.
func candidateIssues(ctx context.Context, c reviewForge, f *reviewFlags, proposed []review.Proposed,
) ([]review.Candidate, error) {
	if len(proposed) == 0 {
		return nil, nil
	}

	refs, err := c.IssuesWithLabel(ctx, f.repo, f.issueLabel, maxCandidates)
	if err != nil {
		return nil, err
	}

	author := f.previewAuthor
	if author == "" {
		author = f.author
	}

	out := make([]review.Candidate, 0, len(refs))

	for _, ref := range refs {
		comments, err := c.Comments(ctx, f.repo, ref.Number, author, seal.Prefix)
		if err != nil {
			return nil, err
		}

		var records []seal.Record

		for _, cm := range comments {
			if r, ok := seal.Parse(cm.Body); ok {
				records = append(records, r)
			}
		}

		if digest := seal.Current(records).Sealed; digest != "" {
			out = append(out, review.Candidate{Issue: ref.Number, Author: ref.Author, Canonical: digest})
		}
	}

	return out, nil
}

// upsertLinkNote keeps the request's note on its issues: created when an issue matches, updated when the matches
// change, never created only to say that nothing matches.
func upsertLinkNote(ctx context.Context, c reviewForge, f *reviewFlags, ms []review.Match, stdout io.Writer) error {
	plan, err := c.UpsertNote(ctx, &forge.Upsert{
		Repo: f.repo, Issue: f.mergeRequest, MergeRequest: true, Marker: review.LinkMarker, Author: f.author,
		DryRun: true,
	})
	if err != nil {
		return err
	}

	body := review.LinkNote(f.forge, ms, plan.Action == forge.ActionUpdate)
	if body == "" {
		return nil
	}

	return upsertIfChanged(ctx, c, f, f.mergeRequest, true, review.LinkMarker, body, f.where(), stdout)
}

// upsertIfChanged keeps one marked note on an issue or merge request at body, writing only when it differs.
func upsertIfChanged(ctx context.Context, c reviewForge, f *reviewFlags, number int, mergeRequest bool,
	marker, body, where string, stdout io.Writer,
) error {
	u := &forge.Upsert{
		Repo: f.repo, Issue: number, MergeRequest: mergeRequest, Marker: marker, Author: f.author, Body: body,
		DryRun: true,
	}

	plan, err := c.UpsertNote(ctx, u)
	if err != nil {
		return err
	}

	if strings.ReplaceAll(plan.Existing, "\r\n", "\n") == body && len(plan.Delete) == 0 {
		return nil
	}

	if !f.dryRun {
		u.DryRun = false

		if plan, err = c.UpsertNote(ctx, u); err != nil {
			return err
		}
	}

	verb := plan.Action // create or update
	if !f.dryRun {
		verb += "d"
	}

	fmt.Fprintf(stdout, "%s%s the link note on %s %s\n", would(f.dryRun), verb, where, plan.URL)

	return nil
}
