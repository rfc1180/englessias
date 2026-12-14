---
name: englessias
description: Audit a user's multilingual, mixed-language & voice-dictation term friction across local AI chats, build a tight starter lexicon, wire an offline fail-open pre-prompt hook or rules-md glossary, and measure honest before/after impact.
---

# Agent Setup Playbook (`englessias`)

Use this playbook when a user asks you to audit term friction, set up, or customize `englessias`.

The Go binary (`cmd/englessias`, `internal/*`) is intentionally **generic, zero-dependency, and vendor-agnostic**. Follow the **3-step default path** first (fast, 100% offline, zero API keys, zero bloat). Offer **Optional Add-Ons** only after verification passes.

## Ground Rules
1. **Audit read-only first:** never edit any agent config, hook file, or rules file until the user sees the audit and approves.
2. **Zero secrets or PII in the lexicon:** never add emails, API keys, tokens, passwords, phone numbers, card numbers, tax IDs, or private client identifiers.
3. **Never rewrite the user's prompt:** `englessias` only injects short advisory `additionalContext` (or exports a static `rules-md` glossary for hookless agents).
4. **Always back up before editing:** save a timestamped `.bak` copy of any agent config and preserve all existing hooks untouched.
5. **Verify before wiring:** test **3 positive + 3 everyday negative** prompts with `englessias resolve "..." --explain --no-metrics` BEFORE touching any agent config.
6. **Know the mechanics:** read [`LINGUISTICS.md`](LINGUISTICS.md) if the user asks how stemming, derivational adjectives, mixed-script tokens, spoken acronyms, homonyms (`when`/`not_when`), keyboard layouts, or dictation glues work.

---

## 8-Agent Quick Matrix

Check which agent(s) the user runs before Step 1 and Step 3:

| Agent | Transcript Glob (macOS / Linux) | Transcript Glob (Windows) | Integration Mode | Config / Rules Target |
| --- | --- | --- | --- | --- |
| **Claude Code** | `~/.claude/projects/*/*.jsonl` | `%USERPROFILE%\.claude\projects\*\*.jsonl` | `hook --format wrapped` (`UserPromptSubmit`) | `~/.claude/settings.json` |
| **Codex CLI** | `~/.codex/sessions/*/*/*/*.jsonl` | `%USERPROFILE%\.codex\sessions\*\*\*\*.jsonl` | `hook --format wrapped` (`UserPromptSubmit`) | `~/.codex/hooks.json` |
| **Gemini CLI** | `~/.gemini/tmp/*/chats/session-*.json` | `%USERPROFILE%\.gemini\tmp\*\chats\session-*.json` | `hook --format wrapped` (`BeforeAgent`) | `~/.gemini/settings.json` |
| **Cursor** | *(no plain JSONL transcripts)* | *(no plain JSONL transcripts)* | `export --format rules-md` *(hook does not inject context)* | `.cursor/rules/englessias.mdc` |
| **Windsurf** | *(no plain JSONL transcripts)* | *(no plain JSONL transcripts)* | `export --format rules-md` *(or pre-prompt hook if supported)* | `.windsurfrules` |
| **Cline / Roo Code** | `~/Library/Application Support/Code/User/globalStorage/saoudrizwan.claude-dev/tasks/*/api_conversation_history.json` *(Linux: `~/.config/Code/...`)* | `%APPDATA%\Code\User\globalStorage\saoudrizwan.claude-dev\tasks\*\api_conversation_history.json` | `export --format rules-md` | `.clinerules` |
| **Aider** | `**/.aider.chat.history.md` | `**\.aider.chat.history.md` | `export --format rules-md` | `CONVENTIONS.md` |
| **OpenCode** | `~/.local/share/opencode/storage/session/*/*.json` | `%USERPROFILE%\.local\share\opencode\storage\session\*\*.json` | `export --format rules-md` *(or `AGENTS.md`)* | `AGENTS.md` |

*(For other hook-capable agents, use `englessias hook --format standard|wrapped|antigravity|auto`: `standard` for `{"additionalContext":"..."}`, `wrapped` for `{"hookSpecificOutput":{"hookEventName":"<event>","additionalContext":"..."}}`, `antigravity` for `PreInvocation` `{"injectSteps":[{"systemMessage":{"systemMessage":"..."}}]}`, or `auto` to auto-detect from the payload. `englessias audit` reads `.jsonl`, `.jsonl.gz`, `.jsonl.zst`, `.json`, and `.md` transcripts natively.)*

---

## Default 3-Step Utility Flow

### Step 0 — Ensure Binary Is Available

Check `command -v englessias`. If not installed yet, install the prebuilt binary first (no Go required):

```bash
curl -fsSL https://raw.githubusercontent.com/rfc1180/englessias/main/install.sh | sh
```

Or download a prebuilt archive directly from [GitHub Releases](https://github.com/rfc1180/englessias/releases) (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64`, SHA-256 verified).

If **Go 1.22+** is available, you can also install or build from source:

```bash
go install github.com/rfc1180/englessias/cmd/englessias@latest
# or from a local clone:
make install   # installs to ~/.local/bin/englessias
# or directly: go build -o ./englessias ./cmd/englessias
```

### Step 1 — Audit First (Read-Only)

Locate whichever local transcripts exist from the 8-Agent Matrix (read-only) and run an offline audit (pass multiple `--source` flags if several agents are present):

```bash
englessias audit \
  --source "~/.claude/projects/*/*.jsonl" \
  --limit 80 --save-baseline
# Optional standalone local HTML report (100% offline, 0600 permissions):
englessias audit --source "~/.claude/projects/*/*.jsonl" --all-turns --html
```

Present the result as **two short, plain-language Markdown tables** in the user's language (no raw JSON or engineering jargon like `cross-script`, `targeted-search`, or `telemetry`):
1. **Summary table (4 rows):** chats checked, chats where the agent stumbled on words (`%`), extra time spent searching/clarifying, and extra tokens spent.
2. **Top words table (5–10 rows):** Word | Chats | Stumbles | Extra time.

**If the user asked only for an audit ("don't change any configs yet"), stop here and wait for their go-ahead.**

---

### Step 2 — Propose a Tight Starter Lexicon (15–25 Terms)

From the audit results and the user's active workspace names, draft **15–25 high-signal, strictly non-sensitive entries**.

**4-Rule Lexicon Quality Checklist:**
1. **Only high-friction terms:** project/tool names, acronyms, mixed-language transliterations, and voice-dictation splits that actually cause blind searches. Skip everyday dictionary words.
2. **Short canonical meaning (≤ 12 words):** crisp disambiguation, never paragraphs or instructions.
3. **Guard every homonym & 2–3 letter alias:** always add `when:` and/or `not:` guards for ambiguous short aliases (`док`, `пр`, `редис`, `кэш`, `хед`, `тайп`, `pr`).
4. **Zero secrets or PII:** no emails, keys, tokens, phones, hosts with credentials, or private client IDs.

Show the proposed table (`Term | Aliases | Meaning | Guards`, plus an optional `Ref` column when helpful) and ask for quick approval before modifying any files.

*Optional source-of-truth pointer (`--ref <target>`):* for key project terms with a canonical home, attach a local file or repo directory (`~/docs/runbook.md`, `~/code/billing-api`), a Git/GitHub/GitLab URL (`https://github.com/org/billing-api`, `git@github.com:org/billing-api.git`), or a docs/tracker link (Notion, Linear, Confluence) via `englessias remember "<Term>" "<Meaning>" --aliases "..." --ref "<target>"` (or a `Ref` / `Doc` / `Path` / `File` column in Markdown, TSV, CSV, or JSON imports). Remote URLs/URIs are attached strictly offline (zero network calls; credentialed URLs and secret query params are rejected), while local paths are verified on disk and silently omitted if missing — so the agent immediately knows *where* to look without hunting or chasing a dead path.

---

### Step 3 — Initialize, Verify (`--explain`), Wire Hook or `rules-md`

Once approved:

1. **Initialize config, starter pack, and `history_sources` in one command:**
   ```bash
   englessias init --with-demo \
     --source "~/.claude/projects/*/*.jsonl" \
     --source "~/.codex/sessions/*/*/*/*.jsonl"
   ```

2. **Batch-import approved terms directly via stdin (supports TSV, pipe, Markdown tables, CSV, JSON):**
   ```bash
   englessias import - <<'EOF'
   | Term | Aliases | Meaning | Guards |
   | --- | --- | --- | --- |
   | Staging | стейдж, стейджинг | Pre-production staging environment | |
   | Pull Request | пр, pr, пулреквест | Git pull request / code review branch | when:гит,ветка,мерж,git,branch;not:пиар,реклама |
   EOF
   ```

3. **Verify 3 positive + 3 everyday negative prompts BEFORE touching any agent config:**
   ```bash
   # 3 positive prompts (must fire expected terms cleanly)
   englessias resolve "подними контейнер в докере и проверь пост гре" --explain --no-metrics
   englessias resolve "почисти кэш в редисе и посмотри пше статус" --explain --no-metrics
   englessias resolve "check post gres in kuber netes" --explain --no-metrics

   # 3 everyday negative prompts (must emit 0 hints / show expected rejections)
   englessias resolve "нужен кэш наличкой" --explain --no-metrics
   englessias resolve "нарежь свежий редис в салат" --explain --no-metrics
   englessias resolve "пришли документ по проекту и посмотри логику" --explain --no-metrics
   ```
   Fix any unexpected match or missing guard before proceeding.

4. **Wire integration (hook-capable vs hookless):**
   - **Hook-capable agents** — create a timestamped `.bak` backup first and merge cleanly into existing hooks without removing anything:
     - **Claude Code (`~/.claude/settings.json`)** — `hooks.UserPromptSubmit`:
       ```json
       {
         "hooks": {
           "UserPromptSubmit": [
             {
               "hooks": [
                 {
                   "type": "command",
                   "command": "/full/path/to/englessias hook --format wrapped",
                   "timeout": 3
                 }
               ]
             }
           ]
         }
       }
       ```
     - **Codex CLI (`~/.codex/hooks.json`)** — `hooks.UserPromptSubmit` (same wrapped command block as above).
     - **Gemini CLI (`~/.gemini/settings.json`)** — `hooks.BeforeAgent`:
       ```json
       {
         "hooks": {
           "BeforeAgent": [
             {
               "hooks": [
                 {
                   "type": "command",
                   "command": "/full/path/to/englessias hook --format wrapped",
                   "timeout": 3
                 }
               ]
             }
           ]
         }
       }
       ```
     - **Standard JSON-hook agents** — use `/full/path/to/englessias hook --format standard` (`{"additionalContext": "..."}`).
   - **Hookless agents (Cursor, Windsurf, Cline/Roo Code, Aider, OpenCode):** export a compact Markdown glossary directly into the agent's rules file:
     ```bash
     englessias export --format rules-md --out .cursor/rules/englessias.mdc
     # or: .windsurfrules / .clinerules / CONVENTIONS.md / AGENTS.md / CLAUDE.md
     ```

5. **Run final stateless smoke tests** (omit `session_id` on one-shot hook tests so repeated runs are not session-deduplicated):
   ```bash
   englessias doctor
   printf '{"prompt":"подними контейнер в докере"}' | englessias hook --format wrapped
   ```

6. **Close cleanly:** tell the user the integration is active offline (~1–5 ms, 0 cloud calls) and that after a week (`>= 10` new chats) they can measure real per-chat results (or generate a share-ready offline HTML/Markdown card) with:
   ```bash
   englessias impact --days 7 --html
   ```

---

## Optional Add-Ons (Offer Only After Step 3 Works)

Mention these briefly at the end as optional extras — never force them into initial setup:

1. **Dictation vocabularies & launcher exports (Wispr Flow, Superwhisper, Spokenly, MacWhisper, Raycast Snippets/Quicklinks, macOS Text Replacements / Spotlight):** inspect existing local STT dictionaries or OS text replacements read-only to extract clean, non-sensitive pairs (always stripping secrets, emails, and private identifiers before importing), and reverse-export your canonical terms anytime via `englessias export --format vocab-txt --out vocab.txt` (paste straight into Wispr Flow, Superwhisper, Spokenly, or MacWhisper custom vocabularies, or export `tsv`/`json` to seed Raycast Snippets/Quicklinks and macOS Text Replacements / Spotlight workflows safely).
2. **Opt-in inline chat memory:** `allow_inline_memory` defaults to `false`. If the user wants start-of-line chat commands (`remember: X -> Y`, `запомни: X — Y`, `forget term X`), enable `allow_inline_memory: true` in `~/.englessias/config.json`.
3. **Standalone local HTML reports:** `englessias audit --all-turns --html` and `englessias impact --days 7 --html` write self-contained offline HTML cards (`0600` permissions, pure stats, zero prompts or personal words; add `--markdown` for GitHub-flavored Markdown).
