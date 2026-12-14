# Changelog

All notable changes to `englessias` are documented here.

## [0.4.1] - 2026-12-14

### Added
- **Optional `--ref` canonical source-of-truth pointer (`remember`, `list`, `resolve`, `import`, `export`):**
  - Attach a verified local file/directory path or offline Git/HTTP/SSH URL to any lexicon term with credential/secret filtering and lossless round-tripping across JSON, TSV, and Markdown import/export.
- **Per-chat normalized `impact` metrics & editorial reports (`impact`):**
  - Added per-chat normalized metrics (`Median wait / chat`, `Avg wait / chat`, `Friction tokens / chat`, `Targeted searches`, explicit sample sizes) alongside `--html` editorial card output, `--markdown`, and `--limit`.

### Fixed
- **Russian fuzzy-typo & candidate guards (`internal/linguistics`, `internal/matcher`):**
  - Guarded common Russian words (`прошу`/`просить`, `проч`, `строго`, etc.) against fuzzy typo false positives and candidate-word noise.
- **Linux archive extraction in `install.sh`:**
  - Fixed GNU `tar` extraction flags when unpacking Linux release archives.

### Docs
- Polished prebuilt install flow, `hook --format` options, flag wording, and portable glossary/dictation/Raycast/Spotlight export guidance in `SKILL.md` and `README.md`.

## [0.4.0] - 2026-12-14

### Changed — Single Zero-Dependency Go Binary & Multi-Agent Upgrades
- **Pure Go 1.22+ rewrite (`cmd/englessias`, `internal/*`):**
  - Replaced the Python package with a single static Go binary (~1–5 ms offline lookup, zero external dependencies, pure standard library, embedded starter lexicon).
  - Removed Stage-2 LLM and SQLite FTS5 code to keep the core 100% offline, minimal, and fast by design.
- **Multi-format transcript auditing (`internal/audit/transcript.go`, `internal/audit/html_report.go`):**
  - Added single-document `.json` transcript support (Gemini CLI `messages[]`/`gemini`/`toolCalls`/`tokens`, Cline/Roo Code JSON arrays, `model` role) and lightweight Aider `.md` (`#### <prompt>`) parsing alongside `.jsonl` and `.jsonl.zst`.
  - Fixed Claude Code multi-block `<system-reminder>` user messages and `isMeta` hook-context extraction so hook-assisted turns are accurately tracked.
  - Added self-contained offline HTML audit report (`englessias audit --html [PATH]`, `0600` permissions, pure static HTML+CSS aggregate stats with zero JS, strict zero-leak `--redact` mode).
- **RU + EN mixed-language linguistics (`internal/linguistics/lang.go`, `internal/matcher/matcher.go`, `internal/lexicon/demo_lexicon.tsv`):**
  - Added strictly end-only RU derivational adjectives (`-овск/-евск`, `-ов/-ев`, `-ск`, `-н` + full adj cases) and diminutives (`-шка/-шку/...`, `-ик/-ика/...` with min stem ≥ 4 protecting `логика`/`кубик`/`физика`/`топик`) with strict no-front-chopping guards on adjectives.
  - Added mixed-script single-token splitting (Latin root + Cyrillic suffix, e.g. `PRы`, `PGшка`, `JSом`, `TSом`) with `when`/`not_when` context enforcement.
  - Added spoken / spelled-out English acronym detection (2–5 spoken Cyrillic letter sequences resolving to `API`, `CI/CD`, `SQL`, `SSH`, `DNS`, `CLI`, `Pull Request`, `IDE`) with `not_when` context enforcement.
  - Added built-in `API` and `CI/CD` entries to the embedded demo lexicon.
- **Agent & cross-platform ergonomics (`cmd/englessias/main.go`, `internal/config`, `internal/hooks`, `internal/lexicon`, `SKILL.md`):**
  - Added `resolve --explain` (human + `--json` traces for accepted matches and `not_when`/`missing_when`/`suppressed_correction` rejections), `init --source <glob>`, `export --format rules-md` for hookless agents, `import -` (stdin), CSV/Markdown-table/header-skipping/2-column import, and empty-audit hints.
  - Added Windows `%VAR%` / `$VAR` / `${VAR}` expansion in `ExpandHome`, Windows backslash & drive path stripping (`C:\...`), and expanded hook payload keys (`tool_info`, `userPromptSubmit`, `trajectory_id`, `task_id`, `agent_action_name`, `hook_name`).
  - Upgraded `SKILL.md` with an 8-agent quick matrix (Claude Code, Codex CLI, Gemini CLI, Cursor, Windsurf, Cline/Roo Code, Aider, OpenCode), stdin import template, and `--explain` pre-wire verification flow.

## [0.3.0] - 2026-12-14

### Fixed — Reliability, Linguistics, Hook Runtime, Indexing, Audit & CLI
- Added strict load mode on mutating paths, advisory file locks, atomic `0600` writes, and secret/PII checks on `aliases`/`when`/`not_when`.
- Improved fenced code block stripping, unambiguous alias `when`-bypass, cross-script phonetic restrictions, shifted keyboard layout keys, and streaming transcript parsing.
- Enforced ≥ 10 baseline sessions (`insufficient_baseline`), non-overlapping before/after deltas, and corrupt-file diagnostics in `doctor`.

## [0.2.0] - 2026-12-14

### Changed — Clean Generic Core
- Replaced hardcoded vendor scanners with explicit `history_sources` globs, generic `englessias hook --format standard|wrapped`, portable exports, and agent-driven recipes in `SKILL.md`.
- Made `allow_inline_memory` opt-in (`false` by default) and hardened privacy guards and NFC normalization.

## [0.1.0] - 2026-12-13

- Initial release of `englessias` zero-dependency multilingual & voice-dictation term layer.
