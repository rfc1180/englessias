# How to help Claude Code and Codex CLI recognize project names in voice dictation

Your dictation app typed `check the post hog events`. You meant PostHog. The agent also needs to know which documentation to read.

[englessias](https://github.com/rfc1180/englessias) matches the text you already typed or dictated against an offline project glossary. A local hook can give Claude Code or Codex CLI a name, short definition and file path or URL alongside your original prompt. It leaves the words in the editor unchanged. Speech recognition happens upstream.

## Try it without sharing chat history

Use the [v0.8.0 release](https://github.com/rfc1180/englessias/releases/tag/v0.8.0) for your platform. With Go 1.22 or later you can also install the same version from source.

```sh
go install github.com/rfc1180/englessias/cmd/englessias@v0.8.0
```

With `englessias` on your PATH, run the following on macOS or Linux. It uses a temporary glossary, prints the result and removes the sample data on exit. It makes no changes to either agent.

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
  printf '%s\n' '{"hook_event_name":"UserPromptSubmit","prompt":"check the post hog events"}' | englessias hook --format wrapped
  printf '%s\n' '{"hook_event_name":"UserPromptSubmit","prompt":"post hoc analysis"}' | englessias hook --format wrapped
)
```

### What should happen

Only one entry was added. No alternate spellings were supplied.

| Prompt | What the glossary returns |
| --- | --- |
| `check the post hog events` | PostHog with the link to its docs |
| `события в постхоге` | The same hint from an inflected Russian spelling |
| `post hoc analysis` | No hint |

The first hook preview returns a JSON object. Its `hookSpecificOutput.additionalContext` contains this line.

```text
- PostHog — Product analytics [https://posthog.com/docs]
```

The second hook preview returns `{}`. These checks test the executable's output. No model has read the hint yet.

## Point the agent to your team's file

If you work on several products, the useful answer might be a specific runbook. Set `--ref` to a file that exists in the working directory where the agent will run, or use an absolute path. The CLI omits missing local references. It passes a URL as text without fetching the page.

The following commands use the default personal glossary unless you explicitly set `ENGLESSIAS_HOME`. Run the following **only if you want to keep the example**. This assumes a new glossary and adds a term named PostHog. An existing term with that name may be updated. If you already use englessias, preview any changes in a temporary glossary first.

```sh
englessias init
englessias remember PostHog --ref https://posthog.com/docs "Product analytics"
englessias resolve "check the post hog events" --explain --no-metrics
```

Use the same glossary location for the agent and the test. The default personal glossary can apply across projects. For ambiguous names, try a nearby positive word with `--when` or an exclusion with `--not-when`. Retest a real phrase and a similar phrase that should stay silent.

## Keep a project name out of ordinary conversation

Suppose BlueFin is a settlement worker. The same two words also describe a fish. Run this isolated example to reproduce the mistake and check a narrow fix.

```sh
(
  set -eu
  demo_dir=$(mktemp -d)
  trap 'rm -rf -- "$demo_dir"' EXIT
  export ENGLESSIAS_HOME="$demo_dir"
  englessias init
  englessias remember BlueFin "Settlement worker"
  englessias resolve "buy me a blue fin tuna" --no-metrics
  englessias remember BlueFin --not-when "tuna" "Settlement worker"
  englessias resolve "buy me a blue fin tuna" --no-metrics
  englessias resolve "run blue fin again" --no-metrics
)
```

The first lookup suggests BlueFin for the fish. Excluding the nearby word `tuna` silences that example. The work request still returns BlueFin. Test any new exclusions against examples of both meanings from your own vocabulary.

## Connect a local agent

### Option 1: Claude Code plugin (no manual `settings.json` edit)

With the `englessias` binary installed (`PATH`, `~/.local/bin`, `/opt/homebrew/bin`, `/usr/local/bin`, or `~/go/bin`), install the `englessias-hook` plugin directly from this repository:

```sh
claude plugin marketplace add rfc1180/englessias
claude plugin install englessias-hook@englessias
```

The plugin registers `UserPromptSubmit` automatically and returns `{}` silently if the binary or glossary is missing. (If you want a skill-only plugin with no hooks and no binary, install `project-glossary@englessias`.)

### Option 2: Manual hook configuration (Claude Code and Codex CLI)

After reviewing the command, merge this example into the appropriate settings for the agent you use. Replace the sample executable path with the absolute path returned by `command -v englessias`. Back up the file, keep existing handlers and avoid duplicate registrations.

```json
{
  "hooks": {
    "UserPromptSubmit": [
      {
        "hooks": [
          {
            "type": "command",
            "command": "/absolute/path/to/englessias hook --format wrapped",
            "timeout": 3
          }
        ]
      }
    ]
  }
}
```

- **Claude Code** uses the `hooks` section in settings, such as `~/.claude/settings.json`. Review the hook in Claude Code and use its debug log to check delivery. [Claude Code hook reference](https://code.claude.com/docs/en/hooks#userpromptsubmit)
- **Local Codex CLI** reads `$CODEX_HOME/hooks.json`, normally `~/.codex/hooks.json`. Open `/hooks` to review and trust the new command before testing it. [Codex hook reference](https://learn.chatgpt.com/docs/hooks)

Start a fresh session and try each prompt. Use the hook records to check that a hint arrived. A model may already know the product name. A correct spelling alone does not prove that the hook ran. A repeated term in the same session may be suppressed. To undo the integration, remove just the handler you added or restore the backup if nothing else changed.

Matching runs locally. Any name, definition and reference included in a hint may reach the agent's model. Use shareable examples. A history audit is optional and requires transcript sources. It is independent of the glossary demo.

## When is this useful?

A small list of definitions that should accompany every task can live in project instructions. Use this glossary when only matching terms should appear, when people pronounce a name differently, or when the spelling changes across languages. The bundled language behavior focuses on English and Russian. Other languages can use explicit aliases. If you want dictated text corrected in the editor, use your dictation app's vocabulary or replacement settings.
