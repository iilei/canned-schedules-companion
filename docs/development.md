# Development

```sh
mise run check   # format check, vet, lint, Markdown lint, tests (race detector), build
```

## Preparing a release

The PR that prepares a release moves every reference to the companion's own version, then the tag goes on the merged
commit:

```sh
mise run version:bump 0.3.14   # version defaults, the docs' GitLab includes and their integrity hashes
mise run check
# after the merge, on master:
git tag -s v0.3.14 -m v0.3.14 && git push origin v0.3.14
```

`version:bump` reads the current version from `action.yml` and finds the version inputs by their path with yq, not by
file name: every tracked YAML file whose first document has `.inputs.version.default` (a composite action) or
`.spec.inputs.version.default` (a GitLab component), so an action or component added later moves too. It edits
only those lines, since yq would rewrite whole files, and notes any that named another version. In every Markdown
file but CLAUDE.md it moves the tag of this repository's GitLab includes, recomputes their integrity hashes and
moves the `# vX.Y.Z` comment after a pinned commit. It lists anything still naming the old version and ends with
`action:version`, the check the release build runs first. That check finds the same inputs the same way, requires each
to install the tag's release, and requires every GitLab component to be included in the docs from the tag with its
current integrity, so a new component without docs fails the release before any draft exists. It leaves `go.mod` alone: the canned-schedules version the
companion is built with moves with `go get`.
