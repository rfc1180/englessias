# Changelog

All notable changes to `englessias` are documented here.

## [Unreleased]

## [0.7.1] - 2026-12-16

- Keep the English README, skill descriptions and study links in English. Open the Russian guide from the language switcher.
- Use English by default in the optional Python study tools, including role labels, validation messages and review notes. Pass `--lang ru` to `prepare` for Russian. The build step keeps the language of existing studies.
- Add an English walkthrough for working with complete conversations. Update the installation and download links in both guides.

## [0.7.0] - 2026-12-16

- Print an English or Russian agent brief with `englessias study`. Export the complete offline kit into a new directory with `englessias study --out research-kit`, including from a standalone binary.
- Prepare selected, sanitized conversations with optional standard-library Python tools. Keep whole chats aside, review nicknames against user messages and preserve dates, defaults and clarifying questions in a draft for the next session.
- Compare the agent's first choices on paired tasks. The examples use fictional data and require no access to private chats.
- Honor explicit Russian dictionary opt-outs such as “без словаря, …” and “не используй словарь” for hints and inline memory. The next request remains independent.
- Skip repeated word pairs and triples in long pastes and narrow Russian suffix checks while preserving their order.

## [0.6.0] - 2026-12-15

- See how many chat files were accepted, skipped, incomplete or unreadable per source. Full audits read longer streams and separate scheduled runs from manually started tasks in mixed chats.
- Review every eligible row with `--all-candidates --json`. Compare names from an earlier vocabulary with `--inventory` and check the counts for each spelling.
- Replay two complete glossaries on the same user messages with `audit --lexicon before.json --compare-lexicon after.json --json`. Check both newly emitted hints and earlier hints that disappeared.
- Count repeated paths once, apply time windows before limiting the queue and keep the scan checkpoint unchanged on incomplete reads or missing input.

## [0.5.1] - 2026-12-15

- GitHub CLI can install both agent skills by name. The full setup guide moved from `SKILL.md` to `skills/englessias/SKILL.md`. The quick example runs without access to chat history.
- Download the Russian vocabulary list, Markdown reference, four topic packs, combined dictionary and test phrases directly from the release. Each file has a SHA-256 checksum.

## [0.5.0] - 2026-12-15

### Getting started
- Try a multilingual project glossary in a temporary directory without reading chat history. The quick skill and the full audit guide are separate.
- Follow the setup guide for Claude Code or Codex CLI and verify the exact hint your local hook returns.
- The Windows cache test checks writability using the Windows file attribute. Unix tests still require mode 0600.

### Added
- **Multi-Wave Pyramid Discovery (`audit --full`, `--uncovered`, `--control-cues`, `--sample-utterances`, `scan`):**
  - Added full-corpus scanning (`--full` / `--limit 0`), residual gap filtering (`--uncovered` + `coverage_stats`), and checkpointed incremental `englessias scan` (`scan_state.json`, read-only by default, `--advance` / `--save-checkpoint` to persist).
  - Expanded discovery to 7 orthogonal streams: `top_recurring_terms`, `top_recurring_acronyms`, `top_recurring_phrases`, `top_short_utterances`, `control_language_cues` (via `--control-cues`, with sentence/line-level verbatim boilerplate suppression across multi-session long turns), `detected_corrections`, and `recurring_search_targets` (with `needs_ref` / `[needs --ref]` flagging known terms lacking a `--ref` pointer), plus `--sample-utterances N` short-utterance pooling.
  - Filtered `"preposition + already-covered-term"` 2-grams under `--uncovered` to keep residual phrase discovery clean.
- **Offline Diagnostics & Telemetry Hygiene (`doctor --check-refs --check-guards`, `impact`):**
  - Added `englessias doctor --check-refs` (offline local `--ref` path verification) and `--check-guards` (automatic linter for `self_word_in_when`, `same_stem_in_not_when`, and `unguarded_short_alias` footguns).
  - Added noisy and stale lexicon hygiene diagnostics to `englessias impact`.
- **Stateless verification gate (`verify`):**
  - Added `englessias verify` for zero-side-effect positive, negative (`-`), and forbidden (`!Term`) regression checks against the active lexicon.
- **Typed entries (`--kind term|phrase|ref`) & clean `vocab-txt` export:**
  - Added optional `kind` classification on lexicon entries (`remember`, `list`, `import`, `export`) so `--format vocab-txt` exports clean vocabulary/dictation terms while `--format rules-md` retains full structured hints.

### Fixed
- **Short (`<= 4`-rune) alias `when:` guard enforcement (`internal/matcher`):**
  - Enforced explicit `when:` context guards consistently across all `<= 4`-rune aliases (including 4-char Russian vowel-ending aliases stemming to 3-char roots), preventing guarded short aliases from bypassing `when:` while keeping unambiguous long aliases unaffected; bumped binary cache format to v6.
- **Everyday Russian typo-shield & `-ьн-` derivational adjective stemming (`internal/linguistics`, `internal/lexicon`):**
  - Added `-ьн-` derivational adjective stemming (`футбольном` → `футбол`) so `not_when` context guards reliably match soft-sign adjectives, tightened demo `Auth` context guards, and expanded the generic everyday Russian stop-word shield against distance-1 typo false positives.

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
