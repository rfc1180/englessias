# Linguistic Specification (`LINGUISTICS.md`)

Why mixed-language (native + English) and voice-dictated prompts break AI coding agents — and how `englessias` handles **8 linguistic mechanics + privacy controls** deterministically in pure Go, without hallucinating or hijacking everyday words.

This document is written for both **humans** and **AI agents** so an agent can explain any match (`englessias resolve "..." --explain --no-metrics`), tune homonym rules, or add a new language pack cleanly.

---

## Quick Examples

All examples below work out of the box with `englessias init --with-demo` (built-in EN + RU starter pack) and can be inspected with `englessias resolve "<prompt>" --explain --no-metrics`:

| Input prompt | Mechanic | Offline result (~1–5 ms, 0 API calls) |
| --- | --- | --- |
| `check post gres in kuber netes` | Voice dictation split | Adds `Kubernetes` + `PostgreSQL` |
| `посмотри пше статус` | Wrong keyboard layout (`пше` → `git`) | Adds `Git` |
| `подними контейнер в докере и проверь пост гре` | Inflection + dictation split | Adds `PostgreSQL` + `Docker` |
| `почисти кэш в редисе` vs `нужен кэш наличкой` | Context-aware homonym | Adds `Cache` + `Redis` for dev; stays silent (**0 tokens**) on everyday cash |
| `write a short release checklist` | Clean prompt | Stays silent (**0 tokens**) |

Add custom terms for any language (Spanish, German, Japanese, workspace slang) via `englessias remember` or `englessias import -`, or plug in a new `LanguagePack` (see below).

---

## The First Principle: Asymmetric Language Friction

An English-speaking developer operates in a **single language**: spoken intent, CLI names, code symbols, documentation, and LLM weights all share English morphology (minimal inflection, single script).

A non-English developer operates across **three overlapping layers simultaneously**:
1. Native language with rich morphology (cases, gender, plural, derivational adjectives, diminutives, aspect prefixes, reflexive forms).
2. English technical terms, acronyms, and tool names.
3. **Mixed-script code-switching (`PRы`, `JSом`, `TSом`) + speech-to-text (STT) noise (`пост гре`, `кубер нетис`).**

As a result, a single short tool name (`git`, `api`, `k8s`, `pg`, `pr`) explodes into dozens of surface forms that break exact search and mislead LLMs into expensive tool-call loops or wrong assumptions.

---

## Linguistic Mechanics & Privacy Controls Handled by `englessias`

> Concrete examples below use the built-in Russian + English language packs; the same matching pipeline and pluggable `LanguagePack` interface work for any native language + English (ES, DE, JA, UK, PL, etc.).

### 1. Inflections, Derivational Adjectives, Diminutives & Mixed-Script Tokens (Strictly From the End)
- **Noun/verb inflections:** `Docker → докером / докере / докера`, `PostgreSQL → постгреса / постгресе`, `Deploy → деплоить / задеплоил / задеплоиться / deploying`, `Push → пушнул / запушь`, `Webhook → webhooks`, `Repository → repositories`.
- **Derivational adjectives & diminutives (strictly end-only, never front-chopped):**
  - `-овск`/`-евск` + full RU adj cases (min stem ≥ 3): `гитхабовских → гитхаб`, `постгресовскую → постгрес`.
  - `-ов`/`-ев` + full RU adj cases (min stem ≥ 3): `гитовая → гит`, `бэкендовый → бэкенд`, `продовый → прод`.
  - `-ск` + full RU adj cases (min stem ≥ 4): `докерский → докер`, `питонский → питон` (protects 3-rune roots like `русский`).
  - `-н` + full RU adj cases (min stem ≥ 4): `куберной / куберного → кубер`.
  - Diminutives `-шка/-шку/-шки/-шкой/-шек` (min stem ≥ 3): `бдшка → бд`, `PGшка → PG`.
  - Diminutives `-ик/-ика/-ику/-иком/-ики` (min stem ≥ 4): `скриптик → скрипт`, `докерик → докер` (protects `логика`, `кубик`, `физика`, `топик`).
  - Adjectives never trigger aspect-prefix stripping (`подробный`, `бэкендовый`, `продовый` are never front-chopped).
- **Mixed-script tokens (Latin root + native suffix):** `PRы`, `PRов`, `PGшка`, `JSом`, `TSом` split `^([a-z][a-z0-9]{1,20})([а-я]{1,8})$`; if the Cyrillic tail is a valid RU inflectional/derivational/verbal suffix (`IsRuSuffix`), the Latin root (len ≥ 2) matches strictly against exact lexicon keys while enforcing `when`/`not_when` context.
- **Implementation:** `internal/linguistics/lang.go`, `internal/matcher/matcher.go`.

### 2. Phonetic Cross-Script Transliteration (e.g., Cyrillic ↔ Latin)
- **Examples:** `кэш / кеш ↔ Cache`, `хром ↔ Chrome`, `гитхаб ↔ GitHub`, `оус ↔ Auth`, `хед / хэд ↔ Head`, `тайп ↔ Type`, `постгрес ↔ PostgreSQL`, `докер ↔ Docker`, `пайплайн ↔ pipeline`, `файрбейз ↔ firebase`.
- **Rule:** Both scripts are NFC-normalized, folded, and reduced to a shared **phonetic skeleton** while handling English digraphs (`ch`, `chr`, `th`, `ph`, `ea`, magic-`e`), protecting `ch` before `c → k` and compound `t+h` boundaries (`github`). Restricted to cross-script pairs to eliminate same-script collisions (`cloud` never matches `Claude`).
- **Implementation:** `internal/linguistics/phonetics.go` (`NormalizeText`, `PhoneticSkeleton`).

### 3. Context-Aware Homonyms & Cross-Language False Friends
- **Examples:**
  - `док` + (`контейнер`, `образ`, `порт`, `docker`) → **Docker** (suppressed near `документ`, `документация`)
  - `пр` / `pr` / `PRы` + (`гит`, `ветка`, `мерж`) → **Pull Request** (suppressed near `пиар`, `маркетинг`, `реклама`)
  - `редис` + (`кэш`, `ключ`, `очередь`, `сервер`) → **Redis** (suppressed near `салат`, `овощ`)
  - `кэш` → **Cache** (suppressed near `деньги`, `нал`, `оплата`)
  - `хед` + (`гит`, `коммит`, `http`) → **Head**; `тайп` + (`типизация`, `typescript`, `схема`) → **Type**
- **Rule:** Ambiguous terms define `when` and/or `not_when` guards matched by **exact stemmed-token intersection** and cross-script phonetic context lookup, plus word boundaries for multi-word phrases. Unambiguous aliases (`docker`, `докер`, `pull request`, Latin `mcp`) bypass entry-level `when` while still respecting `not_when`. Use `--explain` to inspect exact acceptance and rejection reasons (`not_when:<kw>`, `missing_when`).
- **Implementation:** `internal/matcher/matcher.go` (`matchCtx.passesContextReason`, `matchCtx.kwInContext`).

### 4. Voice Dictation Glues, Splits & Spoken English Acronyms
- **Preposition glues:** STT often merges short prepositions (`в`, `с`, `к`, `по`, `на`) onto foreign words: `"в докер"` → `"вдокер"`, `"с redis"` → `"sredis"`. Because trimming the *beginning* of a word is riskier than stripping a suffix from the *end*, glued matches are always flagged `soft=true` (`(check context)`).
- **Term splits:** STT breaks unfamiliar technical words apart: `"кубер нетис"` → `Kubernetes`, `"пост гре"` → `PostgreSQL`, `"веб хук"` → `Webhook`. Adjacent 2-word and 3-word combinations are checked directly, stemmed, and phonetically.
- **Spoken / spelled-out English acronyms:** 2–5 adjacent spoken Cyrillic letter names assemble into ASCII acronyms (`эс кью эль → sql`, `эс эс эйч → ssh`, `ди эн эс → dns`, `си эл ай → cli`, `ай ди и → ide`) and match strictly against exact/joined lexicon keys with `passesContext` enforced.

### 5. Bounded Typo Tolerance (Damerau-Levenshtein) & Everyday-Word Shield
- **Examples:** `кубернетси` → `Kubernetes`, `постгрсе` → `PostgreSQL`, `постгреесм` → `PostgreSQL`.
- **Rule:** Max 1 edit (including adjacent transposition) for 5–7 rune words; max 2 edits for 8+ rune words (both query token and lexicon form must be ≥ 5 runes). Short 5-rune words must share the first rune, best confidence per term is kept across all aliases, URLs/file paths are excluded, and common words/verbs (including their stems) are shielded.
- **Russian everyday-word Bloom filter (`internal/linguistics/ruwords.bin`):** ~1% false-positive Bloom filter built strictly from the intersection of two MIT-licensed public datasets — `danakt/russian-words` (`russian.txt`, MIT) and `hermitdave/FrequencyWords` (`content/2018/ru/ru_full.txt`, MIT, `freq >= 5`, 237,989 inflected Russian word forms, zero plaintext stored). Shields real Russian words from fuzzy typo, dictation-glue, aspect-prefix, and embedded-substring misfires. Reproducible via `go run ./internal/linguistics/ruwordsgen --dict russian.txt --freq ru_full.txt --min-freq 5`.
- **Forward Russian declension (`internal/linguistics/ruforms.go`):** generates full singular/plural case forms for Russian names (`-й`, `-ь`, `-ка`, fleeting vowels, `-ий`, verb-like names) while skipping real imperative verbs (`делай`, `читай`).

### 6. Wrong Keyboard Layout (e.g., QWERTY ↔ ЙЦУКЕН)
- **Examples:** `пше` → `git`, `л8ы` → `k8s`, `r8c` → `к8с`, `{hjv` → `хром`, `,'r` → `бэк`, `dt,` → `веб`.
- **Rule:** Raw whitespace tokens (preserving punctuation keys `, . ; ' [ ] { } :` that map to Cyrillic letters `б ю ж э х ъ`) are checked BEFORE tokenization strips punctuation, while skipping normal words followed by ordinary sentence punctuation (`keys.`, `test,`) and common short ASCII abbreviations (`ltd`, `org`). Checked strictly against exact/stemmed lexicon keys (zero fuzzy chaining).
- **Implementation:** `internal/linguistics/layout.go`.

### 7. Colloquial Shortenings & Workspace Slang
- **Examples:** `репа/репо` → `Repository`, `прод` → `Production`, `локалка` → `Localhost`, plus user-specific project nicknames.
- **Rule:** Stored as lightweight aliases in `~/.englessias/lexicon.json`; `englessias audit` surfaces recurring non-common terms from the user's own chats.

### 8. Orthographic, Unicode NFC & Punctuation Normalization
- **Rule:** Input is NFC-normalized (fixing macOS NFD decomposed `й` / `ё`), `ё` is folded to `е`, European diacritics are folded safely, and hyphenated/underscored/space-separated/concatenated forms (`веб-хук`, `веб_хук`, `веб хук`, `вебхук`) map identically.

### 9. Opt-In Conversational Memory & Privacy Opt-Out
- **Opt-in memory (`allow_inline_memory: false` by default):** when explicitly enabled in `config.json`, only strict start-of-line commands (`запомни: X — Y`, `добавь в словарь: X -> Y`, `remember: X = Y`, `под X я имею в виду Y`, `убери из словаря X`, `forget term X`) mutate `lexicon.json`, and newly added terms are never echoed back in the same turn.
- **Opt-out:** `"не запоминай"`, `"не сохраняй"`, `"don't remember"`, `"no lexicon"` disables lexicon hints and memory for that turn.
- **Privacy guard:** prompts or lexicon fields containing emails, API keys, JWTs, SSH/private keys, passwords, formatted phone numbers, card numbers, or tax IDs are rejected by `internal/privacy/privacy.go`.

---

## Adding a New Language Pack (UK, PL, DE, ES, etc.)

Implement `linguistics.LanguagePack` in `internal/linguistics/`:
- `Name() string` — ISO language code (e.g. `"de"`, `"es"`, `"uk"`).
- `StemFromEnd(word string) []string` — end-only suffix-stripping rules keeping safe minimum stems.
- `IsCommonWord(word string) bool` — top frequent everyday words excluded from fuzzy matches.
- `IsCommonVerb(word string) bool` — optional everyday inflected verb filter.

Register it via `linguistics.RegisterPack(...)` (or in `packs` in `internal/linguistics/lang.go`) and add regression tests in `internal/matcher/matcher_test.go`.
