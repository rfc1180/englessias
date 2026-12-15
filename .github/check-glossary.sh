#!/usr/bin/env bash
# Run the README examples with no user data. Pass a freshly built or unpacked CLI.
set -euo pipefail
bin=${1:?expected path to englessias}
demo=$(mktemp -d)
trap 'rm -rf -- "$demo"' EXIT
export ENGLESSIAS_HOME="$demo"

"$bin" init
"$bin" remember PostHog --ref https://posthog.com/docs "Product analytics"
"$bin" verify - <<'PROMPTS'
PostHog|events in PostHog
PostHog|check the post hog events
PostHog|проверь пост хог
PostHog|проверь постхог
PostHog|события в постхоге
PostHog|posthgo
-|post hoc analysis
-|post a job
-|напиши заметку
-|summary
PROMPTS
result=$(printf '%s\n' '{"hook_event_name":"UserPromptSubmit","prompt":"check the post hog events"}' | "$bin" hook --format wrapped)
[[ "$result" == *'"hookEventName":"UserPromptSubmit"'* && "$result" == *'PostHog — Product analytics [https://posthog.com/docs]'* ]]
[[ "$(printf '%s\n' '{"hook_event_name":"UserPromptSubmit","prompt":"post hoc analysis"}' | "$bin" hook --format wrapped)" == '{}' ]]
"$bin" remember BlueFin --not-when tuna "Settlement worker"
printf '%s\n' 'BlueFin|run blue fin again' '-|buy me a blue fin tuna' | "$bin" verify -
"$bin" audit --full --uncovered --all-turns --control-cues --sample-utterances 10 --json > /dev/null
"$bin" scan --uncovered --json > /dev/null
"$bin" doctor --check-refs --check-guards --json > /dev/null
