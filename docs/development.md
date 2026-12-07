# Development

```sh
mise run check   # format check, vet, lint, Markdown lint, tests (race detector), build
```

## Preparing a release

The PR that prepares a release moves every reference to the companion's own version, then the tag goes on the merged
commit:

```sh
mise run version:bump 0.3.13 0.3.14   # version defaults, the docs' GitLab includes and their integrity hashes
mise run check
# after the merge, on master:
git tag -s v0.3.14 -m v0.3.14 && git push origin v0.3.14
```

`version:bump` refuses to run when `action.yml` doesn't install `from`, lists anything still naming `from`, and ends
with `action:version`, the check the release build runs first. It leaves `go.mod` alone: the canned-schedules
version the companion is built with moves with `go get`.
