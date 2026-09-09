# Contributing

The most valuable contribution is a new detection rule. Rules are data, not
code — one entry in `internal/rules/rules.go`:

```go
{ID: "unity-library", Category: "Unity", Match: []string{"**/Library"},
	Guards: []string{"Assets", "ProjectSettings"}, Safety: findings.Safe,
	What: "Unity import cache", Cost: "Unity re-imports assets on next open"},
```

Guidelines:

- `Match`: one of three forms.
  - `**/name` — a per-project directory, matched anywhere. Needs `Guards`.
  - `~/a/b` — one exact path.
  - `~/a/*/c`, `~/a/Name*` — a wildcard segment, expanded against the
    filesystem when the scan starts. Use it for caches stored one directory
    per version, e.g. `~/.asdf/installs/golang/*/packages`. A wildcard that
    matches nothing is inert, never a match-everything.
- `Guards`: sibling files that prove the match (prevents false positives) —
  required for every `**/` rule.
- `Safety`: `Safe` only if the data regenerates with zero user action.
  Anything that resets state or loses data is `Review`.
- `What`/`Cost`: one short sentence each; `Cost` must say what the user pays
  after deleting.
- `PerChild`: emit one finding per immediate subdirectory instead of one for
  the whole match. Use it when the real question is "which of these versions
  do I still need?" — Xcode device symbols, dated archives, per-version IDE
  caches. Pair it with `KeepNewest: 1` to downgrade the most recently modified
  child to `Review` and say why. Children under 10 MiB are folded away so the
  big ones stay visible; if none clear that floor the whole match is reported
  as a single finding.
- Verify the path actually exists on a real machine before adding the rule,
  and size it. Rules written from memory get the layout wrong: Genymotion
  keeps its weight in `system-images` and `ova`, not the `deployed` directory
  you would guess.
- Add a test case in `internal/rules/rules_test.go` and update the count in
  `TestSeedIntegrity`.

Run `go test ./... && go vet ./...` before opening a PR.
