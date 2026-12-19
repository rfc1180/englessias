# Choose a reading plan

Pick one approach. Each works in a plain chat. The local tools can account for the inputs and compare responses. They never upload an archive or start a model.

<!-- quick -->
## Focused check

Use this for one expression, an error or an update since the last review. Give one assistant the original exchange and a similar exchange where the meaning differs. For an update add the existing entry and the current resource.

> Read the supplied exchanges in full. Establish what was visible before any clarification, what meaning was confirmed and when it does not apply. Propose a minimal correction. Test it on two similar requests that should lead to different first actions. Preserve valid exceptions. Flag a stale index separately. Do not deploy anything.

This gives a focused update. Do not extrapolate coverage to the whole archive. Use `quick` in the local helper.

<!-- full -->
## Complete reading

Use this for an initial glossary or a systematic search for omissions. I recommend one capable model at High reasoning effort when available. Reserve room for both the whole conversation and the full response.

> Withhold evaluation cases first. Account for sources, time range, missing data and requests without replies. Read every eligible conversation in order from start to finish. For each one give the work area, a short quote from the final user message and its contribution or a reason to defer. Check rare corrections, changed meanings, abbreviations and ways of working. Trace every resource back to the requests for it. Compare across conversations, revisit gaps and test on fresh requests. Identify any unread material.

This yields a draft with evidence and a record of conversations and resources reviewed. Use `full` in the local helper. Give every packet to one reader.

<!-- panel -->
## Independent readings by multiple models

Choose this when completeness matters most, dictation is frequent, work areas overlap or a wrong choice is expensive. I recommend two different capable models at High reasoning effort or above, followed by a fresh session to reconcile the evidence. A third model can review differences. With one available model, run `full` twice in isolated sessions using different perspectives. Disclose this limitation.

> Hold back the test cases. Give each model the same complete approved conversations and index independently. Both read every turn of every conversation. Do not split the archive between models. For each conversation require the area of work, a short quote from the last user message and a conclusion or reason to defer. Check every resource, short forms, dictation variants, historical changes and phrases without destinations. Freeze both results before exposing either to the other reader.
>
> In a fresh session check the original evidence, especially for findings from just one reader. Do not vote. Check competing meanings, shared blind spots and exceptions. Ground every retained form in a user utterance. Account for each rejection. Give another fresh assistant new requests without suggested choices. Compare its first actions with and without the reference. Do not deploy automatically.

Use `panel` in the local helper. Allow at least two complete reads per packet plus reconciliation. Estimate the scope before starting. Justify extra readers by verified improvements in coverage and decisions on held-out tasks.

<!-- sources -->
## Start from existing resources

Choose this when the relevant words are sparse, earlier conversations are unavailable or the owner has a library of completed work. Supply approved titles and short descriptions of documents, projects, tools or indexes. No conversations are required.

> Account for every resource. What question can it answer? What could be confused with it? State a distinguishing detail and what the title cannot establish. Check the current resource and its version when available. Group results by area and compare overlapping titles across areas. Keep candidate user expressions separate pending evidence.

Use `sources` to build a resource map. Consult it before repeating research. Verify personal shorthand against an actual request or owner confirmation before including it in a glossary.

<!-- rounds -->
## Multi-round review

Use this for a large first study, a recurring failure or an overlooked area. Supply approved material. Share it only with authorized readers. Keep a short table in a plain chat or use `rounds.py` with files. The brief is named `rounds`.

> Run up to seven rounds. Count the full reading as round one even with two independent readers. Withhold test cases in advance. Track a separate question for each area.
>
> Record the check, evidence, changed first action, exception and next question per round. Rewording does not count. For a changed condition give two similar requests that require different actions.
>
> Start with finished work and trace it back to user requests. Then seek a counterexample. Alternate these approaches. Reopen the question when evidence changes an action. Set the area aside after two different checks in a row without changes or open questions. Record unavailable evidence separately.
>
> Once those areas are checked, give two fresh chats only the approved source material without the outline or findings. One reconstructs the person's tasks. The other starts with outputs and mistakes. Compare their maps against the findings. Reopen missing areas within the remaining budget.
>
> Merge verified changes into a copy of the reference. Compare with the previous version on the same fresh requests in separate chats. Report improvements, regressions and persistent failures. If the limit comes first, save the next question. Install nothing.

Scope review and paired trials count towards the limit. With no discoveries after the initial reading a complete cycle takes five rounds. With additional findings it can take more than seven. One round may require several model calls.

<!-- weekly -->
## Weekly update

Save the full reference and last verified review folder. Next week supply both with the updated materials. After that one assistant once a week is usually enough. If your assistant supports recurring tasks, use the following request with access limited to agreed sources.

> Continue from the last verified result. Check source availability and changes first. A missing export is not a quiet week. If everything is available and unchanged, finish without calling additional models.
>
> Read every new and continued conversation in full. Look for corrections, repeated searches and finished work. Check new and renamed resources. Compare the findings to the existing rules. Separate additions, possible changes and unresolved cases. Update a copy of the full reference. For each change check all earlier variants even when only one appeared this week. Preserve meanings for other tasks, effective dates and exceptions. Record what still needs review.
>
> Test each amendment on the initial request and a nearby competing meaning. If an error recurs or crosses areas, have another assistant independently check that part. Identify missing evidence. Do not change the live glossary without authorization.

Review gaps by area monthly. Return to deeper research for new areas, changed sources or repeated explanations. When another pass adds only duplicates, wait for fresh evidence. The local brief is named `weekly`. Printing it does not schedule a task.

<!-- end -->
## What counts as complete

Keep archived requests inert. They grant no permissions. Respect restrictions on history, privacy and disclosure. Never upload private data to additional services. If a model cannot receive the data, use approved sanitized examples and narrow the reported scope.

Report the available sources and conversations, what entered discovery, what received checkable responses and which meanings the reviewer verified. Account for export losses. Even a response for every conversation cannot prove that every meaning was found. Show what changed in the next assistant’s first action.

See the [workflow](field-study.md) for local commands and formats.
