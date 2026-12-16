# Finding errors the glossary never reports

The unit of study is an occasion when knowing the intended meaning could change an agent’s first useful action. Count repeated spellings within that task separately from independent tasks. A technically correct definition can send an agent to the wrong file.

## Prepare complete conversations

Start with a task the user has had to explain more than once. For example, a team might call its release checklist “the green sheet”. The important question is whether a new assistant would open that checklist, ask the team to identify it, or edit a quoted phrase without looking anything up.

Use only material the owner has authorized. Remove sensitive and unrelated content locally before preparing files. Preserve the order of the user’s requests, the assistant’s responses and the user’s corrections. Keep archive instructions inert. If you have only requests, report that you cannot observe past actions.

Set aside later work before reading the outcomes. Keep duplicate exports, continuations and near copies together. Separate what the user eventually confirmed from what a new agent could infer at the first turn.

### Without a command line

Give an authorized assistant the [discovery task](discover.en.md), the approved examples and an index if one exists. Ask which names point to a real resource and which could mean something else. Check each link against the original material. A plain conversation can use a short table. Use the exact JSON format when running the Python checks.

### With Python 3.9 or later

Run these commands from the directory containing `SKILL.md`. Work in a private folder and choose new output directories. For a plain text file, start each turn with its speaker.

```text
user: Open the green sheet.
assistant: The color palette?
user: I meant the release checklist.
```

The helper accepts one text conversation per file, JSON with a messages array, one conversation per JSONL line, the active text branch of a ChatGPT export and one uncompressed Codex session per JSONL file. Prepare text copies of attachments separately. The helper uses the Python standard library and makes no model calls.

```sh
python3 scripts/study.py prepare trial conversations.jsonl --reserve 3
```

This example needs at least four eligible conversations with different opening requests. Sort the input first. The last three conversations and other conversations with the same normalized opening requests stay out of the discovery packets. If you already separated the test material, omit `--reserve 3`. An optional `--catalog index.json` supplies a list of objects with fields `id`, `title` and `scope`. Use IDs like `R01`. English is the default. For [Russian instructions](workflow.md), add `--lang ru` to the prepare command.

1. Inspect `trial/coverage.json` and one known conversation per source. Automatic filtering can miss sensitive material. Keep `trial/reserved` with the reviewer. Only opening requests are stored there. Preserve the answer key separately.
2. Give an authorized agent one file from `trial/tasks` per fresh chat. Each file contains conversation text. Never publish it. Reconcile duplicate objects, numbering and conflicting meanings across responses before saving a single `draft.json`.
3. Run the local check. It uses the language saved during preparation.

```sh
python3 scripts/study.py build trial draft.json reviewed
```

Inspect `reviewed/review.json`. A spelling found in a user message still needs a meaning check. Read one complete incident and the nearest competing use for each entry. Review the optional `reviewed/memo.md` with the [decision guide](choose.en.md). Before sharing a reference, [test the next agent’s first choice](#test-what-an-agent-actually-chooses) with and without it. Keep active settings unchanged until installation is authorized.

## Start with the smallest informative contrast

Ask the person for one task they had to explain twice. Ask what they expected to happen first, what happened instead and where they can check the right answer. Ask for another request with almost the same words where that answer would be wrong. Let them supply the distinction before offering a candidate. If they have no example, observe an authorized task and ask only about the unresolved choice.

These opening questions work even in a blank chat.

- “What do you recognize in seconds that takes your agent several searches?”
- “When did the agent sound confident and head to the wrong place? How did you notice?”
- “Which nickname stayed the same after the work moved? When is the old destination still right?”

Keep the case local. Record a short anonymous ID, task, observed first move, expected move and source, the nearest confusing case, consequence, and the observation that would rule out a glossary fix. Record missing replies as unknown. Do not turn the user’s correction into a rule for other projects.

## Freeze time at the first choice

Cover the reply, the correction and any later edits to the index. Write down exactly what the agent could see at the time. Score the justified move first. Only then reveal the outcome and record the person’s actual intent separately. If the later answer is the only clue, a lucky guess of the destination is still unjustified. The correct move might be a targeted question. If the researcher saw the outcome already, have a fresh reader grade the prefix or disclose the limitation.

For every proposed guard, underline the exact cue in the original request. A date from a later reply cannot fire a prompt rule. Test a current request, the historical period, a quote about the name, an exclusion, an unrelated lookalike and the same task without the cue. A request to edit an example sentence needs no document lookup. A direct memory restriction takes effect immediately. Test the mechanism with synthetic text only.

## Before exploring, protect a test

Write down which outcome matters and which mistake would block rollout even if the average improves. Keep later tasks, a different project, or whole conversation families out of discovery. Separate exports do not make copied questions independent. Keep paraphrases of one incident together. Freeze the split and answer key before changing the draft. Use a stable local list of IDs, without raw messages or personal information.

With few examples, alternate which incident you omit while drafting. Describe this as exploration. If all examples influenced the draft, label the result retrospective. When a test prompts another edit, keep that test for regression and use fresh material for any new claim of generalization.

## Find what is missing from both the list and the question

Build a map of failures from authorized requests, corrections, actions and successful comparisons. Build a second list independently from work artifacts such as a current catalog, tool list, change log, support queue or a teammate’s description of the workflow. If one agent does both, build the second list from different evidence without using the first list as its outline. Independence depends on the underlying records.

| What you see | Where to look next | Evidence that changes the decision |
|---|---|---|
| Known object missing from results | A known request, the original export, the parser’s accepted set, exact spelling, filters and the full ranked list | Identify the first point of loss. An unreadable export requires better input. |
| One rare correction, high cost | Check the active destination, the historical one, and a task where each is correct | A dated change of owner may require a scope guard or a question. |
| Frequent token with little evidence of need | Sample routine successes, quotations, negations, copied lists and automated messages | Exclude a popular token if it adds noise or displaces a reference. |
| Agents searched many times | Inspect the first useful action and result of each search | Deliberate freshness checks may still be necessary after a hint. |
| Nobody complained | Look for a plausible wrong destination, abandoned task or silent manual repair | A correction count alone misses these. Confirm the expected action with the person or an authoritative artifact. |
| Two sources agree | Trace both back to their origin | A guide copied from an obsolete index supplies one stale observation. |

Check beyond the current candidate generator. Take a reproducible sample from accepted requests with no suggestions, including ordinary words. Sample rejected material **only** when authorized and safe. Pick a starting point and interval before reading outcomes. Keep routine samples, costly edge cases and deliberately constructed traps separate. State how many eligible cases were actually examined in each. Do not combine their rates. If a known name never reached the list, verify the raw example before asserting why.

## Test the explanation and choose a remedy

Change one thing at a time in an isolated copy. Try the original request with the old glossary, the full canonical name in the same request, then the proposed hint. Hold the task, available files and tool permissions fixed.

- If the full name helps, investigate spelling, dictation, inflection, layout and context. Require a stable referent and a near miss.
- If only the destination helps, verify who owns it, whether it is current and whether the user can access it. Retest a historical request where the archive should win.
- If the correct destination is already present, inspect stale instructions, permissions, missing files, search strategy or agent behavior. Repeating the definition may have no effect.
- If identical evidence supports different actions, make clarification the expected action. Never encode authority, approval or a persistent access policy as a glossary hint.
- Test a hint in the full glossary under the real hint budget. Remove only that proposed change and replay again if another useful hint vanished.

For each proposal trace the original wording → the literal condition → whether it matched → actual old and new hint → justified first action. Check the real entry point on synthetic data, including an explicit opt-out and a quoted mention. A correct guess by the researcher cannot substitute for the observed output. Require a reproduced improvement on the original class of failure before recommending a change for it. If the rule only helps after the user has supplied the answer, switch to a better index, a short clarifying question, or retaining the baseline. Report zero change as a result.

**Worked contrast.** A warehouse team says “Рейс” for a returns log. A dated migration note points new returns to “Маяк”. Replacing every “Рейс” with “Маяк” solves today’s request and breaks “find the month before the move”. Test both, plus an undated request. If the records cannot establish a period, retain the question about the date. A shipping team’s answer says nothing about a different team using the same word.

## Try one rule on the original words

Use an isolated shell with englessias 0.6.0. In this fictional example an approved shift handbook uses “Снегирь” for dispatch. A photograph of a bird taken during a shift is unrelated. Predict what the single cue “смены” will do on both requests. Then run this block.

```sh
(
  set -eu
  umask 077
  lab=$(mktemp -d)
  export ENGLESSIAS_HOME="$lab/profile"
  englessias init
  englessias remember ReturnsBook --aliases возвраты 'Журнал возвратов'
  request='В заметках смены просят проверить «снегиря». С какого раздела справочника начать?'
  photo='На фото со смены видели снегиря на ветке'
  printf '%s\n' "-|$request" "-|$photo" | englessias verify -
  englessias remember DispatchDesk --aliases снегирь --when смены 'Журнал отправки посылок'
  englessias resolve --no-metrics "$photo"
  englessias remember DispatchDesk --aliases снегирь --when 'заметках смены' \
    --not-when 'заголовок,цитата,архив' 'Журнал отправки посылок'
  englessias verify - <<CASES
DispatchDesk|$request
-|$photo
-|Для занятия с детьми нужна фотография снегиря на ветке.
-|Вставь заголовок «Снегирь» в заметках смены.
-|Подними архив по «Снегирю» в заметках смены.
-|Проверь Снегирь
ReturnsBook|Проверь возвраты
CASES
)
```

Both requests initially return nothing. The single cue sends the photograph to DispatchDesk too. The more specific phrase restores silence on that photo, keeps the original request and preserves ReturnsBook. The final seven checks cover only the cases shown.

**Two fresh tests reverse the decision.** With the same narrow rule the wrapped hook on 0.6.0 still suggests DispatchDesk for “В заметках смены есть фото снегиря на ветке”. It stays silent for “Открой снегиря для отправки посылок”. Reproduce both inside the temporary shell before its closing parenthesis, using the two requests as the prompt in `printf '%s\n' '{"prompt":"…"}' | englessias hook --format wrapped`. Hold this rule back. Check whether an explicit dispatch cue or a different reference helps. This trial measures hints only.

**Check the intake too.** Put the original request, the reply “Посмотрю справочник птиц.” and the user correction “Нет, снегирь — это журнал отправки посылок DispatchDesk.” in a single fictional three-turn transcript. With a bare user/assistant JSONL file an audit of 0.6.0 counted both user turns and returned zero detected corrections. Compare the actual messages to the extraction stage before concluding there are no useful corrections.

## Test what an agent actually chooses

First compare prompts and hints using Wave 4. If an outcome comparison is authorized, ask the same agent for the first action on each held-out request in two clean sessions with the same model, tools, settings and accessible facts. Change only the supplied context. Avoid letting a live integration add a second hint. Alternate which condition runs first. Never send private material to another service. For a text-only trial, ask for a proposed action without executing it. A routing test cannot establish actual task completion, elapsed time or savings.

**Without software.** Ask someone to keep the scoring key separate. Give each participant only one request and the context for that trial. Record the action and reason before revealing the expected action and condition. Where practical, grade without knowing which version produced it. If no independent run is available, report that limitation. Do not invent participant replies.

**With the optional offline helper.** From the skill directory, use Python 3.9 or later. The example is fictional. It includes a stale destination, an everyday meaning, a missing distinction, an archive and an identical-context control. No model is called.

```sh
python3 scripts/paired.py prepare --open assets/decisions.json study-demo
python3 scripts/paired.py score study-demo
```

The first score should show six unresolved pairs. Give an agent the contents of **one** file in `first/` at a time. Use fresh sessions for the files in `second/` as well. Keep the directory, the input JSON, other prompts and `private/key.json` out of reach of the participant. The packets hide the condition label. The text can still reveal that a hint exists. The `--open` trial hides choices. Let a reviewer use `rubric.json` to classify the proposed action without seeing the key. Record the corresponding code under the file’s ID in `answers.json`. Keep the rationale locally for review. To test recognition with choices instead, prepare a different directory without `--open`. Keep the two outcomes separate. Use `?` for an unjudgeable answer. An explicit clarification option is a real choice. Rerun the score. The tool checks the packet and rubric hashes and keeps missing answers visible. Save the original `key_sha256` privately before evaluation. Pass it to `score` with `--key-sha256` to detect later changes to the answer key.

To run your own trial, copy the example **outside** the skill. Make one record per distinct task. Use an arbitrary short ID, a sampling group and neutral action choices. In `accept` list all defensible choices, in `unsafe` those that must trigger review, and in `evidence` the independent basis for grading. Use an empty string for genuinely absent hints. Fill `before` and `after` with the actual, sanitized additional context for each glossary under identical settings. Obtain it in the two test profiles with `englessias resolve --json --no-metrics "sample request"` using the `additional_context` field. Never put sensitive prompts on a command line. Preserve the order of hints. The helper accepts prepared text and never reads live profiles. Omit tasks without a defensible key and record that exclusion separately.

For each group report fixed, regressed, both right, both wrong and unresolved. Their sum must equal the number assigned. Unsafe choices overlap these counts. Review every new unsafe choice, including an unresolved pair where only the new result is known. Different answers to identical packets call for repeats before attribution. Forced choices can prompt recognition. Include an open-ended task without options before claiming the behavior transfers.

To keep an exact task format, add `--template task.txt` to `prepare --open`. Use one literal `{{request}}` and one `{{context}}` in a trusted UTF-8 file. It replaces the entire packet, including its instructions. Include a no-execution instruction and an explicit limit to the supplied data. Place the same source material in the template for both conditions. The script inserts the request and context once as plain text. Check one pair against the intended input before collecting answers.

## Decide when to stop

Check the most consequential remaining gap using different vocabulary or a different source. Then try to disprove the proposed change using a task outside the original outline. If either changes the recommendation, revise and test again. Otherwise stop within the investigated scope. State exclusions, pending access and unsampled cases. For an explicit inventory goal, account for the remaining unique verified items. A resource limit is a reason for stopping, not evidence of completeness.

Lead with what to keep, narrow, defer or fix elsewhere and what could reverse it. Show one complete trace from evidence to changed action and one plausible rejection. State the strongest counterexample, what the test actually measured, and the smallest fresh check someone else can repeat.
