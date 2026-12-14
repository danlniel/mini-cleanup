# CLAUDE.md

mini-cleanup is a Go TUI disk cleaner for macOS: `cmd/mini-cleanup` plus small
packages under `internal/`. For adding detection rules, see `CONTRIBUTING.md`.

## Commands

- `make test` runs `go test ./...`
- `make check` runs vet, race tests and the gofmt gate, the same as CI. Run it
  before pushing.
- `make run ARGS="--path ~/dev --min-size 100M"` builds and runs a scoped scan

## This repo is public

Files, commit messages and PR descriptions are all world-readable. Never put
real machine or employer details into any of them:

- no IP addresses, SSH logins or hostnames. Call the test Mac `mini`, its SSH
  config alias.
- no employer, organization or internal project names, and no real paths that
  contain them. Use `acme/app` or `<org>/<project>`.
- no CI runner IDs or tokens, not even shortened ones
- home paths in tests and docs are `/Users/u`, never the real username

Most leaks come from real scan output. When you copy figures from a real run
into a spec, a test or a PR, rewrite the paths first.

Check what is about to be pushed (add the author's employer and its project
names to the pattern yourself; they must not be written into this file):

```sh
{ git diff origin/main... | grep '^+'; git log origin/main.. --format=%B; } | grep -n -E \
  '([0-9]{1,3}\.){3}[0-9]{1,3}|/Users/[a-z]{2,}|gh[pousr]_|glr[t]-|AKI[A]|sk-an[t]-|PRIVATE [K]EY'
```

Only added lines are checked. The brackets in the pattern stop it from
matching its own text in this file.

To scan all of history, pipe the revisions into git with
`git rev-list --all | xargs git grep -I -n -E -e '<pattern>'`. Don't write
`git grep ... $(git rev-list --all)`: zsh does not split that into separate
arguments, so git fails, and with stderr hidden it looks like a clean result.

## Docs

- `docs/superpowers/specs/` holds dated design docs, one per feature. Commit
  them.
- `docs/superpowers/plans/` holds implementation plans. Commit them.
- Handover prompts for the next AI session stay out of the repo. Put them in
  `.superpowers/`, which ignores itself through its own `.gitignore`. They
  collect machine details and go stale once the feature ships.

## Git

PRs have been squash-merged into `main`, so afterwards local `main` and the
feature branch diverge from `origin/main`. Don't `git pull` that state. First
confirm nothing is lost: `git diff <feature-branch> origin/main` is empty, or
the local commits are on a pushed branch. Then run
`git switch main && git reset --hard origin/main`.

## Testing on the Mac mini

Over SSH there is no TTY, so the TUI exits with `could not open a new TTY`. Use
`--json` there. The mini is arm64:

```sh
GOARCH=arm64 go build -o /tmp/mini-cleanup ./cmd/mini-cleanup
scp /tmp/mini-cleanup mini:/tmp/
ssh mini '/tmp/mini-cleanup --json --path ~ --min-size 500M' | jq .totals
```

If the mini says `bad CPU type in executable`, the binary is x86_64. Check
`go env GOARCH` on the build machine. An x86_64 Go install on an arm64 Mac has
caused this before.
