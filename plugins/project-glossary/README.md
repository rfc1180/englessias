# Project Glossary

Your team calls a process “green return”. The repository calls it `MarkReturnCleared`. Ask the agent to find it by the words your team uses and verify that the file still contains the symbol.

This plugin for Claude Code and Codex CLI provides one skill, **find-project-file**. It works on demand. Installation adds no background hooks, chat readers, servers or executables. It does not require the Englessias CLI. The agent you use may send selected text to its model.

## Install from GitHub

Use the pair of commands for your client in a terminal. If you already added the Englessias marketplace, use only the second command.

**Claude Code**

1. `claude plugin marketplace add rfc1180/englessias`
2. `claude plugin install project-glossary@englessias`

**Codex CLI**

1. `codex plugin marketplace add rfc1180/englessias`
2. `codex plugin add project-glossary@englessias`

Start a new session. Ask for a demo in either language.

> Use find-project-file with the bundled demo. Where is the green return handler? Does “green return label for printing” point to it too?

> Покажи пример из find-project-file. Где описан зелёный возврат? Подходит ли «зелёный возврат на макете»?

The first lookup should point to [the sample note](skills/find-project-file/examples/returns.md) and name `MarkReturnCleared`. The second should give no match because of the exclusion in [the sample glossary](skills/find-project-file/examples/project-glossary.tsv).

## Use your own project

Ask the agent to draft an entry for an existing symbol and its project-relative path. Save it as `project-glossary.tsv` in the project root only if the contents are suitable for that project. Use the same five tab-separated columns as the example. Keep private entries out of version control.

In a fresh session, ask the agent to use **find-project-file** with your own phrase. Confirm the first file it opens and try one phrase with a different meaning. The sample glossary also works with [Englessias 0.7.1](https://github.com/rfc1180/englessias/releases/tag/v0.7.1) for local matching. Automatic hints need [separate setup](https://github.com/rfc1180/englessias/blob/v0.7.1/docs/project-glossary.md).

[Skill instructions](skills/find-project-file/SKILL.md) · [MIT license](LICENSE)
