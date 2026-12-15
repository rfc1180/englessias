---
name: englessias-project-glossary
description: Test an offline project glossary for Claude Code or Codex CLI when voice dictation splits a name or a technical term should point to a file. Try custom vocabulary on typed or transcribed text without reading chats. Русский словарь программиста. Проверить названия проектов после диктовки, опечатки и ошибки раскладки.
license: MIT
---

# Resolve project names with englessias

Start with the smallest example that answers the request. A demo needs only a sample name and a prompt. It does not require access to chat history or changes to agent settings.

Use an available `englessias` executable. If missing, reference the [versioned release](https://github.com/rfc1180/englessias/releases/tag/v0.5.1) or, for an authorized install with Go 1.22+, `go install github.com/rfc1180/englessias/cmd/englessias@v0.5.1`. Check that the installed executable supports the requested commands with `englessias --help`. The skill supplies instructions and the CLI runs separately.

## Try a known example

On macOS or Linux run this in a subshell. On Windows set `ENGLESSIAS_HOME` to a new temporary directory for the child process and run the same CLI commands.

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

Both prompts about events should return PostHog with its documentation link. The last prompt should return zero hints. If results differ, inspect the match with `resolve --explain --no-metrics` and report the discrepancy.

## Russian dictation and keyboard layout

For a Russian request such as “кэш в редисе”, use the [Russian dictionary](https://github.com/rfc1180/englessias/releases/download/v0.5.1/ru-it.tsv) and [test phrases](https://github.com/rfc1180/englessias/releases/download/v0.5.1/checks.txt) in a temporary directory. Run `englessias verify checks.txt --lexicon ru-it.tsv`. Compare a technical phrase and a look-alike such as “салат с редисом”. Keep imports separate from testing because importing can overwrite existing definitions and references.

## Test a project term

Use a fresh temporary glossary as above. Add the intended spelling and a short definition. Use `--aliases` for project-specific names and `--ref` for an existing file or public documentation URL. Verify the path from the directory where the agent runs. Never put credentials or identifying user data into examples. Test a real variant and a similar expression with a different meaning. Try `--when` or `--not-when` with surrounding words for ambiguous terms and retest both.

For a hook preview, place this command before the closing parenthesis of the temporary example above.

```sh
printf '%s\n' '{"hook_event_name":"UserPromptSubmit","prompt":"check the post hog events"}' | englessias hook --format wrapped
```

Look for the name and link in `hookSpecificOutput.additionalContext`. Expect `{}` for unrelated text. Distinguish this local output from a live agent receiving it. The CLI adds a hint and leaves the submitted text intact. A connected agent may send that hint to its model.

For a requested persistent setup or chat audit, use the [setup guide for v0.5.1](https://github.com/rfc1180/englessias/blob/v0.5.1/skills/englessias/SKILL.md) with that release. Limit transcript access to authorized sources, preview proposed changes and preserve existing configuration. Report what was tried, what matched and whether anything was installed or enabled.
