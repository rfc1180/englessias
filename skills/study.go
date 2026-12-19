// Package skills provides the embedded, offline agent study kit.
package skills

import "embed"

// Study includes only the reviewed files distributed with the skill.
//
//go:embed englessias/SKILL.md englessias/scripts/review.py englessias/scripts/cycle.py englessias/scripts/rounds.py
//go:embed englessias/references/modes.md englessias/references/modes.ru.md
//go:embed englessias/assets/decisions.json
//go:embed englessias/references/start.md englessias/references/start.ru.md
//go:embed englessias/references/field-study.md englessias/references/setup.md englessias/references/study.ru.md
//go:embed englessias/references/choose.en.md englessias/references/discover.en.md
//go:embed englessias/references/choose.md englessias/references/discover.md englessias/references/workflow.md
//go:embed englessias/scripts/paired.py englessias/scripts/study.py englessias/scripts/guide.py englessias/scripts/selftest.py
var Study embed.FS
