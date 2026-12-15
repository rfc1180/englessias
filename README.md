<p align="center">
  <img src="assets/logo.svg" alt="englessias logo" width="72" />
</p>

<h1 align="center">englessias</h1>

<p align="center"><strong>Offline pre-prompt term layer &amp; portable project glossary for AI agents and voice dictation — zero prompt rewrites, zero API calls.</strong></p>

<p align="center">
  <a href="https://github.com/rfc1180/englessias/actions/workflows/ci.yml"><img src="https://github.com/rfc1180/englessias/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/rfc1180/englessias/releases"><img src="https://img.shields.io/github/v/release/rfc1180/englessias?color=00C48C" alt="Release" /></a>
  <img src="https://img.shields.io/badge/Go-1.22%2B%20%7C%20zero%20deps-00ADD8" alt="Go 1.22+ | zero deps" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License" /></a>
</p>

<p align="center">
  <em>English</em> · <a href="README.ru.md">Русский</a> · <a href="LINGUISTICS.md">Linguistics Spec</a> · <a href="SKILL.md">Agent Playbook (<code>SKILL.md</code>)</a>
</p>

<p align="center">
  <img src="assets/cover.png" alt="ENG direct path vs ES/RU/JA + ENG untangled via englessias" width="100%" />
</p>

Native English users have one language for everything — prompts, apps, models, docs, and code. Everyone else thinks and dictates in their own language while the tools, services, and repos around them are in English.

Your AI agent will almost always figure it out eventually — but the cost hides inside the turn: extra disk searches, 2–3× more steps, and 20–40 seconds lost on almost every sixth prompt.

**`englessias`** quietly slips a tiny pre-prompt cheat sheet to the agent in **`<3 ms` lookup (`~12–20 ms` cold CLI with cached index, even on 500+ terms)** before the model starts: which term you meant, what it maps to, and where to look (a local file, project path, or URL via `--ref`). It **never rewrites your prompt**, adds ~30–60 tokens only when needed, and stays completely silent (`0` tokens) on clean prompts. Single static zero-dependency Go binary — no Python runtime, no API keys, no background daemon. See [`LINGUISTICS.md`](LINGUISTICS.md) for full linguistic details.

---

## What `englessias` catches

| What you type or dictate | Without `englessias` (from real chats) | With `englessias` (offline, 0 API calls) |
| --- | --- | --- |
| `к дипсику` *(2 words, inflected translit)* | **12 steps, 10 actions, 5 searches** just to figure out the word | Adds `DeepSeek` + where to look (`--ref`) |
| `в хроме` *(translit for `Chrome`)* | **84%** trigger disk search, **2× steps**, **3× actions** | Adds `Chrome` before the turn starts |
| `Spoken ли` *(voice dictation split of `Spokenly`)* | **23 searches, ~7 minutes** wasted hunting the repo | Resolves `Spokenly` in `<2 ms` |
| `посмотри пше статус` *(typed `git` on wrong layout)* | Trips over `пше` or asks what you meant | Adds `Git` (`пше` → `git`) |
| `почисти кэш в редисе` vs `нужен кэш наличкой` *(context homonym)* | Fires `Cache` on everyday cash or misses `редисе` | Adds `Cache` + `Redis` for dev; silent (**0 tok**) on cash |
| Clean everyday prompt (no project terms) | — | Completely silent (**0 tok**) |

> *Rows 4–6 work out of the box with `englessias init --with-demo` (built-in EN + RU starter pack). Rows 1–3 are real cases from 5 months of logs (also: `Gemini` vs `гемини` jumped disk search from **37% → 56%**). Add your own tools, internal projects, and file pointers in one command: `englessias remember DeepSeek --aliases "дипсик,дипсика,дипсику" --ref "docs/deepseek.md" "DeepSeek API gateway"`. Works for any language via `remember` / `import` (see [`LINGUISTICS.md`](LINGUISTICS.md)).*

**What your agent actually sees:**

```text
User prompt (untouched): подключи к дипсику и поправь кэш в редисе
[englessias] (~46 tok, <2 ms lookup):
- DeepSeek — DeepSeek API gateway [docs/deepseek.md]
- Cache — Application / HTTP / Redis cache layer
- Redis — In-memory key-value store and cache
```

---

## Why we built this

How often term-lookup friction happens across **5 AI coding agents** (`1,259` full interactive sessions, `12,467` turns, zero pre-prompt lexicon):

<p align="center">
  <img src="assets/benchmark.png" alt="Real-world 5-agent audit across 1,259 full interactive sessions (12,467 turns): 67.0% chats affected, 17.5% of turns, ~51–59 h extra time with turn tail (18.5 h strict term search), ~11% total budget with cache snowball (3.5% / 281.8M tok pure search), 0.6% OS dictation rules hit" width="100%" />
</p>

What one misunderstood term costs inside a single turn (median across those `1,259` full interactive chats):

<p align="center">
  <img src="assets/turn-anatomy.png" alt="Anatomy of one turn (median across 1,259 full chats): missed turn 43.7 s (18 model steps, 24 tool calls) vs clean turn 12.6 s (5 model steps, 6 tool calls); englessias overhead <2 ms lookup (~12 ms CLI) and ~30-60 tok" width="100%" />
</p>

> *Why built-in OS dictation dictionaries don't solve this:* 336 literal replacement rules fired in only **0.6%** of real mixed-language dictations (`1 / 164`) because literal matching breaks on inflections, stems, and speech-to-text drift.

<details>
<summary><strong>Full numbers &amp; methodology (Scope → Totals → Breakdown)</strong></summary>

**1. Scope &amp; corpus**
- **5-month corpus:** `1,259` full interactive sessions across **5 AI coding agents** (`12,467` turns, 100% full logs with token telemetry; `336` literal dictation replacement rules active in the OS voice tool).
- Term hunting triggered in **67.0% of chats** (`844 / 1,259`) — **17.5% of all prompts** (`2,182 / 12,467`).
- Subagents, cron jobs, web searches, and routine code `grep` are strictly excluded.

**2. Totals lost across all 1,259 sessions**

| Resource | Strictly on term-hunting steps | Including full turn / cache tail |
| --- | ---: | ---: |
| **Active agent time** *(5 months)* | **18.5 h** (**2.2%** of active time) | **~51–59 h** (**6.2–7.1%**) |
| **Tokens / spend** *(of 7.94B total)* | **281.8M** (**3.5%**) | **~11%** *(with context snowballing)* |
| **Local disk searches** | **15.4%** of `grep` · **13.9%** of `find/ls` | — |

**3. Missed turn vs clean turn (observational medians)**

| Metric *(median, missed vs clean tool-using turns)* | Missed vs Clean | `englessias` overhead |
| --- | ---: | ---: |
| **Model steps per turn** | **18 vs 5** (**3.6×**) | Advisory hints only (no extra loops) |
| **Tool calls per turn** | **24 vs 6** (**4.0×**) | Offline check before turn starts |
| **Wait before productive work** | **43.7 s vs 12.6 s** (**+31 s**) | **`<2 ms` lookup (`~12 ms` CLI)** |
| **Literal dictation rules** *(336 rules)* | **0.6%** hit (`1 / 164`) | **~30–60 tok** hint (`0` on clean turns) |

Run `englessias audit --all-turns --html` on your own history to measure your own corpus.

</details>

---

## Why literal dictionaries fail — and what `englessias` actually catches

Built-in dictation replacements look for exact matches and break on the very first inflection, typo, or speech split (hence the **0.6%** hit rate). Offline in `<3 ms` lookup, `englessias` covers 7 linguistic friction layers plus `--ref` pointers and secret protection:

| Layer / capability | How you actually type or dictate | What `englessias` does |
| --- | --- | --- |
| **Inflections, verbs & slang** | `гитом`, `докером`, `задеплоил`, `гитхабовских`, `репа`, `прод`, `локалка` | Strips endings strictly from the end without breaking everyday words |
| **Mixed-script & translit** | `PRы` / `PRов`, `JSом` / `джиэсом`, `кэш ↔ Cache`, `хром ↔ Chrome` | Links Latin and native scripts phonetically (`cloud` ≠ `Claude`) |
| **Voice dictation splits & glues** | `Spoken ли`, `пост гре`, `вдокер` | Rejoins split terms and detaches glued prepositions |
| **Spoken English acronyms** | `эс кью эль`, `си эл ай`, `эс эс эйч` | Rebuilds `SQL`, `CLI`, `SSH` straight from voice transcripts |
| **Wrong keyboard layout (incl. punctuation)** | `пше`, `л8ы`, `{hjv` | Maps layout before tokenization (`git`, `k8s`, `хром`) |
| **Context-aware homonyms** | `кэш в редисе` vs `кэш наличкой`; `PR` in Git vs PR/marketing | Fires only in matching context; stays silent (`0` tok) on everyday speech |
| **Typos & spelling variants** | `кубернетси`, `постгрсе`, `веб-хук` / `веб хук` / `вебхук`, `ё`/`е` | Catches 1–2 typos on 5+ char words and any hyphen/space variant while shielding common verbs and file paths |
| **Where to look (`--ref`)** | Any project or internal term (`--ref docs/deepseek.md`) | Attaches the file path, folder, or URL so the agent jumps straight there |
| **Secret protection & opt-out** | API keys, tokens, passwords, emails, phones, `"don't remember"` | Drops secrets before saving; disables the lexicon for the turn on command |

> Full algorithm details and custom language packs are in [`LINGUISTICS.md`](LINGUISTICS.md). Want to see how many of these hit your own chats — without changing anything yet?

---

## Check your own chats in 1 prompt (Read-only, ~1 min)

Paste this into **Claude Code**, **Codex CLI**, **Gemini CLI**, or any AI coding agent — read-only first, zero config edits:

```text
Install englessias (https://github.com/rfc1180/englessias — prebuilt release or build from source),
read SKILL.md, run `englessias audit --all-turns --html` on my recent chats,
and show me a short table of which words trip you up most — don't change any configs yet.
```

`--html` writes a pure static offline HTML report (`0600` permissions) on your machine — zero prompts or secrets exposed. A week later (≥ 10 new chats), `englessias impact --days 7` (or `--html` / `--markdown`) shows your observed hook telemetry alongside a non-overlapping, per-chat normalized **Before / After** table *(sample format)*:

| Metric *(Sample output)* | Before | After | Change |
| --- | ---: | ---: | ---: |
| Chats with word stumbles | 22% | **7%** | **-15 pp** |
| Median wait / chat | 34 s | **8 s** | **-26 s** |
| Median lookup latency | — | **`<2 ms`** | offline (`~12 ms` CLI) |
| Avg hint size | — | **~45 tok** | `0` on clean turns |

---

## Install & Quickstart

### Prebuilt binaries (no Go required)

```bash
curl -fsSL https://raw.githubusercontent.com/rfc1180/englessias/main/install.sh | sh
```

Or download an archive directly from [**GitHub Releases**](https://github.com/rfc1180/englessias/releases) (`darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`, `windows/amd64`, SHA-256 verified).

Have **Go 1.22+**? You can also install from source (zero external dependencies):

```bash
go install github.com/rfc1180/englessias/cmd/englessias@latest
# or from a local clone: make install
```

### 3-command quickstart

```bash
# 1. Initialize starter lexicon and register your transcript paths
#    Antigravity: "~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl"
#    Claude Code: "~/.claude/projects/*/*.jsonl"
#    Codex CLI:   "~/.codex/sessions/*/*/*/*.jsonl"
#    Gemini CLI:  "~/.gemini/tmp/*/chats/session-*.json"
englessias init --with-demo --source "~/.claude/projects/*/*.jsonl"

# 2. Measure your real baseline friction across agents (read-only; add --html for a local HTML report)
englessias audit --all-turns --limit 160 --top 25 --save-baseline

# 3. A week later (>= 10 new chats), check observed stats (per-agent + exact match triggers) and before/after delta
englessias impact --days 7 --html
```

---

## One glossary — for agents, dictation, and transcription

As you audit chats and add your own projects and domain terms (`englessias remember`), `englessias` builds one clean local glossary you own — ready to export anywhere in a single command:

- **Voice dictation, launchers & transcription (`--format vocab-txt`):** feed your project names and domain terms into Wispr Flow, Superwhisper, Whisper / MacWhisper, Raycast / Spotlight, or meeting transcribers so speech-to-text and quick search get them right from the start. Tag entries with `--kind term|phrase|ref` so `vocab-txt` stays focused on clean vocabulary words without conversational phrases.
- **Hookless AI agents & prompts (`--format rules-md`):** drop a ready-made Markdown glossary into Cursor (`.cursor/rules/`), Windsurf, Cline, Aider, or `AGENTS.md`.
- **Open backup & sync (`--format tsv` / `json`):** lossless portable dictionary (with `when:`/`not:` context guards), zero vendor lock-in.

```bash
englessias export --format vocab-txt --out vocab.txt              # Wispr Flow, Superwhisper, Whisper / MacWhisper
englessias export --format rules-md --out .cursor/rules/terms.mdc # Cursor, Windsurf, Cline, Aider, AGENTS.md
englessias export --format tsv --out lexicon.tsv                  # lossless backup / sync (or --format json)
```

---

## How it compares

| Approach | Rewrites prompt? | Handles inflections / layout / dictation? | Token cost | Latency |
| --- | --- | --- | --- | --- |
| **Do nothing** | No | No — main agent burns tool calls guessing | High (wasted search turns) | 10–60 s per miss |
| **Full prompt translator** | Yes (loses nuance & tone) | Partially (misses personal terms & layouts) | High (full prompt round-trip) | 500–2,000 ms |
| **Cloud memory (RAG / mem0)** | No | No (semantic recall, not morphology or layout) | Medium–High (200–1,000+ tok) | 200–800 ms |
| **`englessias`** | **No** (advisory hint only) | **Yes** (offline, cached binary index) | **~30–60 tok** when needed (`0` otherwise) | **`<3 ms` lookup / `~12–20 ms` CLI** |

---

<details>
<summary><strong>Advanced options — not needed to start</strong></summary>

- **Multi-wave full-corpus discovery & incremental scans (`--full`, `--uncovered`, `--control-cues`, `--sample-utterances`, `scan`):** run `englessias audit --full --uncovered --all-turns --control-cues --sample-utterances 300 --json` to uncover residual terms, acronyms, phrases, short utterances, behavioral control cues (with verbatim boilerplate-line suppression), user corrections, and recurring search targets (flagging entries missing `--ref`) across your full history; run `englessias scan --uncovered` (add `--advance` to save `scan_state.json`) for fast incremental updates on new chats only.
- **Stateless regression gate (`verify`):** check exact/negative/forbidden prompt expectations against your lexicon (`englessias verify tests.tsv`) without mutating metrics or session state.
- **Typed entries (`--kind term|phrase|ref`):** classify entries in `remember` / `import` / `export` so `vocab-txt` stays crisp for dictation tools while `rules-md` keeps full guidance.
- **Bulk `import` (files or stdin):** `englessias import lexicon.tsv` (accepts JSON, CSV, TSV, or Markdown tables) or `englessias import - < glossary.md` (UTF-8 from stdin).
- **Match trace debugger (`--explain`):** `englessias resolve "<prompt>" --explain --no-metrics` (or `--json --explain`) prints exact accepted forms, confidence, and why blocked candidates were rejected (`not_when:<kw>`, `missing_when`).
- **Standalone local HTML report & redacted Markdown:** `englessias audit --all-turns --html` writes a self-contained offline HTML report (`0600` permissions; add `--redact` before sharing); `englessias audit --markdown --redact` prints a shareable Markdown report with hashed session IDs and zero prompt previews.
- **Environment, `--ref`, guard & hygiene diagnostics (`doctor`, `impact`):** `englessias doctor --check-refs --check-guards` (or `--json`) verifies runtime, config/lexicon integrity, local `--ref` paths on disk, `when:`/`not_when:` guard footguns (self-triggers, self-blocks, unguarded short aliases), `history_sources` globs, and `zstd`; `englessias impact` also surfaces noisy and stale lexicon entries from observed hook telemetry.
- **Inline memory (opt-in only):** `allow_inline_memory` defaults to `false`. When enabled, start-of-line commands (`remember: X -> Y`, `запомни: X — Y`, `forget term X`) update your lexicon; include `"don't remember"` / `"no lexicon"` / `"не запоминай"` in any prompt to bypass completely.
- **Generic pre-prompt hook:** `englessias hook --format standard|wrapped|antigravity|auto` runs a fail-open stdin/stdout JSON hook (agent setup matrix in [`SKILL.md`](SKILL.md)).

</details>

---

## Privacy & License

100% offline by design (zero network calls, `history_sources: []` by default), never scans `$HOME` without explicit sources, never logs raw prompt text to `metrics.jsonl`, enforces strict `0600` file permissions, and fails open (`exit 0` with `{}`) on any error. See [`SECURITY.md`](SECURITY.md), [`CONTRIBUTING.md`](CONTRIBUTING.md), and [`CHANGELOG.md`](CHANGELOG.md).

Licensed under the [**MIT License**](LICENSE).
