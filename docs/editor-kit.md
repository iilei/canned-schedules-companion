# editor-kit check

```sh
canned-schedules-companion editor-kit check [flags] [dir]
```

A catalog can commit its [editor kit](https://iilei.github.io/canned-schedules/editors.html) (`.editor-support`, as
the consumer example's `mise run schedule:editor-kit` writes it), so everyone who clones the catalog gets the
schedule syntax and the catalog's state colours in nano, VS Code and JetBrains IDEs without installing anything. The
kit is generated from the catalog's flags, and nothing keeps the committed files in step with them: after a change
to the states in `canned-schedules.args`, editors would still show the old states, and a new state in red as unknown.

`editor-kit check` builds the kit again from the flags (the evaluation flags of the other commands, usually the
lines of `canned-schedules.args`) and compares it with `dir` (default `.editor-support`), file by file. It builds
with **the canned-schedules version the committed kit names** in its `VERSION`, so a kit written by the catalog's
pinned CLI matches although the companion is built with another core version; only a changed config, or a change in
how the kit is generated, shows. When the versions differ and the kit doesn't match, the message says so: then pin
the same canned-schedules version for the catalog's tools and the companion's release.

It reads files only. Exit codes: 0 the kit matches, 1 it doesn't (the differing, missing and extra files are listed,
with the command that writes the kit again) or the flags give no valid config, 2 no kit in `dir` or an unusable
command line.

```text
the editor kit in .editor-support doesn't match the catalog's config:
  changed: .editor-support/VERSION
  changed: .editor-support/canned-schedules.vsix
  changed: .editor-support/nano/canned-schedule.nanorc
  …
Write it again with the catalog's flags and commit it: canned-schedules editor-kit --output-dir .editor-support plus
the flags of canned-schedules.args (mise run schedule:editor-kit in a repo set up like the consumer example).
```

## On GitHub

`editor-kit/action.yml` installs the release and runs the check with the flags of the checked-out args file, since
the kit has to match the config it is merged with. It needs `contents: read` only.

```yaml
name: Editor kit
on:
  push:
    branches: [main]
    paths: [.editor-support/**, canned-schedules.args]
  pull_request:
    paths: [.editor-support/**, canned-schedules.args]
permissions:
  contents: read
jobs:
  editor-kit:
    runs-on: ubuntu-26.04
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
        with:
          persist-credentials: false
      - uses: iilei/canned-schedules-companion/editor-kit@<commit SHA> # v0.3.14
```

Inputs: `dir`, `args-file` (default `canned-schedules.args`), `version` and `token` (for mise to read the release).

## On GitLab

`templates/editor-kit.yml` runs the check in merge request pipelines and on the default branch when the kit's folder
or the args file changes. It verifies the download against the release key, like the other templates, and needs no
token.

```yaml
include:
  - remote: https://raw.githubusercontent.com/iilei/canned-schedules-companion/refs/tags/v0.3.14/templates/editor-kit.yml
    integrity: sha256-j+L33iUuzyU+MknhcWf3pPrnFBhPHeG+TSBxd87piVg=
```

Inputs: `dir`, `args-file`, `stage`, `image` and `version`.
