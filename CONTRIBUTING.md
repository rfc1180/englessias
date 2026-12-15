# Contributing to `englessias`

Contributions are welcome — especially new language morphology packs, linguistic regression tests, and documentation improvements!

## Core Architecture Principles

1. **Zero external dependencies:** Go 1.22+ standard library only. Never add third-party packages to `go.mod`.
2. **Clean, vendor-agnostic core:** Do not hardcode third-party app paths, proprietary config schemas, or vendor formats inside `cmd/` or `internal/`. Put app-specific discovery & integration recipes in [the setup skill](skills/englessias/SKILL.md).
3. **Fail-open hooks:** `englessias hook` must always exit `0` and output valid JSON (`{}` on any error or empty hint).
4. **End-only inflection stripping:** Strip grammatical and derivational suffixes strictly from the end of words. Adjectives must never be front-chopped; any start-of-word trim (dictation glue) must be flagged `Soft: true`.
5. **Privacy first:** Never bypass `internal/privacy`, never log raw prompt text, and never commit personal data or real user transcripts.
6. **Hermetic tests:** Tests must never read from or write to the host's real `$HOME`.

## Adding a New Language Pack

1. Implement `linguistics.LanguagePack` in `internal/linguistics/`:
   - `Name() string` — language code (`"es"`, `"de"`, `"uk"`, etc.).
   - `StemFromEnd(word string) []string` — suffix-stripping rules keeping safe minimum stem length.
   - `IsCommonWord(word string) bool` — frequent everyday words excluded from fuzzy lookups.
   - `IsCommonVerb(word string) bool` — optional everyday inflected verb filter.
2. Register the pack in `internal/linguistics/lang.go` (`packs` or `RegisterPack`).
3. Add positive and zero-false-positive regression tests in `internal/matcher/matcher_test.go`.

## Development & Verification

```bash
# Run static checks and full hermetic race-enabled test suite
go vet ./...
go test -race -v ./...

# Build binary and run isolated CLI smoke checks
go build -o /tmp/englessias-dev ./cmd/englessias
ENGLESSIAS_HOME=/tmp/englessias-smoke /tmp/englessias-dev init --with-demo
ENGLESSIAS_HOME=/tmp/englessias-smoke /tmp/englessias-dev doctor
ENGLESSIAS_HOME=/tmp/englessias-smoke /tmp/englessias-dev resolve "check post gres in kuber netes" --explain --no-metrics
ENGLESSIAS_HOME=/tmp/englessias-smoke /tmp/englessias-dev resolve "подними контейнер в докере и проверь пост гре" --explain --no-metrics
ENGLESSIAS_HOME=/tmp/englessias-smoke /tmp/englessias-dev export --format rules-md
rm -rf /tmp/englessias-dev /tmp/englessias-smoke
```
