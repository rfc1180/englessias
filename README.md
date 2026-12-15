**English** · [Русский](README.ru.md) · [Скачать словарь](https://github.com/rfc1180/englessias/releases/download/v0.5.1/ru-it.tsv) · [Demo](https://rfc1180.github.io/englessias/) · [Download](https://github.com/rfc1180/englessias/releases/latest)

# englessias — an offline project glossary for Claude Code and Codex CLI

Voice dictation writes **post hog**. You mean **PostHog**. Your coding agent needs the right name and the right docs.

Add a term once. When a typed or dictated phrase matches, englessias can give the agent a short hint with a file, folder or URL. Your original prompt stays intact. Matching runs locally with no API key.

| You type or dictate | The agent gets |
| --- | --- |
| `check the post hog events` | PostHog and [its docs](https://posthog.com/docs) |
| `события в постхоге` | The same hint from an inflected Russian spelling |
| `post hoc analysis` | No hint |

**Инглесиас — словарь проектов для Claude Code и Codex CLI.** Диктовка «кэш в редисе» даёт агенту ссылку на Redis. На «салат с редисом» словарь молчит. [Русский словарь программиста](README.ru.md#русский-словарь-программиста-для-диктовки) содержит 40 названий и 91 вариант написания.

Use the [custom vocabulary](https://github.com/rfc1180/englessias/releases/download/v0.5.1/vocab.txt) in a dictation app that accepts word lists. For AI coding agents, download the [Markdown reference](https://github.com/rfc1180/englessias/releases/download/v0.5.1/glossary.md) or test the [Russian dictionary](https://github.com/rfc1180/englessias/releases/download/v0.5.1/ru-it.tsv) with [70 examples](https://github.com/rfc1180/englessias/releases/download/v0.5.1/checks.txt) using `englessias verify checks.txt --lexicon ru-it.tsv`.

## Try one term without sharing chat history

[Download a binary](https://github.com/rfc1180/englessias/releases/latest) for macOS, Linux or Windows. To install from source with Go 1.22 or later, run this command.

```sh
go install github.com/rfc1180/englessias/cmd/englessias@v0.5.1
```

With `englessias` on your PATH, run this on macOS or Linux. It removes the temporary glossary on exit and leaves your agent settings untouched.

```sh
(
  set -eu
  demo_dir=$(mktemp -d)
  trap 'rm -rf -- "$demo_dir"' EXIT
  export ENGLESSIAS_HOME="$demo_dir"
  englessias init
  englessias remember PostHog --ref https://posthog.com/docs "Product analytics"
  englessias resolve "check the post hog events" --no-metrics
  englessias resolve "события в постхоге" --no-metrics
  englessias resolve "post hoc analysis" --no-metrics
)
```

The first two prompts return PostHog and its documentation link. The third returns zero hints. [See all ten test phrases](https://github.com/rfc1180/englessias/blob/v0.5.1/.github/check-glossary.sh).

## Connect your agent

Follow the [Claude Code and Codex CLI setup guide](docs/project-glossary.md#connect-a-local-agent) to preview the hook, add a `UserPromptSubmit` handler and check delivery. Codex requires a hook review. The [BlueFin example](docs/project-glossary.md#keep-a-project-name-out-of-ordinary-conversation) shows how to suppress a false match.

To let an agent run the example for you, add the [quick skill](skills/englessias-project-glossary/SKILL.md) to the current project. Install the CLI separately.

```sh
gh skill install rfc1180/englessias englessias-project-glossary --agent codex --scope project
```

For Claude Code, replace `codex` with `claude-code`. For GitHub Copilot, use `github-copilot`. If your GitHub CLI lacks `gh skill`, run `npx skills add rfc1180/englessias --skill englessias-project-glossary --project -a codex claude-code`.

Ask the agent to test “check the post hog events” and “post hoc analysis” in a temporary glossary without reading any chats.

## Use your own vocabulary

Give `remember` an existing file with `--ref` and optional nicknames with `--aliases`. Test a match and a similar phrase that should stay silent. Built-in matching focuses on English and Russian. Supply explicit aliases for other languages.

The optional [full audit guide](skills/englessias/SKILL.md) finds recurring terms in selected chats. Configure transcript sources only when you want an audit. Use `englessias doctor` to check that they match real files. Zero chats scanned means there is no evidence to assess.

```sh
gh skill install rfc1180/englessias englessias --agent codex --scope project
```

## How the glossary matches your words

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

[LINGUISTICS.md](LINGUISTICS.md)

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

## How often do agents look up terms?

In an observational audit of 12,467 turns across five coding agents, the author classified **2,182 turns (17.5%)** as involving a search for a term. This was measured before adding the glossary. The share of those searches englessias can prevent still needs to be measured.

<p align="center">
  <img src="https://raw.githubusercontent.com/rfc1180/englessias/v0.5.0/assets/benchmark.png" alt="Real-world 5-agent audit across 1,259 full interactive sessions (12,467 turns): 67.0% chats affected, 17.5% of turns, ~51–59 h extra time with turn tail (18.5 h strict term search), ~11% total budget with cache snowball (3.5% / 281.8M tok pure search), 0.6% OS dictation rules hit" width="100%" />
</p>

The following chart compares observed medians for turns with and without term searches.

<p align="center">
  <img src="https://raw.githubusercontent.com/rfc1180/englessias/v0.5.0/assets/turn-anatomy.png" alt="Anatomy of one turn (median across 1,259 full chats): missed turn 43.7 s (18 model steps, 24 tool calls) vs clean turn 12.6 s (5 model steps, 6 tool calls); englessias overhead <2 ms lookup (~12 ms CLI) and ~30-60 tok" width="100%" />
</p>

<details>
<summary><strong>Full numbers &amp; methodology (Scope → Totals → Breakdown)</strong></summary>

**1. Scope &amp; corpus**
- **5-month corpus:** `1,259` full interactive sessions across **5 AI coding agents** (`12,467` turns, 100% full logs with token telemetry; `336` literal dictation replacement rules active in the OS voice tool).
- Term hunting triggered in **67.0% of chats** (`844 / 1,259`) — **17.5% of all prompts** (`2,182 / 12,467`).
- Subagents, cron jobs, web searches, and routine code `grep` are strictly excluded.

**2. Observed costs across all 1,259 sessions**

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

<details>
<summary><strong>Advanced options — not needed to start</strong></summary>

- **Multi-wave full-corpus discovery & incremental scans (`--full`, `--uncovered`, `--control-cues`, `--sample-utterances`, `scan`):** run `englessias audit --full --uncovered --all-turns --control-cues --sample-utterances 300 --json` to uncover residual terms, acronyms, phrases, short utterances, behavioral control cues (with verbatim boilerplate-line suppression), user corrections, and recurring search targets (flagging entries missing `--ref`) across your full history; run `englessias scan --uncovered` (add `--advance` to save `scan_state.json`) for fast incremental updates on new chats only.
- **Stateless regression gate (`verify`):** check exact/negative/forbidden prompt expectations against your lexicon (`englessias verify tests.tsv`) without mutating metrics or session state.
- **Typed entries (`--kind term|phrase|ref`):** classify entries in `remember` / `import` / `export` so `vocab-txt` stays crisp for dictation tools while `rules-md` keeps full guidance.
- **Bulk `import` (files or stdin):** `englessias import lexicon.tsv` (accepts JSON, CSV, TSV, or Markdown tables) or `englessias import - < glossary.md` (UTF-8 from stdin).
- **Match trace debugger (`--explain`):** `englessias resolve "<prompt>" --explain --no-metrics` (or `--json --explain`) prints exact accepted forms, confidence, and why blocked candidates were rejected (`not_when:<kw>`, `missing_when`).
- **Standalone local HTML report & redacted Markdown:** `englessias audit --all-turns --html` writes a self-contained offline HTML report (`0600 (Unix)` permissions; add `--redact` before sharing); `englessias audit --markdown --redact` prints a shareable Markdown report with hashed session IDs and no prompt previews.
- **Environment, `--ref`, guard & hygiene diagnostics (`doctor`, `impact`):** `englessias doctor --check-refs --check-guards` (or `--json`) verifies runtime, config/lexicon integrity, local `--ref` paths on disk, `when:`/`not_when:` guard footguns (self-triggers, self-blocks, unguarded short aliases), `history_sources` globs, and `zstd`; `englessias impact` also surfaces noisy and stale lexicon entries from observed hook telemetry.
- **Inline memory (opt-in only):** `allow_inline_memory` defaults to `false`. When enabled, start-of-line commands (`remember: X -> Y`, `запомни: X — Y`, `forget term X`) update your lexicon; include `"don't remember"` / `"no lexicon"` / `"не запоминай"` in any prompt to bypass completely.
- **Generic pre-prompt hook:** `englessias hook --format standard|wrapped|antigravity|auto` runs a fail-open stdin/stdout JSON hook (agent setup matrix in [`SKILL.md`](skills/englessias/SKILL.md)).

</details>

## Privacy

The glossary runs locally. A connected agent may send the hint, including the definition and file reference, to its model. Keep secrets out of the glossary. Chat sources are empty by default. The hook returns `{}` on errors and unmatched prompts.

[Security](SECURITY.md) · [Contributing](CONTRIBUTING.md) · [Changelog](CHANGELOG.md) · [MIT](LICENSE)

<p align="center">
  <a href="https://github.com/rfc1180/englessias/actions/workflows/ci.yml"><img src="https://github.com/rfc1180/englessias/actions/workflows/ci.yml/badge.svg" alt="CI" /></a>
  <a href="https://github.com/rfc1180/englessias/releases"><img src="https://img.shields.io/github/v/release/rfc1180/englessias?color=00C48C" alt="Release" /></a>
  <img src="https://img.shields.io/badge/Go-1.22%2B%20%7C%20zero%20deps-00ADD8" alt="Go 1.22+ | zero deps" />
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-MIT-blue" alt="MIT License" /></a>
</p>
