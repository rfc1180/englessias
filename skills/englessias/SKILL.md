---
name: englessias
description: Build a project glossary from recurring names and corrections in authorized local chats, verify it and set up prompt hooks for Claude Code or Codex CLI. Use for an explicit audit or persistent setup. Собрать словарь проектов по выбранным чатам и подключить подсказки агенту.
license: MIT
---

# Build and connect a project glossary with englessias

For a demonstration or a single unfamiliar project name, use the [quick skill](https://github.com/rfc1180/englessias/blob/v0.5.1/skills/englessias-project-glossary/SKILL.md). Run its temporary example only. It needs no transcripts or agent configuration.

Use the workflow below for an explicitly requested vocabulary audit or persistent setup. Limit all discovery steps to authorized sources, including files, transcripts and application settings. Use a private temporary directory for each run. Substitute that directory for the sample scratch paths throughout.

Check `englessias --help` for `verify` and `scan` before using the full workflow. These require [v0.5.0 or later](https://github.com/rfc1180/englessias/releases). The [integration guide](https://github.com/rfc1180/englessias/blob/v0.5.1/docs/project-glossary.md) covers both agents, including Codex hook review.

The Go binary (`cmd/englessias`, `internal/*`) is intentionally **generic, zero-dependency, and vendor-agnostic**. All app-specific discovery paths and agent wiring recipes live here in `SKILL.md`.

---

## Top of the Pyramid (Read Before Doing Anything)

### L0 — The Core Job of Step 1
The first step with `englessias` is **not** "skim 80 chats for 20 grep words and write a tiny glossary."
The first step is to build a **complete, verified map of the understanding gap** between *how the user speaks and works* and *how their AI agents hear and search*. Every downstream artifact — the agent lexicon, source-of-truth `--ref` pointers, user workflow phrases, dictation/launcher vocabularies, non-lexicon rule fixes, and ongoing updates — flows cleanly from this single map.

### L1 — Three Non-Overlapping Pillars of the Gap
Check all three pillars across multiple expanding waves so nothing falls through the cracks and nothing gets dumped into the wrong bucket:

1. **Language (How the user names things & gives commands):** project/service/model/tool names, 2–3 character acronyms, cross-script transliterations, inflections, keyboard-layout slips, voice-dictation splits, homonyms, and recurring short commands / workflow phrases.
2. **Landmarks (Where truth lives):** active repositories, workspace folders, installed local apps & CLIs, nested documentation/atlas/module catalogs, and the boundary between live systems vs dead archives (`--ref` targets).
3. **Input & System Gaps (What breaks before or outside the lexicon):** recurring STT/dictation glitches and OS/launcher replacements on the human-input side, silent misunderstandings revealed by user self-corrections (no `grep` ever ran), and structural rule/doc gaps that belong in `AGENTS.md`/rules rather than `lexicon.json`.

### Entry Modes (Two-Tier Discovery)
- **Standard 4-Wave Discovery (Default for `<= 300` live sessions):** run Waves 1 → 2 (`--uncovered`) → 3 (Orthogonal Sweep) → 4 (Saturation Gate, Critical Review & Scaled `verify`), producing all 5 clean outputs.
- **Deep Discovery Mode (Default for `> 300` live sessions, or whenever the user asks for maximum completeness):** run Standard Waves 1–4 **plus** the 6 Deep Passes (**A** Top-5 Project Internals & UI Screens/Widgets, **B** Knowledge Catalogs & Selective `INDEX.md`/TOC Expansion, **C** Control Language & Style Dialect via `--control-cues --sample-utterances 400`, **D** Guarded Everyday Domain/Business Vocabulary, **E** Negative Boundaries: Archives & "Do Not Confuse" Pairs, **F** `doctor --check-refs --check-guards` & Scaled Hygiene Gate).
- **Quick 1-Minute Preview (Only if explicitly requested):** if the user asks only for a fast dry-run ("just show me a quick preview"), run `englessias audit --all-turns --limit 160 --top 25`, label it explicitly as a *preview slice (not a full map)*, and offer Standard or Deep Discovery next.

---

## Ground Rules (Non-Negotiable)
1. **Read-only discovery first:** never edit any real agent config, hook file, rules file, or live `~/.englessias/lexicon.json` until the user sees the proposed outputs and approves. (Use an isolated staging sandbox `ENGLESSIAS_HOME=/tmp/englessias-staging` during multi-wave `--uncovered` discovery and `verify`!)
2. **Zero secrets or PII:** never put emails, API keys, tokens, passwords, phone numbers, card numbers, tax IDs, credentialed URLs, or private client IDs into the lexicon, reports, or verification files.
3. **Never rewrite the user's prompt:** `englessias` only injects short advisory `additionalContext` (or exports static `rules-md` for hookless agents).
4. **Always back up before editing:** save a timestamped `.bak` copy of any real agent config and preserve all existing hooks untouched.
5. **Hard verification gate before wiring:** run `englessias verify` against a scaled regression suite (positives + everyday negatives + `!ForbiddenTerm` homonym anti-collisions) and require **100% PASS** before touching any agent config.
6. Read [`LINGUISTICS.md`](https://github.com/rfc1180/englessias/blob/v0.5.1/LINGUISTICS.md) when explaining stemming, derivational adjectives, mixed-script tokens, spoken acronyms, homonyms (`when`/`not_when`), keyboard layouts, or dictation glues.

---

## 9-Agent Quick Matrix

Check which agent(s) exist locally (read-only) before Phase 1 and Phase 3:

| Agent | Transcript Glob (macOS / Linux) | Transcript Glob (Windows) | Integration Mode | Config / Rules Target |
| --- | --- | --- | --- | --- |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` | `%USERPROFILE%\.gemini\antigravity-cli\brain\*\.system_generated\logs\transcript.jsonl` | `hook --format antigravity` (`PreInvocation`) | `~/.gemini/config/hooks.json` |
| **Claude Code** | `~/.claude/projects/*/*.jsonl` | `%USERPROFILE%\.claude\projects\*\*.jsonl` | `hook --format wrapped` (`UserPromptSubmit`) | `~/.claude/settings.json` |
| **Codex CLI** | `~/.codex/sessions/**/*.jsonl` *(and `~/.codex/sessions/**/*.jsonl.zst` if archives exist)* | `%USERPROFILE%\.codex\sessions\**\*.jsonl` | `hook --format wrapped` (`UserPromptSubmit`) | `~/.codex/hooks.json` |
| **Gemini CLI** | `~/.gemini/tmp/*/chats/session-*.json` | `%USERPROFILE%\.gemini\tmp\*\chats\session-*.json` | `hook --format wrapped` (`BeforeAgent`) | `~/.gemini/settings.json` |
| **Cursor** | *(no plain JSONL transcripts)* | *(no plain JSONL transcripts)* | `export --format rules-md` *(hook does not inject context)* | `.cursor/rules/englessias.mdc` |
| **Windsurf** | *(no plain JSONL transcripts)* | *(no plain JSONL transcripts)* | `export --format rules-md` *(or pre-prompt hook if supported)* | `.windsurfrules` |
| **Cline / Roo Code** | `~/Library/Application Support/Code/User/globalStorage/saoudrizwan.claude-dev/tasks/*/api_conversation_history.json` *(Linux: `~/.config/Code/...`)* | `%APPDATA%\Code\User\globalStorage\saoudrizwan.claude-dev\tasks\*\api_conversation_history.json` | `export --format rules-md` | `.clinerules` |
| **Aider** | `**/.aider.chat.history.md` | `**\.aider.chat.history.md` | `export --format rules-md` | `CONVENTIONS.md` |
| **OpenCode** | `~/.local/share/opencode/storage/session/*/*.json` | `%USERPROFILE%\.local\share\opencode\storage\session\*\*.json` | `export --format rules-md` *(or `AGENTS.md`)* | `AGENTS.md` |

*(Other hook-capable agents: `englessias hook --format standard|wrapped|antigravity|auto`. `englessias audit` and `englessias scan` natively read `.jsonl`, `.jsonl.gz`, `.jsonl.zst`, `.json`, and `.md` transcripts.)*

---

## Phase 0 — Ensure Binary Is Available

Check `command -v englessias`. If missing and installation is authorized, download the matching archive from [GitHub Releases](https://github.com/rfc1180/englessias/releases/tag/v0.5.1) and verify its SHA-256 against `checksums.txt`. With Go 1.22+ you can also install from source.

```bash
go install github.com/rfc1180/englessias/cmd/englessias@v0.5.1
# or from a local clone:
make install   # installs to ~/.local/bin/englessias
```

---

## Phase 1 (Rails A) — 4-Wave Iterative Discovery (Read-Only Staging)

A single pass over the top 80 terms routinely misses **70–80%** of a real power-user's domain vocabulary, acronyms, short commands, installed apps, and nested `--ref` landmarks. Run **4 distinct, non-redundant waves** inside an isolated staging directory (`ENGLESSIAS_HOME=/tmp/englessias-staging`) so each wave subtracts what is already covered and digs into a genuinely new layer.

Use `--redact` for shareable summaries and inspect the result before sharing. Only inspect unredacted snippets locally when the task requires it and access is authorized.

### Wave 1 — Broad Map (Full Corpus 6-Signal Census + Input Forensics + Primary Workspace)
1. **Run full-corpus multi-agent audit** passing only authorized transcript globs that exist locally (including `.jsonl.zst` archives; runs in ~10–15s in parallel):
   ```bash
   englessias audit \
     --source "~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl" \
     --source "~/.claude/projects/*/*.jsonl" \
     --source "~/.codex/sessions/**/*.jsonl" \
     --source "~/.codex/sessions/**/*.jsonl.zst" \
     --full --all-turns --top 120 --json > /tmp/englessias-wave1.json
   ```
   Inspect **ALL 6 independent signal streams** in `/tmp/englessias-wave1.json`:
   - `top_recurring_terms` (ranks 1–120: projects, tools, models, domain entities, cross-script/inflected variants)
   - `top_recurring_acronyms` (2–3 character abbreviations like `PR`, `K8S`, `B2B`, `UI`, `UX`, `CI`, `DB`, local-language acronyms)
   - `top_recurring_phrases` (multi-word entity names and recurring workflow phrases, filtering discourse filler)
   - `top_short_utterances` (1–4 word recurring user task-setting, direction, and explanation cues independent of `grep`)
   - `detected_corrections` (explicit `"not X, Y"` / `"I meant X"` / `"I said X, it wrote Y"` repairs catching silent misunderstandings & ASR bugs)
   - `recurring_search_targets` (high-frequency blind-search targets pointing directly to missing `--ref` landmarks or rule gaps)

2. **Layer 2 — Input-Side Forensics (Read-Only, Zero Secrets):**
   Open only approved databases in read-only mode (`mode=ro`). Skip this step when access is out of scope.
   - *Dictation / STT apps:*
     - Wispr Flow: `~/Library/Application Support/Wispr Flow/flow.sqlite` (custom dictionary & recent edit corrections).
     - Spokenly: `~/Library/Preferences/app.spokenly.plist` (`wordReplacements` key — often holds hundreds of real spoken→canonical pairs!).
     - Superwhisper / MacWhisper: check `~/Library/Application Support/<App>/` and `~/Library/Preferences/` for vocabulary JSON/plist/SQLite files.
   - *OS text replacements:* macOS `defaults read -g NSUserDictionaryReplacementItems` (or Windows text-replacement configs).
   - *Launcher snippets / quicklinks / expanders:* Raycast, Alfred, or local text expanders.
   Extract only clean, non-sensitive pairs (strip all emails, phones, addresses, passwords, tokens, private client IDs).

3. **Layer 3 — Primary Workspace Map (Read-Only):**
   Inventory active repos, top-level project folders, local CLI directories (`~/.local/bin`, project `bin/`), and existing rules (`AGENTS.md`, `CLAUDE.md`, `.cursor/rules`, `~/.gemini/config/rules`). Distinguish **live systems** from **dead archives**.

4. **Seed Staging Draft v1:** initialize staging (`ENGLESSIAS_HOME=/tmp/englessias-staging englessias init --with-demo --source ...`) and import Wave 1 findings into staging.

---

### Wave 2 — Residual Tail Harvest (`--uncovered`, Ranks 121–300+ & Missing `--ref`)
Immediately subtract everything already in Staging Draft v1 so the entire uncovered long tail jumps to Rank #1:

```bash
ENGLESSIAS_HOME=/tmp/englessias-staging englessias audit \
  --full --all-turns --uncovered --top 150 --json > /tmp/englessias-wave2.json
```

Inspect `coverage_stats` AND every uncovered stream in `/tmp/englessias-wave2.json`:
- **`top_recurring_terms` (uncovered):** harvest secondary projects, older active tools, domain terms, secondary models, and high-session non-`grep` terms that were buried below rank 120 in Wave 1.
- **`top_recurring_acronyms` (uncovered):** harvest remaining real 2–3 char domain abbreviations — every one MUST get `when:`/`not:` guards!
- **`top_short_utterances` & `top_recurring_phrases` (uncovered):** harvest recurring user workflow commands and multi-word domain entities missed in Wave 1.
- **`recurring_search_targets` (uncovered):** note that `--uncovered` **keeps** terms already in the lexicon if they still lack a `--ref` (`targets_needing_ref`)! Use this list to attach missing verified `--ref` paths to existing entries and discover unindexed folders/tools.

Import Wave 2 additions into staging (`Draft v2`).

---

### Wave 3 — Orthogonal Deep-Angle Sweep (Change Sources & Vocabulary)
Do **not** just re-read the same chat table. Actively sweep **4 orthogonal angles** that raw frequency counts systematically under-capture:

1. **Installed Applications & Local Utilities Cross-Check:**
   List `/Applications`, `~/Applications`, and local CLI/script directories (read-only). Keep every app/utility that the user actually mentions in chats, rules, or dictation replacements — especially tools with non-obvious English names that get transliterated or mangled in voice dictation.
2. **Deep Landmark & Catalog Sweep (`--ref` Depth):**
   Drill **1 level inside** the user's major documentation folders, knowledge/atlas indexes, skill directories, and multi-module apps (key sub-modules, named panels/widgets, major playbooks, recurring named series). Attach verified on-disk `--ref` paths so colloquial mentions jump directly to the exact file or folder.
3. **Phonetic / Dictation & Inflection Expansion:**
   For every high-priority project, app, model, and domain term from Waves 1–3, systematically expand missing spoken transliterations, oblique inflections, multi-word adjective+noun forms (the first adjective inside a multi-word alias is not auto-stemmed), and ASR split glitches. Double-check every short/ambiguous alias has `when:`/`not:` guards.
4. **User Command & Style Dialect Audit (`kind: phrase`):**
   Review the user's recurring short commands across task-setting, explanation-depth, review, and continuation styles (`top_short_utterances` + `top_recurring_phrases`). Add only genuinely actionable operational cues as `kind: phrase` (skip empty filler like `"in general"` or pasted automation templates).

Import Wave 3 additions into staging (`Draft v3`).

---

### Deep Discovery Passes (Run When Live Corpus `> 300` Sessions or User Asks for Maximum Depth)

After Wave 3, execute these 6 targeted deep passes before Wave 4's saturation gate so high-volume power-user workspaces capture internal product UI/modules, expanded past-work TOCs, operational control language, guarded domain vocabulary, and negative boundaries without bloating single-turn prompts:

1. **Pass A — Top-5 Flagship Project Internals & UI Screens/Widgets:**
   Pick the user's top 5 most frequent active projects from Wave 1 and read their **structural skeleton** (read-only: `README`, `AGENTS.md`, plus the list of UI screens, panels, widgets, sidebar tabs, CLI subcommands, and pipeline stages). Extract recurring *internal* sub-product terms (`kind: term` with verified `--ref` pointing directly to the relevant module/widget/doc).
2. **Pass B — Knowledge Catalogs & Selective TOC Expansion (`INDEX.md` → `kind: ref`):**
   Inspect tables of contents / index files across local documentation folders, notes directories, `outputs/`, knowledge/atlas indexes, and local web-chat exports (strictly read-only). First map each top-level catalog; then, for the user's **highest-value indexes/TOCs** (`INDEX.md`, recurring named series, playbooks), selectively expand major named works and series into direct `kind: ref` entries so colloquial titles jump straight to the exact file. Skip raw one-off drafts or private client files; note any unmounted/external archive pointers in Output 5.
3. **Pass C — Control Language & Style Dialect (`--control-cues` + `--sample-utterances`):**
   Rare-token filters intentionally drop ordinary words, yet a user's operational control language (autonomy/background modes, pause/do-not-touch boundaries, explanation-depth/style cues, review & continuation directives) is a huge source of friction. Run:
   ```bash
   ENGLESSIAS_HOME=/tmp/englessias-staging englessias audit \
     --full --all-turns --uncovered --control-cues --sample-utterances 400 --top 120 --json > /tmp/englessias-control.json
   ```
   Review **both** `control_language_cues` (structural 1-word directives & 2–5 word boundary/mode clauses) and `short_utterance_sample` (1–8 word live utterances, even frequency 1–2). Semantically cluster paraphrases of the **same** operational intent into crisp, atomic `kind: phrase` entries (keep distinct intents separate rather than lumping unrelated commands together; do not shrink Wave 3 app/acronym coverage to make room). Skip filler, reactions, and pasted prompt templates; attach `when:`/`not:` guards to any ambiguous short directive so casual everyday mentions stay silent.
4. **Pass D — Guarded Everyday Domain & Business Vocabulary:**
   Surface recurring everyday-word domain/workflow terms from the user's active projects, rules, and chats (e.g., domain concepts like queue, template, sender, pipeline, ranking, campaign, release, staging, commit — terms filtered out by rare-token heuristics). Include them **only** when they carry genuine operational disambiguation AND mandatory `when:`/`not:` context guards so they fire inside domain prompts and remain 100% silent in casual speech.
5. **Pass E — Negative Boundaries ("Archive / Do Not Touch" & "Do Not Confuse A vs B"):**
   Explicitly map two classes of silent errors:
   - *Archived / dead directories or legacy projects:* mark clearly as archived/deprecated (or list in Output 5 *Outside the Lexicon* → `AGENTS.md`) so agents stop hunting in dead folders.
   - *Lookalike / homonym confusion pairs* (from `detected_corrections` and similar project/tool names): add explicit disambiguation and mandatory surrounding-context `when:`/`not:` guards on both sides of each pair.
6. **Pass F — On-Disk `--ref` & Guard Lint Hygiene + Scaled Anti-Noise Gate:**
   Run `ENGLESSIAS_HOME=/tmp/englessias-staging englessias doctor --check-refs --check-guards` and require **0 broken local `--ref` paths** and **0 guard-lint bugs** (`self_word_in_when`, `same_stem_in_not_when`, `unguarded_short_alias`; any broken path found in existing workspace configs goes into Output 5 *Outside the Lexicon*). Scale `verify.txt` proportionally (`>= 250–350` realistic cases on deep corpora, with strong everyday `-|` negative and `!ForbiddenTerm|` homonym coverage — especially testing every Pass C control phrase and Pass D everyday domain term!).

---

### Wave 4 — Saturation Gate, Critical Review & Scaled Regression Check
Run one final `--uncovered` residual check against `Draft v3`:

```bash
ENGLESSIAS_HOME=/tmp/englessias-staging englessias audit \
  --full --all-turns --uncovered --top 80 --json > /tmp/englessias-wave4.json
```

1. **Honest Saturation Check:** compare `coverage_stats` across Waves 1 → 2 → 3 → 4.
   - If Wave 4 **still** reveals a substantial uncovered cluster (`>= 10` genuinely recurring real projects, acronyms, phrases, or missing `--ref` targets), do one targeted Wave 4b fill pass and re-check.
   - Stop cleanly when the uncovered residual contains only routine words, one-off chatter, or generic noise — and report the exact wave-by-wave progression honestly.
2. **Critical Review Pass:** prune weak/one-off/duplicate entries, verify every `--ref` path exists on disk (log broken paths in Output 5 *Outside the Lexicon*), verify 0 secrets/PII, and verify every short/homonym alias carries proper surrounding-context guards.

---

## Phase 2 (Rails B) — Route Findings Into 5 Clean Outputs

Never dump everything into one flat list. Route every validated finding from Phase 1 into its exact output bucket:

### Output 1 — Core Term Lexicon (`kind: term`)
Projects, tools, apps, models, services, 2–3 char acronyms, and voice-dictation/transliteration aliases.
- **Meaning:** crisp disambiguation (`<= 12` words), never paragraphs or instructions.
- **Mandatory guards:** every 2–4 letter alias or everyday homonym (`pr`, `doc`, `cache`, `redis`, `head`, `type`, `кэш`, `редис`, `док`, `пр`) MUST carry `when:` and/or `not:` guards. **Guard rules:** (a) in `not:`, use *surrounding context words* (e.g. `not:салат,грядка` for `редис`), never words sharing the alias's own stem (otherwise the alias token blocks itself); (b) avoid adding 4-letter everyday words as aliases on guarded entries if their 3-letter stem collides with common vocabulary.
- **Scale naturally to the corpus:** a rich multi-month multi-agent corpus typically yields **150–350+ high-signal entries** across 4 waves; a small/new history yields 20–50. Never artificially cap at 25–80 when real uncovered terms remain, and never pad with noise.

### Output 2 — Verified Source-of-Truth Landmarks (`--ref` / `kind: ref`)
Attach verified `--ref <target>` pointers to projects, tools, apps, skills, playbooks, and doc/atlas indexes (local path verified on disk, or clean non-credentialed Git/docs URL). Use `kind: ref` for pure landmark/index entries whose primary role is jumping straight to a canonical file or directory.

### Output 3 — Recurring User Phrases & Commands (`kind: phrase`)
Keep recurring user workflow commands and multi-word dialect phrases strictly separated via `kind: phrase`.
- Only include phrases with clear operational meaning for agents (never empty discourse filler).
- Typing them as `phrase` guarantees `englessias export --format vocab-txt` **automatically excludes** them from dictation vocabularies.

### Output 4 — Outbound Exports (Human Input & Hookless Agents)
Prepare (and export on approval) all matching outbound views from the exact same lexicon:
- **Dictation apps (`vocab-txt`):** `englessias export --format vocab-txt --out vocab.txt` *(exports `term` + `ref` only; 0 `phrase` leakage)* → paste into Wispr Flow, Superwhisper, Spokenly, or MacWhisper to fix errors before they reach the agent.
- **Launchers & OS replacements (`tsv` / `json`):** `englessias export --format tsv --out snippets.tsv`.
- **Hookless agents (`rules-md`):** `englessias export --format rules-md --out <target>` → `.cursor/rules/englessias.mdc`, `.windsurfrules`, `.clinerules`, `CONVENTIONS.md`, `AGENTS.md`.

### Output 5 — Non-Lexicon Findings (Environment & Rules Recommendations)
Anything from Waves 1–4 that is **not** a vocabulary gap (e.g., broken doc paths, undocumented folder maps, live-vs-archive confusion, missing `AGENTS.md` routing rules, or repeated pasted templates that belong in a skill/alias) goes into a concise separate section **"Outside the Lexicon (Rules & Environment Fixes)"** instead of bloating `lexicon.json`.

### Present Results Clearly & Ask for Approval
Present a concise, plain-language report in the user's language (no raw JSON or internal jargon):
1. **Multi-Wave Progression Table:** `Wave 1 → Wave 2 → Wave 3 → Wave 4` (entries, aliases, `--ref` count, guarded count, `coverage_stats` residual, saturation verdict).
2. **Discovery Summary:** live sessions scanned (per-agent split + automated skipped), friction rate/time/tokens, plus what Input Forensics (Layer 2) and Workspace/Apps/Catalogs (Layer 3 / Wave 3) added.
3. **Structured Output Summary:** grouped counts & key highlights for Core Terms (`term`), Landmarks (`ref`/`--ref`), User Phrases (`phrase`), Outbound Exports (`vocab-txt`, `rules-md`, `tsv`), Outside the Lexicon recommendations, and the staging `englessias verify` score.

**If the user asked only for a read-only audit ("don't edit configs yet"), stop here cleanly and wait for approval.**

---

## Phase 3 — Hard Verification Gate, Wiring, & Continuous Loop

### 1. Run the Scaled Regression Gate (`englessias verify`) — Mandatory Before Wiring
Scale your verification suite to the lexicon size (e.g. **40–150+ realistic prompts** covering ~30–50% of entries; zero secrets/PII), testing **all 3 assertion types**:
- `ExpectedTerm|prompt` — positive hits across `term`, `ref`, `phrase`, inflections, transliterations, 2–3 char acronyms, dictation splits, and wrong-layout slips.
- `-|prompt` — everyday negative prompts with lookalike words (MUST emit **0** hints).
- `!ForbiddenTerm|prompt` — homonym anti-collision checks (MUST NOT fire the wrong homonym).

```bash
ENGLESSIAS_HOME=/tmp/englessias-staging englessias verify /tmp/englessias-staging/verify.txt
```

**Require 100% PASS.** Diagnose any failure via `englessias resolve "<prompt>" --explain --no-metrics`, tighten guards or aliases (remember: never put same-stem words in `not:`), and re-run `verify` until 0 failures.

### 2. Apply Approved Lexicon & Wire Agents (With `.bak` Backups)
Once approved by the user:
1. Initialize `~/.englessias` (`englessias init --with-demo --source ...`) and import the verified 6-column typed TSV (`Term\tKind\tAliases\tMeaning\tGuards\tRef`) or Markdown table (`| Term | Kind | Aliases | Meaning | Guards | Ref |`) via `englessias import -`.
2. Re-run `englessias verify verify.txt` against live `~/.englessias` (confirm **100% PASS**).
3. Wire agents cleanly (always save a timestamped `.bak` copy first and preserve existing hooks):
   - **Antigravity (`~/.gemini/config/hooks.json`)** — `hooks.PreInvocation`: `"/full/path/to/englessias hook --format antigravity"` (`timeout: 3`)
   - **Claude Code (`~/.claude/settings.json`)** — `hooks.UserPromptSubmit`: `"/full/path/to/englessias hook --format wrapped"` (`timeout: 3`)
   - **Codex CLI (`~/.codex/hooks.json`)** — `hooks.UserPromptSubmit`: `"/full/path/to/englessias hook --format wrapped"` (`timeout: 3`)
   - **Gemini CLI (`~/.gemini/settings.json`)** — `hooks.BeforeAgent`: `"/full/path/to/englessias hook --format wrapped"` (`timeout: 3`)
   - **Standard JSON-hook agents:** `"/full/path/to/englessias hook --format standard"`
   - **Hookless agents (Cursor, Windsurf, Cline/Roo Code, Aider, OpenCode):** `englessias export --format rules-md --out <target>`
   - **Dictation / Launcher exports (if approved):** `englessias export --format vocab-txt --out vocab.txt`

### 3. Final Smoke Checks, Baseline & Initial Checkpoint
```bash
englessias doctor
printf '{"prompt":"подними контейнер в докере"}' | englessias hook --format wrapped
englessias audit --full --all-turns --save-baseline
englessias scan --save-checkpoint
```
*(Omit `session_id` on one-shot hook smoke tests so repeated runs are not session-deduplicated.)*

### 4. Continuous Evolution Loop (Keeping the Map Alive)
Close by giving the user the two commands that keep their map sharp without starting from scratch:
- **Periodic delta discovery (daily/weekly):**
  `englessias scan --uncovered --top 60` — inspects **only new chats** since `scan_state.json`, automatically hiding already-known entries so only genuinely new terms, acronyms, phrases, corrections, and missing `--ref` targets appear. After reviewing/importing and re-running `englessias verify`, advance the checkpoint with `englessias scan --save-checkpoint`.
- **Honest before/after impact & hygiene (after `>= 7` days / `>= 10` new chats):**
  - `englessias impact --days 7 --html` — shows real per-chat friction delta, per-trigger hit stats, plus **noisy-term warnings** (candidates to tighten `when:`/`not:`) and **stale-term counts** (0-hit entries after `>= 20` hook calls, candidates to prune).
  - `englessias doctor --check-refs --check-guards` — verifies all local `--ref` paths on disk are still alive and lints `when:`/`not_when:` guards for self-blocks, no-ops, or unguarded short aliases (100% offline).

*(Optional opt-in: `allow_inline_memory` defaults to `false`; enable only if the user explicitly asks for in-chat `remember: X -> Y` / `forget term X` commands.)*
