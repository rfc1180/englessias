**English** · [Русский](README.ru.md) · [Russian IT dictionary](https://github.com/rfc1180/englessias/releases/download/v0.8.0/ru-it.tsv) · [Demo](https://rfc1180.github.io/englessias/) · [Download](https://github.com/rfc1180/englessias/releases/latest)

# englessias — give Claude Code and Codex CLI the right file on the first prompt

Do you keep pasting the same path into every new chat? Your team calls it “the PostHog spec”. The file is named `docs/events.md`. Save that connection once and [enable the hook](#connect-your-agent). In a new chat, your agent gets the path when you mention PostHog.

englessias is an offline project glossary for Claude Code and Codex CLI. A [local hook](docs/project-glossary.md#connect-a-local-agent) matches nicknames, project aliases and voice dictation errors. It sends the agent a definition and the file path or link you saved for that name. Your original words stay intact.

Start with a single name. No chat history is required. If you already have a collection of examples, you can [build a glossary from selected conversations](#can-your-agent-choose-the-right-first-step).

[Try it without chat history](#try-a-file-and-a-repository-without-sharing-chat-history) · [Compare 120 prompts](.github/benchmarks/README.md) · [Check the token counts](#measure-glossary-text)

| First prompt in a new chat | Hint with the sample glossary below |
| --- | --- |
| `check the post hog events` | PostHog → `docs/events.md` |
| `open the englessias repo` | englessias → [rfc1180/englessias](https://github.com/rfc1180/englessias) |
| `события в постхоге` (Russian for “events in PostHog”) | PostHog → `docs/events.md` |
| `post hoc analysis` | No hint |

## When is a glossary worth the setup?

Use the glossary when you already know the file but people refer to it by different names. The agent gets project context on demand. For instance, the Russian phrase “в докере” can match Docker. A few fixed paths may fit in `AGENTS.md` or `CLAUDE.md`. For an unknown function in a large repository, start with code search. For voice dictation, the hook works on the transcript and leaves the audio to your dictation app.

In a [120-prompt comparison](.github/benchmarks/README.md), englessias returned the correct link for **35 of 40 Russian variants**. Literal lookup with the same list of aliases and exclusions found **7 of 40**. Both found all 40 exact names. On 40 unrelated prompts, englessias gave **10 unwanted hints** and the alias lookup gave 9. All ten were on ambiguous words. A [question about bitter radishes in Russian](.github/benchmarks/holdout.tsv#L86) triggered Redis. The prompts were synthetic. The test measures link selection without running a model.

[Inspect the prompts](.github/benchmarks/holdout.tsv) · [Read the results as JSON](.github/benchmarks/results.json) · [Reproduce the comparison](.github/benchmarks/README.md#reproduce-from-the-repository-root)

## How much context does one name need?

If your project instructions include a whole glossary, you can save tokens by sending just the matching entries. With the [40-term dictionary](https://github.com/rfc1180/englessias/releases/download/v0.8.0/ru-it.tsv), the full Markdown export took **1,802 tokens**. For `события в постхоге` the hook added **34 tokens** with the PostHog documentation link. Repeating it in the same session added zero. A new session got the link again.

In a separate check of [70 test prompts](https://github.com/rfc1180/englessias/releases/download/v0.8.0/checks.txt), each in a fresh session, all 28 prompts that needed a hint got the expected link (32–45 tokens). The remaining 42 got no hint. [Reproduce the counts](#measure-glossary-text). We counted only the text added by the glossary. Total token usage, cost and response time depend on the agent and the task.

## How do I keep tool names in English during Russian dictation?

[Choose a dictionary for Wispr Flow, OpenWhispr, TypeWhisper or VoiceInk](https://github.com/rfc1180/englessias/releases/tag/dictation-1). The [plain text list](https://github.com/rfc1180/englessias/releases/download/v0.8.0/vocab.txt) contains 40 developer terms. You can use it without installing englessias.

If you dictate in Claude Code through VoiceMode, these [optional rules](https://github.com/rfc1180/englessias/releases/download/dictation-1/voicemode-ru-corrections.txt) can correct 39 Russian spellings. Review them before use, especially if you dictate code or file paths.

To give the agent a file path, you can leave the transcript as it is. Save a name and path together as shown below. The [Markdown reference](https://github.com/rfc1180/englessias/releases/download/v0.8.0/glossary.md) includes aliases and exceptions.

## Try a file and a repository without sharing chat history

[Download a binary](https://github.com/rfc1180/englessias/releases/latest) for macOS, Linux or Windows. To install from source with Go 1.22 or later, run this command.

```sh
go install github.com/rfc1180/englessias/cmd/englessias@v0.8.0
```

Run this on macOS or Linux. It creates a temporary file and glossary, removes both on exit and leaves agent settings alone.

```sh
(
  set -eu
  demo_dir=$(mktemp -d)
  trap 'rm -rf -- "$demo_dir"' EXIT
  cd "$demo_dir"
  export ENGLESSIAS_HOME="$demo_dir/profile"
  mkdir docs
  printf '%s\n' 'Events: signup, login' > docs/events.md
  englessias init
  englessias remember englessias --aliases инглесиас --ref https://github.com/rfc1180/englessias "Project glossary"
  englessias remember PostHog --ref docs/events.md "Product analytics"
  englessias resolve "open the englessias repo" --no-metrics
  englessias resolve "события в постхоге" --no-metrics
  englessias resolve "check the post hog events" --no-metrics
  englessias resolve "post hoc analysis" --no-metrics
)
```

The first lookup returns the repository URL. The next two return the file path, and the last one returns no hint. This checks the local glossary before you connect an agent.

## Connect your agent

**Claude Code (plugin — no manual `settings.json` edit):** once the `englessias` binary is installed (`install.sh`, `go install`, or a release archive), install the hook plugin from this repository's marketplace:

```sh
claude plugin marketplace add rfc1180/englessias
claude plugin install englessias-hook@englessias
```

Want a skill-only glossary with **no hooks and no CLI binary**? Install `project-glossary@englessias` instead.

**Manual setup (Claude Code and Codex CLI):** follow the [setup guide](docs/project-glossary.md#connect-a-local-agent) to preview the hook, register a `UserPromptSubmit` handler (`~/.claude/settings.json` or `~/.codex/hooks.json`), and check delivery. Codex requires a hook review. The [BlueFin example](docs/project-glossary.md#keep-a-project-name-out-of-ordinary-conversation) shows how to suppress a false match.

To let an agent run the example for you, add the [quick skill](skills/englessias-project-glossary/SKILL.md) to the current project. Install the CLI separately.

```sh
gh skill install rfc1180/englessias englessias-project-glossary --agent codex --scope project
```

For Claude Code, replace `codex` with `claude-code`. For GitHub Copilot, use `github-copilot`. If your GitHub CLI lacks `gh skill`, run `npx skills add rfc1180/englessias --skill englessias-project-glossary --project -a codex claude-code`.

Ask the agent to test “check the post hog events” and “post hoc analysis” in a temporary glossary without reading any chats.

## Build a project glossary straight from source code (`englessias map`)

Need a starter glossary for a repository with zero chat history? `englessias map` scans a local codebase offline in milliseconds (Go, Python, TypeScript/JS, Rust, Swift, Makefile, `package.json`, Markdown guides), skips tests/build artifacts/sensitive files, splits `camelCase`/`snake_case` names into natural aliases, and writes a portable `project-glossary.tsv`:

```sh
# Generate a portable project-glossary.tsv (compatible with the Project Glossary plugin)
englessias map --dir . --out project-glossary.tsv

# Verify every relative path stays inside the repo and still exists (great for CI)
englessias map --dir . --check project-glossary.tsv

# Or import mapped modules and symbols directly into your local hook profile
englessias map --dir . --import

# Map explicit local skill, CLI script, or git project folders (never auto-scans $HOME)
englessias map --skills-dir ./skills --bin-dir ./bin --projects-dir ./repos --out workspace-glossary.tsv
```

## Manage hook settings and robot prompt filters (`englessias config`)

Skip scheduled robot or template prompts in both hooks and audits, or tune hint limits from the CLI:

```sh
englessias config show
englessias config skip-prefix add "Weekly digest:" "Automated check:"
englessias config set --max-hints 3 --max-chars 850
englessias impact --metrics-only   # instant hook telemetry without scanning transcripts
```

## Use your own vocabulary

The temporary example discards its entries. For a lasting mapping, use `remember` with `--ref` and optional nicknames with `--aliases` in the profile your agent uses. Relative paths must exist in the working directory of the agent. Test a match and a similar phrase that should stay silent. Built-in matching focuses on English and Russian. Supply explicit aliases for other languages.

The optional [full audit guide](skills/englessias/SKILL.md) finds recurring terms in selected chats. Configure transcript sources only when you want an audit. Use `englessias doctor` to check that they match real files. Zero chats scanned means there is no evidence to assess.

```sh
gh skill install rfc1180/englessias englessias --agent codex --scope project
```

## Can your agent choose the right first step?

**Start with one full reading, then review changes weekly.** Read entire conversations, check for omissions from the resource side and test fresh requests. For maximum coverage, give two models the same approved archive independently and reconcile the results against the original evidence.

For a bounded [multi-round review](skills/englessias/references/modes.md#multi-round-review), use `englessias study --mode rounds`. The default ceiling of seven includes the initial reading and fresh tests. Each follow-up revisits only unresolved questions. The saved history distinguishes a limit from a completed check.

Print the [weekly brief](skills/englessias/references/modes.md#weekly-update) with `englessias study --mode weekly`. The [continuation workflow](skills/englessias/references/field-study.md#keep-a-weekly-review-small) skips previously reviewed conversations. Scheduling is separate.

Run **englessias study** for a one-page [agent brief](skills/englessias/references/start.md). Run **englessias study --out research-kit** for the complete [offline study kit](skills/englessias/SKILL.md) in a new folder. Both commands work before setup and read no chat history. The [study instructions](skills/englessias/references/field-study.md#prepare-complete-conversations) and Python tools default to English. For the Russian brief, run `englessias study --lang ru`.

Start with sanitized conversations. An index is optional. The agent can recover local names, previous destinations and the questions that separate two meanings. Optional Python 3.9+ tools prepare whole conversations, reserve later examples and check a draft against what the user actually said. Review the meaning before carrying the short reference into a new chat.

> Find one task I repeatedly have to explain. Use only these examples and the current project index. Hide my corrections until you have chosen the first action. Try a similar request where that action would be wrong. Show what to keep, what to reject and how you know. Leave my settings alone.

[Run a paired test](skills/englessias/references/field-study.md#test-what-an-agent-actually-chooses) on fictional tasks or your own sanitized examples. A change in suggested text and a change in the agent’s choice are measured separately.

## Find missing names in chat history

Which project names did the agent keep searching for? Which dictation errors did you correct? You can check selected chats against an earlier vocabulary and replay a draft locally before importing it.

Use an authorized transcript folder such as `chats` and a UTF-8 file `names.txt` with one name per line. For the second command, supply two complete glossaries and prompts set aside in `check` for validation.

```sh
englessias audit --source './chats/**/*.jsonl' --full --all-turns --uncovered \
  --inventory names.txt --all-candidates --json
englessias audit --source './check/**/*.jsonl' --full --lexicon before.json \
  --compare-lexicon after.json --json
```

1. Inspect `source_coverage` for unreadable or skipped files. Compare eligible and returned rows in `candidate_counts` for each list.
2. Look for names below the preview in `inventory_matches`. Check `name_sessions` for the specific spelling. A cluster can group unrelated words.
3. Review additions and removals in `replay`. A new hint can displace a useful link when only one fits. Each prompt is evaluated independently. [How to judge the changes](skills/englessias/SKILL.md#wave-4--replay-the-proposed-glossary).

Keep reports local. Even with `--redact`, they can include project names, search targets and source paths.

## Does it speed up project lookup?

When you have to re-explain project names, measure the time to the first correct file. Try the same task in two fresh chats with the same agent and project, one with the hook enabled and one without it. Count repeated searches and questions about the path. Check that the agent opened the right file in both runs. Try several tasks and alternate which setup goes first.

If your agent already knows the path, there may be no time to save. The hook supplies a reference. The agent chooses what to open.

## Measure glossary text

<details>
<summary>Reproduce the 40-term comparison with englessias 0.5.1</summary>

The full `rules-md` export includes aliases and exclusions. The hook applies these locally and sends the matching name, definition and reference with a short advisory. We counted the exported file and the hook's `additionalContext` using the same tokenizer (`o200k_base`). Different models tokenize text differently. No model calls, cache effects or billing data enter this comparison.

Place [ru-it.tsv](https://github.com/rfc1180/englessias/releases/download/v0.8.0/ru-it.tsv) and [checks.txt](https://github.com/rfc1180/englessias/releases/download/v0.8.0/checks.txt) in one directory. From there, run this optional check with Python 3 and `tiktoken` installed. The tokenizer may download its encoding on first use. The CLI itself needs neither Python nor a network connection for matching.

```sh
python3 - <<'PY'
import csv, json, os, subprocess, tempfile
from pathlib import Path
import tiktoken

encode = tiktoken.get_encoding("o200k_base").encode_ordinary
with tempfile.TemporaryDirectory() as tmp:
    env = dict(os.environ, ENGLESSIAS_HOME=tmp)
    def run(*args, data=""):
        return subprocess.check_output(["englessias", *args], input=data,
                                       env=env, text=True, encoding="utf-8")
    run("init")
    run("import", "ru-it.tsv")
    rules = Path(tmp) / "rules.md"
    run("export", "--format", "rules-md", "--out", str(rules))
    print("All rules", len(encode(rules.read_text(encoding="utf-8"))))
    with open("ru-it.tsv", encoding="utf-8") as f:
        refs = {r["term"]: r["ref"] for r in csv.DictReader(f, delimiter="\t")}
    sizes = []
    prompts = Path("checks.txt").read_text(encoding="utf-8").splitlines()
    for i, line in enumerate(prompts):
        term, prompt = line.split("|", 1)
        data = json.dumps({"hook_event_name": "UserPromptSubmit", "session_id": str(i), "prompt": prompt})
        reply = json.loads(run("hook", "--format", "wrapped", data=data))
        hint = reply.get("hookSpecificOutput", {}).get("additionalContext", "")
        if term == "-":
            assert not hint, prompt
        else:
            assert refs[term] in hint, prompt
            sizes.append(len(encode(hint)))
            if prompt == "события в постхоге":
                print("PostHog", sizes[-1])
                assert json.loads(run("hook", "--format", "wrapped", data=data)) == {}
                again = json.dumps(dict(json.loads(data), session_id="another-chat"))
                assert json.loads(run("hook", "--format", "wrapped", data=again)) == reply
    print("Hits, min, max, empty", len(sizes), min(sizes), max(sizes), len(prompts)-len(sizes))
PY
```

Expected output for these files is `All rules 1802`, `PostHog 34` and `Hits, min, max, empty 28 32 45 42`.

</details>

## How the glossary matches your words

| Layer / capability | How you actually type or dictate | What `englessias` does |
| --- | --- | --- |
| **Inflections, verbs & slang** | `гитом`, `докером`, `задеплоил`, `гитхабовских`, `репа`, `прод`, `локалка` | Strips endings strictly from the end without breaking everyday words |
| **Mixed-script & translit** | `PRы` / `PRов`, `JSом` / `джиэсом`, `кэш ↔ Cache`, `хром ↔ Chrome` | Links Latin and native scripts phonetically (`cloud` ≠ `Claude`) |
| **Voice dictation splits & glues** | `Spoken ли`, `пост гре`, `вдокер` | Rejoins split terms and detaches glued prepositions |
| **Spoken English acronyms** | `эс кью эль`, `си эл ай`, `эс эс эйч` | Rebuilds `SQL`, `CLI`, `SSH` straight from voice transcripts |
| **Wrong keyboard layout (incl. punctuation)** | `пше`, `л8ы`, `{hjv` | Maps layout before tokenization (`git`, `k8s`, `хром`) |
| **Context-aware homonyms** | `кэш в редисе` vs `кэш наличкой`; `PR` in Git vs PR/marketing | Context rules can block ambiguous matches. [See where they still fail](.github/benchmarks/README.md#when-to-choose-it) |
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

Median wait was 43.7 seconds for turns with term searches and 12.6 seconds for other tool-using turns. Both groups predate the glossary. The difference cannot tell us how much time the glossary saves.

<p align="center">
  <img src="https://raw.githubusercontent.com/rfc1180/englessias/v0.5.0/assets/turn-anatomy.png" alt="Anatomy of one turn (median across 1,259 full chats): missed turn 43.7 s (18 model steps, 24 tool calls) vs clean turn 12.6 s (5 model steps, 6 tool calls); historical estimates before 0.5.1" width="100%" />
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
| **Wait before productive work** | **43.7 s vs 12.6 s** (**+31 s**) | [Local hook timings on 0.5.1](.github/benchmarks/README.md#how-long-does-the-hook-take) |
| **Literal dictation rules** *(336 rules)* | **0.6%** hit (`1 / 164`) | **~30–60 tok** hint (`0` on clean turns) |

With transcript sources configured, `englessias audit --all-turns --html` can surface recurring terms and searches. The report can omit searches for terms the hook already supplied. Check the agent’s actual actions separately.

</details>

<details>
<summary><strong>Advanced options — not needed to start</strong></summary>

- `englessias scan --uncovered` checks files modified since the last checkpoint. Add `--advance` to save a checkpoint after a complete read. Run a full audit again after adding older archives.
- **Stateless regression gate (`verify`):** check exact/negative/forbidden prompt expectations against your lexicon (`englessias verify tests.tsv`) without mutating metrics or session state.
- **Typed entries (`--kind term|phrase|ref`):** classify entries in `remember` / `import` / `export` so `vocab-txt` stays crisp for dictation tools while `rules-md` keeps full guidance.
- **Bulk `import` (files or stdin):** `englessias import lexicon.tsv` (accepts JSON, CSV, TSV, or Markdown tables) or `englessias import - < glossary.md` (UTF-8 from stdin).
- **Match trace debugger (`--explain`):** `englessias resolve "<prompt>" --explain --no-metrics` (or `--json --explain`) prints exact accepted forms, confidence, and why blocked candidates were rejected (`not_when:<kw>`, `missing_when`).
- `englessias audit --all-turns --html` writes an offline report. Add `--redact` to omit prompt examples and hash session identifiers.
- **Environment, `--ref`, guard & hygiene diagnostics (`doctor`, `impact`):** `englessias doctor --check-refs --check-guards` (or `--json`) verifies runtime, config/lexicon integrity, local `--ref` paths on disk, `when:`/`not_when:` guard footguns (self-triggers, self-blocks, unguarded short aliases), `history_sources` globs, and `zstd`; `englessias impact` also surfaces noisy and stale lexicon entries from observed hook telemetry.
- **Inline memory (opt-in only):** `allow_inline_memory` defaults to `false`. When enabled, start-of-line commands (`remember: X -> Y`, `запомни: X — Y`, `forget term X`) update your lexicon; include `"don't remember"` / `"no lexicon"` / `"не запоминай"` in any prompt to bypass completely.
- **Generic pre-prompt hook:** `englessias hook --format standard|wrapped|antigravity|auto` runs a fail-open stdin/stdout JSON hook (agent setup matrix in [`SKILL.md`](skills/englessias/SKILL.md)).

</details>

<details>
<summary>Russian guide · Русский</summary>

[Инглесиас — локальный словарь проектов для Claude Code и Codex CLI](README.ru.md)

- [Как ускорить поиск файлов в новом чате](README.ru.md#как-проверить-ускорение-на-своём-проекте)
- [Русский словарь программиста для диктовки](README.ru.md#русский-словарь-программиста-для-диктовки)
- [Как сэкономить токены](README.ru.md#как-сэкономить-токены-в-новом-чате)
- [Задание для анализа выбранных диалогов](skills/englessias/references/start.ru.md)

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
