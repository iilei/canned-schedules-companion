# Issue preview

## preview render

```sh
canned-schedules-companion preview render [flags] request.md
```

Checks one proposal, for example an issue body saved to a file, and writes into `--out-dir` (default
`canned-schedule-preview`):

| File            | Content                                                                   |
| --------------- | ------------------------------------------------------------------------- |
| `report.md`     | the error report (GitHub-flavoured Markdown, user text inside fences)     |
| `report.json`   | the same as JSON (canned-schedules' report schema)                        |
| `comment.md`    | the comment to post: a marker line, the report and, if valid, the preview |
| `schedule.json` | the canonical output (valid schedules only)                               |
| `schedule.txt`  | the text form: the canonical schedule with the ASCII week (valid only)    |
| `schedule.svg`  | the SVG week, following the viewer's light or dark theme (valid only)     |

Files of an earlier run in the same directory are removed first, so a schedule that became invalid leaves no stale
preview. The comment starts with `<!-- canned-schedules:issue-preview -->`, by which a forge step finds and updates
its earlier comment. For a valid schedule, its second line holds the digest of the schedule's canonical form,
`<!-- canned-schedules:canonical sha256:… -->`: the review finds the issue a merge request's schedule comes from by
it (see [linking issues](review.md#linking-issues)).

### The next step: a merge request from the author's own account

A valid schedule reaches the catalog only through a merge request its author opens; the companion never writes it.
The comment ends with the way there, in one of two forms.

**With your team's playground (recommended).** Teams that host the canned-schedules playground (built with the
companion's [`playground build`](playground.md), served from Pages or an intranet) pass its address:

```sh
canned-schedules-companion preview render \
  --fiddle-link-base-uri https://schedules.example.com/playground/ request.md
```

A valid schedule's comment then ends with "Next step: open this schedule in the playground and click Propose, from
your own account", a link to that page with the canonical form in the URL fragment (`#doc=`, base64url). The
playground knows whether the file exists, copies the schedule where a forge can't prefill it, and points
non-members to a fork. A schedule with errors gets "Try this schedule in the playground and see its week" with the
text as written, so the playground shows the errors at their lines. Browsers never send the fragment to the server,
so the schedule stays in the reader's browser even on your own host. The base must be `https` without a fragment; a
query is kept (e.g. `?theme=dark`). A link longer than 32 KiB is left out with a notice.

**Without a playground (discouraged).** Direct links to the forge's pages for the catalog's target branch:

```sh
canned-schedules-companion preview render \
  --forge gitlab --server-url https://gitlab.example.com --project group/catalog --branch main \
  --catalog-dir schedules --repo-root path/to/checkout request.md
```

`--repo-root` is a checkout of `--branch`, where `--catalog-dir` shows whether the schedule's file
(`<catalog-dir>/<file name of the H1>`) exists:

- **A new schedule:** "Create a merge request" (a pull request on GitHub), the forge's new-file page prefilled with
  the folder, the file name and the canonical form.
- **A schedule the catalog has:** neither forge prefills an existing file's edit page, so the comment links to it and
  holds the canonical form to copy ("Schedule to copy").
- **Too long for a link** (over 8,000 bytes; GitLab refuses longer addresses): the empty new-file page and the text
  to copy.

`--forge` and `--fiddle-link-base-uri` exclude each other. The public preflight page is no fallback: it has no
`site.json`, so no Propose button, and it runs the newest canned-schedules rather than your catalog's version.

### Waiting for Ready

With `--ready`, a valid schedule's next step waits until the issue's **Ready box** is ticked: a top-level task list
item that reads exactly `- [x] Ready` (outside code). Until then, the comment asks for the tick, or for the line when
the issue has no box. The digest of the canonical form is in the comment either way. `preview post --sealed-label`
does the rest (see [the Ready seal](#the-ready-seal)).

### The playground's flags and lock

The link also carries the run's options, so the playground checks the schedule as the run did:
`?sample-interval=` and `?downsample=` (they replace the base's), and the other flags as `?arg=`, one argument
each (`--require-base`, `--base`, `--error-unless-alert-pattern`, `--set-config-at` / `--set-config-value`). The
page shows them under "Equivalent CLI flags" and the reader can drop them. `?arg=` needs a page built from
canned-schedules after `v0.2.1`; an older page ignores it and checks with its defaults.

The link locks the playground's settings by default (`?lock=1`): the reader edits only the schedule, checked with
the run's flags, which stay visible but can't be changed or dropped. `--fiddle-link-lock=false` leaves them open
(and removes a `lock` the base carries). The lock shows who owns what; it isn't security, since anyone can edit the
address. Pages older than the lock ignore it.

Flags with the canned-schedules CLI's names and meaning: `--sample-interval`, `--require-base true|false`, `--base`,
`--error-unless-alert-pattern`, `--set-config-at` / `--set-config-value` (repeatable pairs) and
`--preview-downsample N`. Without `--sample-interval`, times sit on a 15-minute grid, as in canned-schedules since
`v0.4.0`; `--sample-interval 1` allows any minute.

Exit codes: 0 valid or no schedule at all, 1 the schedule has errors (the files are still written), 2 unusable command
line or input.

## preview post

```sh
canned-schedules-companion preview post --forge github|gitlab --repo OWNER/REPO \
  --issue N [flags] dir
```

Posts `dir/comment.md` (written by `preview render`) to the issue, keeping **one comment per issue**: it lists the
issue's comments, takes those that start with the marker **and** were written by `--author` (default
`github-actions[bot]`, the workflow token's account), updates the oldest and deletes the others; with none, it
creates the comment. A marker someone pasted into their own comment is never touched.

The marker line records what the comment was rendered from: a hash of the proposal, the companion's version and a hash
of the options. When the comment already carries the same, `preview post` leaves it alone (on GitLab it uploads
nothing either), so events that don't change the proposal, such as a new title, cost no writes. Before writing, it
reads the issue again: when the text has changed since `preview render` read it, it writes nothing, and the run for
the newer text posts instead. Comments from earlier releases have no such record and are rendered again once.

With `--label`, the label says whether the schedule is valid: added when it is, removed when it isn't. Only CI should
set it, so it means "holds a valid schedule".

Text without a schedule directive (one only shown in backticks or a code block doesn't count) is not a proposal:
`preview render` exits 0 and writes a short notice as the comment, and `preview post` posts it (without links) only over an earlier
comment, when the schedule was edited away, and removes the label. An issue that never held a schedule gets nothing.

| Flag                  | Meaning                                                                         |
| --------------------- | ------------------------------------------------------------------------------- |
| `--link label=URL`    | a link under the comment, e.g. to an uploaded artifact (repeatable, https only) |
| `--note text`         | text in parentheses after the links                                             |
| `--label name`        | added to the issue when the schedule is valid, removed when it isn't            |
| `--sealed-label name` | the Ready seal: seals on the tick and keeps this label on sealed issues (below) |
| `--author login`      | whose comments count as the step's own (locally: your login)                    |
| `--token-env NAME`    | the variable holding the token (default `GITHUB_TOKEN` or `GITLAB_TOKEN`)       |
| `--api-url URL`       | the REST API, for self-hosted forges (default: github.com's or gitlab.com's)    |
| `--dry-run`           | read the comments and say what would change, but write nothing                  |

A comment longer than GitHub's 65,536 characters becomes a short notice plus the links. The token needs only the
`issues: write` permission (labels included). Locally:

```sh
GITHUB_TOKEN=$(gh auth token) canned-schedules-companion preview post --forge github \
  --repo you/catalog --issue 12 --author you --dry-run canned-schedule-preview
```

### The Ready seal

"Ready" means the authors are done: ticking the box **seals** the schedule. With `--sealed-label` (render with
`--ready`), `preview post` compares the issue's Ready box with its own earlier seal comments and writes a new comment
when something changed. It never edits one, so the issue keeps the record:

- **Ticked while the issue holds a valid schedule:** a seal. It names the digest of the canonical form (prose may
  still change, the schedule may not), who opened the issue, who edited it, who ticked Ready, and what checked it, in
  words: `canned-schedules-companion 0.4.1 (canned-schedules 0.3.10), schema 2026-11-18, options sha256:…`. Only the
  person who ticked is mentioned; the others are named without a notification. The issue gets the sealed label,
  which the [review](review.md#linking-issues) searches.
- **The schedule changes while Ready stays ticked:** a comment that the change comes after the seal and isn't part of
  it, mentioning who made it. The seal still stands, and a merge request has to match it. Once per change; editing
  the schedule back is fine.
- **Unticked:** the seal ends, with a comment mentioning who unticked it, and the label goes. Tick it again to seal
  the schedule as it is then.

The names come from the forge's own history, not from the bot: on GitLab its system notes ("changed the
description", "marked the checklist item **Ready** as completed"), on GitHub the issue's edit history
(`userContentEdits`, read through GraphQL with the same token). So nothing is recorded per event, and a run that
gives way to a newer one loses nothing. The person who ticked is the author of the newest edit.

**A new version or new flags** need no downtime. Each seal records the rules it was checked under: the core's
version, the schema version and the constraints that decide validity (states, sample interval, base rules, alert
pattern; colours and other display settings don't count). The first run under other rules, on the next edit of the
issue, checks the issue again:

- **Still the same schedule, still valid:** a note carries the seal over, without mentioning anyone.
- **A different canonical form** (edited after the seal, or written differently by the new version): the seal
  lapses, with a note mentioning who made the change, and the sealed label goes. Untick Ready, then tick it again to
  seal the schedule under the current rules.
- **No longer valid:** the usual note for a change after the seal; fix the schedule, then untick and tick Ready.

Seals written by v0.5.0 and v0.5.1 have no recorded rules, so they are checked again once, on the next edit.

The wrappers turn the seal on with their `sealed-label` input (default `Schedule ready`); an empty value shows the
next step at once, as before.

### On GitLab

`--forge gitlab` keeps one note per issue the same way, and also uploads the week to the project and shows it inline in
the note. The upload is named `schedule-<issue>-<hash>.svg`, with the first 12 characters of the SVG's SHA-256, so
another job can tell which week a note shows. `--repo` is the project's path (`group/subgroup/project`) or numeric ID. Comments count as the
step's own when the token's user wrote them, unless `--author` says otherwise.

Use a project access token with the `api` scope and the **Planner** role. Guest can write the note but can't set the
label or see confidential issues. With `read_api`, only `--dry-run` works. `CI_JOB_TOKEN` can neither write notes nor upload
files. Every changed note uploads the week again, and earlier uploads stay in the project.

```sh
GITLAB_TOKEN=glpat-… canned-schedules-companion preview post --forge gitlab \
  --repo group/catalog --issue 12 --api-url https://gitlab.example.com/api/v4 \
  --dry-run canned-schedule-preview
```
