# CLAUDE.md

Read [`AGENTS.md`](AGENTS.md) for architecture, invariants, and test commands, [`LINGUISTICS.md`](LINGUISTICS.md) for all 10 linguistic resolution rules, and [`SKILL.md`](SKILL.md) when onboarding a user on their machine.

Quick checks:
- Run vet & tests: `go vet ./... && go test -race ./...`
- Never add external Go dependencies (`go.mod` stays pure stdlib) or hardcode third-party vendor paths/formats in `cmd/` or `internal/`.
- Never rewrite the user's original prompt; only inject concise advisory `additionalContext` (or export `rules-md`).
- Keep all files, tests, and examples 100% generic with zero personal data or secrets.
- Keep tests 100% hermetic (never touch real `$HOME`).
