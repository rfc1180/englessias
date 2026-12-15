# Can a project name point to the right documentation?

**With a Russian inflection or a spoken spelling, englessias 0.5.1 returned the right link for 35 of 40 prompts.** Literal matching with the same alias list and exclusion words found 7. The trade-off was 10 unwanted hints against 9 on the 40 prompts that needed no link.

| What the prompt needs | Names only | Names, aliases and exclusions | englessias |
| --- | ---: | ---: | ---: |
| Correct link for an exact product name | 40/40 | 40/40 | 40/40 |
| Correct link for a Russian variant | 0/40 | 7/40 | 35/40 |
| No hint for an unrelated prompt | 34/40 | 31/40 | 30/40 |
| **All correct outcomes** | **74/120** | **78/120** | **105/120** |

[All 120 prompts](holdout.tsv) · [Every mismatch and the input hashes](results.json) · [Comparison script](compare.py) · [По-русски](../../README.ru.md#когда-стоит-подключить-инглесиас)

## When to choose it

If everyone uses exact product names, simple matching already found every requested reference in this set. A short list of fixed project paths can live in an instruction file. Use englessias when people say names differently and you want the matching reference on the first prompt. You must first supply the mapping. Finding a function in an unfamiliar repository usually calls for code search.

| Prompt from the test | Observed result |
| --- | --- |
| [A question about volumes «в докере»](holdout.tsv#L9) | The hook supplied the Docker documentation URL. Neither literal lookup found it. |
| [A Russian nickname for MySQL](holdout.tsv#L29) | All three methods missed it. An explicit alias is worth testing here. |
| [A question about the English verb “react”](holdout.tsv#L100) | All three suggested React documentation. No hint was wanted. |

The five missed references in the Russian group were MySQL, Claude Code, Codex CLI, ChatGPT and Gemini CLI. All **10 unwanted hints** occurred among [20 prompts with ambiguous words](holdout.tsv#L82-L101). A question about a bitter radish triggered Redis. The [20 remaining everyday tasks](holdout.tsv#L102-L121) produced no hints. Five correct links and two false alarms carried a “check context” warning. A warning still counts as a suggestion. Test your own ambiguous terms with both a matching and a nonmatching prompt before connecting an agent.

## What was measured

- The [four public vocabulary packs](../../docs/ru/slovar/) supply the same 40 names, 91 additional spellings and 40 URLs to each method. Only the methods that use aliases read those additional spellings. The URLs point to documentation, often the product's documentation home. Finding a specific passage or answering the question is outside the test.
- A separate AI writer received only the canonical names and the task specification. The matcher, aliases and existing tests were withheld. We reviewed the synthetic prompts for publication and fixed their wording before running the comparison. Each product has one exact-name question and one Russian variant. The remaining 40 need no reference. Half deliberately contain ambiguous words, so the false alarm rate here should not be used to predict a daily rate. These are written prompts, with no recordings, private chats or live model calls during evaluation.
- The three groups have equal weight by design. The overall count will change with a different mix of prompts. The [70 release checks](https://github.com/rfc1180/englessias/releases/download/v0.5.1/checks.txt) are a separate regression suite, excluded from this comparison.
- Both literal baselines use Unicode NFC, case folding and word boundaries. Longer names win on overlap. The stronger baseline adds all listed aliases and suppresses an entry when a listed exclusion word occurs anywhere in the prompt. These are reference implementations in the script. No third-party product was run as a baseline.
- Each prompt gets a fresh session ID and a separate invocation of the wrapped `UserPromptSubmit` hook. The scorer checks the full hint line against the dictionary. Only the requested URL on its own counts as correct. An absent, incorrect or extra URL fails a positive case. An unrelated prompt must return no hint. Line numbers in the JSON include the TSV header.

## Reproduce from the repository root

Use Python 3.9+ with the standard library and the [0.5.1 binary](https://github.com/rfc1180/englessias/releases/tag/v0.5.1) on your PATH. The script imports a copy of the four packs into a temporary profile. It needs no API key, chat history or network access.

```sh
python3 .github/benchmarks/compare.py englessias --check
```

To check a source build on macOS or Linux, use Go 1.22+ and run these commands.

```sh
go build -o ./englessias ./cmd/englessias
python3 .github/benchmarks/compare.py ./englessias --check --timings
python3 -m unittest discover -s .github/benchmarks/tests
```

The check compares the input hashes, scores, warnings and every mismatch with [the saved results](results.json). Version strings and timings can vary. When testing a new dictionary, inspect the output without `--check` before updating the expected results.

### How long does the hook take?

On one Apple silicon Mac, five runs of 120 prompts with the published arm64 binary produced median times of 19.96, 21.35, 22.38, 23.00 and 20.64 ms per invocation. The 95th percentiles ranged from 24.77 to 30.11 ms. Each run had its own temporary profile. The first invocation is included in each series.

This is local wall time from launching the CLI to receiving its output, including process startup and I/O. Setup and import are excluded. The hook adds this time before the agent responds. The test does not measure time saved by the agent, API costs or answer quality.
