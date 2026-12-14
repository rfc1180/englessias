# AGENTS.md — Working Guide for AI Agents in `englessias`

## Purpose
`englessias` is a single zero-dependency Go 1.22+ binary that acts as an offline pre-prompt linguistic layer, resolving multilingual, mixed-language, inflected, wrong-layout, and voice-dictated terms for AI coding agents before the main model starts thinking.

## Architecture & File Map
- `cmd/englessias/main.go` — standalone CLI entrypoint (`init`, `resolve`, `hook`, `remember`, `forget`, `lexicon`, `export`, `import`, `audit`, `impact`, `doctor`, `status`).
- `internal/config/` — `~/.englessias` config persistence, `$VAR`/`${VAR}`/`%VAR%`/`~` path expansion, atomic writes (`0600`), and advisory file locking.
- `internal/lexicon/` — personal lexicon persistence (`lexicon.json`), embedded starter pack (`demo_lexicon.tsv`), JSON/CSV/TSV/Markdown/stdin import, exports (`json`, `tsv`, `vocab-txt`, `rules-md`), and opt-in chat memory commands.
- `internal/linguistics/` — Unicode NFC normalization, pluggable `LanguagePack` (`ru` + `en` included; derivational adjectives, diminutives, `IsRuSuffix`), cross-script phonetic skeletons, bounded Damerau-Levenshtein, and wrong-keyboard layout converter (`QWERTY ↔ ЙЦУКЕН`).
- `internal/matcher/` — Stage-1 offline matcher implementing linguistic resolution, zero-reflection binary index cache (`matcher.cache`), mixed-script tokens, spoken English acronyms, `--explain` match traces, and URL/path stripping (Unix + Windows).
- `internal/hooks/` — fail-open stdin/stdout JSON hook runtime (`--format standard|wrapped|antigravity|auto`), session receipt deduplication, and bounded `metrics.jsonl` telemetry.
- `internal/audit/` — read-only multi-format transcript parser (`.jsonl`, `.jsonl.zst`, `.json`, `.md`), strict term-friction measurement, offline HTML dashboard (`--html`), Markdown report (`--markdown --redact`), before/after `impact`, and `doctor` diagnostics.
- `internal/privacy/` — PII/secret detector, redactor, and opt-out parser.

## Hard Invariants (Must Preserve on Every Change)
1. **Zero external dependencies:** Go 1.22+ standard library only (`go.mod` must have zero `require` directives).
2. **Clean vendor-free core:** never hardcode third-party app paths, agent config patchers, or `$HOME` auto-scanners in Go code — keep app-specific discovery/wiring recipes in `SKILL.md`.
3. **Fail-open hooks:** `englessias hook [--format standard|wrapped|antigravity|auto]` MUST exit `0` and output valid JSON (`{}` on any error or empty hint).
4. **Fast offline matching:** keep Stage-1 offline latency under ~5 ms on typical lexicons.
5. **End-only inflection stripping:** strip grammatical/derivational inflections strictly from the END of words. Adjectives must never trigger front-chopping; prefix trims (dictation glue) MUST be marked `Soft: true`.
6. **Privacy guard:** never store sensitive data in `lexicon.json`, never log raw prompt text to `metrics.jsonl`, never silently scan `$HOME` when `history_sources` is empty, keep `allow_inline_memory: false` by default, and keep `--html` / `--redact` 100% offline with zero leaks.
7. **Hermetic tests & zero personal data:** tests must never touch the host's real `$HOME`; keep all code, tests, comments, TSV, and docs 100% generic.

## Verification Before Finishing Any Edit
```bash
go vet ./...
go test -race -v ./...
```
All linguistic regression tests, privacy tests, multi-format transcript tests, CLI smoke tests, and 0-false-positive checks must pass.
