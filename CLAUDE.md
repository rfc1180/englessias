# CLAUDE.md

Read [`AGENTS.md`](AGENTS.md) for architecture, invariants and tests, and [`LINGUISTICS.md`](LINGUISTICS.md) for matching rules. Use the [temporary example](skills/englessias-project-glossary/SKILL.md) for one term and the [setup guide](skills/englessias/SKILL.md) for a requested audit or persistent configuration.

Quick checks:
- Run vet & tests: `go vet ./... && go test -race ./...`
- Never add external Go dependencies (`go.mod` stays pure stdlib) or hardcode third-party vendor paths/formats in `cmd/` or `internal/`.
- Never rewrite the user's original prompt; only inject concise advisory `additionalContext` (or export `rules-md`).
- Keep all files, tests, and examples 100% generic with zero personal data or secrets.
- Keep tests 100% hermetic (never touch real `$HOME`).
