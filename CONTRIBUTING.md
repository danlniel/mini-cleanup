# Contributing

The most valuable contribution is a new detection rule. Rules are data, not
code — one entry in `internal/rules/rules.go`:

```go
{ID: "unity-library", Category: "Unity", Match: []string{"**/Library"},
	Guards: []string{"Assets", "ProjectSettings"}, Safety: findings.Safe,
	What: "Unity import cache", Cost: "Unity re-imports assets on next open"},
```

Guidelines:

- `Match`: `~/`-prefixed exact paths, or `**/name` for per-project dirs.
- `Guards`: sibling files that prove the match (prevents false positives) —
  required for every `**/` rule.
- `Safety`: `Safe` only if the data regenerates with zero user action.
  Anything that resets state or loses data is `Review`.
- `What`/`Cost`: one short sentence each; `Cost` must say what the user pays
  after deleting.
- Add a test case in `internal/rules/rules_test.go` and update the count in
  `TestSeedIntegrity`.

Run `go test ./... && go vet ./...` before opening a PR.
