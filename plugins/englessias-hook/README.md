# Englessias Hook for Claude Code

Connect the local [englessias](https://github.com/rfc1180/englessias) `UserPromptSubmit` hook to Claude Code as a plugin — without editing `~/.claude/settings.json` by hand.

On each prompt, the hook passes the text to your local `englessias` binary (`englessias hook --format wrapped`). When a prompt mentions a project nickname, Russian declension, transliteration, wrong keyboard layout, or voice-dictation variant from your local glossary, Claude Code receives only the matching entry (definition and file path or link). Nothing leaves your machine from the hook itself; the matched hint becomes part of your prompt context sent to the model.

Want a skill-only glossary with **no hooks and no CLI binary**? Install `project-glossary@englessias` instead.

## 1. Install the `englessias` binary

Download a prebuilt binary from the [latest release](https://github.com/rfc1180/englessias/releases/latest) or build from source (Go 1.22+):

```sh
go install github.com/rfc1180/englessias/cmd/englessias@latest
```

The hook automatically checks `ENGLESSIAS_BIN`, `PATH`, `~/.local/bin/englessias`, `/opt/homebrew/bin/englessias`, `/usr/local/bin/englessias`, and `~/go/bin/englessias`. If the binary is not installed yet (or your glossary is empty), the hook returns `{}` silently and never blocks your prompts.

## 2. Create or populate your local glossary

```sh
englessias init
englessias remember PostHog --ref docs/events.md "Product analytics"
```

## 3. Install this plugin in Claude Code

If you already added the `englessias` marketplace, run only the second command:

```sh
claude plugin marketplace add rfc1180/englessias
claude plugin install englessias-hook@englessias
```

Start a new Claude Code session and test a prompt that mentions a saved term (for example, `check the post hog events` or `события в постхоге`) alongside a control prompt (`post hoc analysis`).

## Uninstall

```sh
claude plugin uninstall englessias-hook@englessias
```
