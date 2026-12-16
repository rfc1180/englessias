# Local sources and optional installation

Use this only for the agent and sources the person authorized. Treat the table as discovery leads. Paths, storage formats and available hooks vary by version and installation. Check the local client before suggesting a path. A matching file or an installed tool gives no permission to inspect it.

## Possible local sources

| Agent | Transcript Glob (macOS / Linux) | Transcript Glob (Windows) | Integration Mode | Config / Rules Target |
| --- | --- | --- | --- | --- |
| **Antigravity** | `~/.gemini/antigravity-cli/brain/*/.system_generated/logs/transcript.jsonl` | `%USERPROFILE%\.gemini\antigravity-cli\brain\*\.system_generated\logs\transcript.jsonl` | `hook --format antigravity` (`PreInvocation`) | `~/.gemini/config/hooks.json` |
| **Claude Code** | `~/.claude/projects/*/*.jsonl` | `%USERPROFILE%\.claude\projects\*\*.jsonl` | `hook --format wrapped` (`UserPromptSubmit`) | `~/.claude/settings.json` |
| **Codex CLI** | `~/.codex/sessions/**/*.jsonl` *(and `~/.codex/sessions/**/*.jsonl.zst` if archives exist)* | `%USERPROFILE%\.codex\sessions\**\*.jsonl` | `hook --format wrapped` (`UserPromptSubmit`) | `~/.codex/hooks.json` |
| **Gemini CLI** | `~/.gemini/tmp/*/chats/session-*.json` | `%USERPROFILE%\.gemini\tmp\*\chats\session-*.json` | `hook --format wrapped` (`BeforeAgent`) | `~/.gemini/settings.json` |
| **Cursor** | User-provided exports or verified local formats | User-provided exports or verified local formats | `export --format rules-md` if no compatible prompt hook is available | `.cursor/rules/englessias.mdc` |
| **Windsurf** | User-provided exports or verified local formats | User-provided exports or verified local formats | `export --format rules-md` *(or pre-prompt hook if supported)* | `.windsurfrules` |
| **Cline / Roo Code** | `~/Library/Application Support/Code/User/globalStorage/saoudrizwan.claude-dev/tasks/*/api_conversation_history.json` *(Linux: `~/.config/Code/...`)* | `%APPDATA%\Code\User\globalStorage\saoudrizwan.claude-dev\tasks\*\api_conversation_history.json` | `export --format rules-md` | `.clinerules` |
| **Aider** | `**/.aider.chat.history.md` | `**\.aider.chat.history.md` | `export --format rules-md` | `CONVENTIONS.md` |
| **OpenCode** | `~/.local/share/opencode/storage/session/*/*.json` | `%USERPROFILE%\.local\share\opencode\storage\session\*\*.json` | `export --format rules-md` *(or `AGENTS.md`)* | `AGENTS.md` |

*(Other hook-capable agents: `englessias hook --format standard|wrapped|antigravity|auto`. `englessias audit` and `englessias scan` natively read `.jsonl`, `.jsonl.gz`, `.jsonl.zst`, `.json`, and `.md` transcripts.)*

---

## What a full read can miss

For 0.6.0, `--full` attempts up to 50,000 files per source. The parser limits each decoded stream to 512 MiB, a line to 12 MiB and a file to 10,000 user turns and about 64 MiB of retained data. A whole JSON document is limited to 12,000,000 bytes. Compressed `.zst` files require local `zstd`.

Above 24,000 bytes in a user message, discovery considers the first 6,000 characters. It considers up to 1,200 bytes of each assistant text. Automated spans may be skipped inside accepted chats. Check `skipped_auto_turns` and verify a known example near the end of a large input. An accepted file can still miss the incident you care about.

## Check availability

Check `command -v englessias`. If missing and installation is authorized, download the matching archive from [GitHub Releases](https://github.com/rfc1180/englessias/releases/tag/v0.7.1) and verify its SHA-256 against `checksums.txt`. With Go 1.22+ you can also install from source.

```bash
go install github.com/rfc1180/englessias/cmd/englessias@v0.7.1
# or from a local clone:
make install   # installs to ~/.local/bin/englessias
```

## Additional evidence when specifically authorized

For speech input, ask whether the person uses vocabulary files, corrected dictation examples, launcher snippets or text replacements. Prefer a small sanitized export over opening an application database. If a scoped database read is authorized, use read-only mode. For example, Wispr Flow may store corrections in a local SQLite database and Spokenly in its preferences. Verify the actual application and format. Omit credentials, personal identifiers and unrelated notes. Separate a proposed correction from a verified spelling pair.

Inspect only the selected project directories, current indexes and applicable agent rules. A path can exist and still point to the wrong version or an archive. Verify the contents against a known task.

## Install only the agreed changes
After approval, leave the temporary shell and confirm the destination profile. Back up the existing glossary and settings. Keep the verified files available until the live comparison passes.
1. Import the reviewed changes into the selected profile. For a new profile, initialize it first with `englessias init` and the agreed sources.
2. Re-run the same verification file against the live glossary.
3. Wire agents cleanly (always save a timestamped `.bak` copy first and preserve existing hooks):
   - **Antigravity (`~/.gemini/config/hooks.json`)** — `hooks.PreInvocation`: `"/full/path/to/englessias hook --format antigravity"` (`timeout: 3`)
   - **Claude Code (`~/.claude/settings.json`)** — `hooks.UserPromptSubmit`: `"/full/path/to/englessias hook --format wrapped"` (`timeout: 3`)
   - **Codex CLI (`~/.codex/hooks.json`)** — `hooks.UserPromptSubmit`: `"/full/path/to/englessias hook --format wrapped"` (`timeout: 3`)
   - **Gemini CLI (`~/.gemini/settings.json`)** — `hooks.BeforeAgent`: `"/full/path/to/englessias hook --format wrapped"` (`timeout: 3`)
   - **Standard JSON-hook agents:** `"/full/path/to/englessias hook --format standard"`
   - **Hookless agents (Cursor, Windsurf, Cline/Roo Code, Aider, OpenCode):** `englessias export --format rules-md --out <target>`
   - **Dictation / Launcher exports (if approved):** `englessias export --format vocab-txt --out vocab.txt`

## Verify the real entry point
```bash
englessias doctor
printf '{"prompt":"подними контейнер в докере"}' | englessias hook --format wrapped
```
Use a known glossary entry in place of the sample. Confirm delivery separately in the selected agent with a harmless request. Check an unrelated prompt, a repeated request and a similar expression with another meaning. Test an explicit opt-out and a question quoting that phrase on synthetic data in isolation. Check each active integration, including any extra retrieval layer. Verify that the opt-out stops retrieval where required. Silence alone cannot establish that. If the check fails or cannot be made, keep that integration off the affected material. Report the gap without silently changing other settings.

In an isolated test of 0.6.0, a known alias still produced a hint after “без словаря” or “не используй словарь”. Version 0.7.0 added support for explicit Russian opt-outs on individual requests. Other integrations can still add context. Use a separate session with the integration disabled and synthetic data.

Only when history use and baseline collection are authorized, run `englessias audit --full --all-turns --save-baseline`. Review read failures before `englessias scan --save-checkpoint`. Keep the study and validation folders out of the live history configuration. If an installation fails, restore only what this run changed from the backup and check the original behavior.

*(Omit `session_id` on one-shot hook smoke tests so repeated runs are not session-deduplicated.)*

## Maintain the glossary
When the person wants ongoing checks, explain the scope of each command. Schedule only when requested.
- **Periodic delta discovery (daily/weekly):**
  `englessias scan --uncovered --all-candidates --json` evaluates files modified since the last checkpoint, including older turns in modified chats. Run a full audit when sources change or you obtain older files. After review and verification, run `englessias scan --save-checkpoint` and inspect any warning. Missing input, read failures, skipped files or partial records can prevent the checkpoint from advancing.
- **Honest before/after impact & hygiene (after `>= 7` days / `>= 10` new chats):**
  - `englessias impact --days 7 --html` summarizes before/after differences and trigger counts. Workload, agent versions and case mix may have changed. Use noisy and unused term warnings to select cases for review. A rare term can still prevent an expensive error.
  - `englessias doctor --check-refs --check-guards` — verifies all local `--ref` paths on disk are still alive and lints `when:`/`not_when:` guards for self-blocks, no-ops, or unguarded short aliases (100% offline).

*(Optional opt-in: `allow_inline_memory` defaults to `false`; enable only if the user explicitly asks for in-chat `remember: X -> Y` / `forget term X` commands.)*
