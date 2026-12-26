// Package linguistics provides Unicode normalization, pluggable language morphology packs,
// phonetic RU<->EN skeletons, wrong-keyboard layout conversion, and bounded Damerau-Levenshtein.
package linguistics

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// LanguagePack defines pluggable suffix stemming and common-word stop lists for a language.
type LanguagePack interface {
	Name() string
	StemFromEnd(word string) []string
	IsCommonWord(word string) bool
	IsCommonVerb(word string) bool
}

var (
	packsMu sync.RWMutex
	packs   = map[string]LanguagePack{"ru": ruPack{}, "en": enPack{}}
)

// RegisterPack registers a custom language morphology pack.
func RegisterPack(pack LanguagePack) {
	if pack == nil || pack.Name() == "" {
		return
	}
	packsMu.Lock()
	packs[strings.ToLower(pack.Name())] = pack
	packsMu.Unlock()
}

// GetPack returns the language pack for code (e.g. "ru", "en"), or nil if unregistered.
func GetPack(code string) LanguagePack {
	packsMu.RLock()
	p := packs[strings.ToLower(code)]
	packsMu.RUnlock()
	return p
}

func defaultLangs(langs []string) []string {
	if len(langs) == 0 {
		return []string{"ru", "en"}
	}
	return langs
}

// WordSet converts whitespace-separated words into a fast lookup set.
func WordSet(s string) map[string]bool {
	fields := strings.Fields(s)
	m := make(map[string]bool, len(fields))
	for _, w := range fields {
		m[w] = true
	}
	return m
}

type nfdPair struct{ base, mark rune }

var nfdCompose = map[nfdPair]rune{
	{'и', '\u0306'}: 'й', {'е', '\u0308'}: 'ё',
	{'a', '\u0300'}: 'à', {'a', '\u0301'}: 'á', {'a', '\u0302'}: 'â', {'a', '\u0303'}: 'ã', {'a', '\u0308'}: 'ä', {'a', '\u030a'}: 'å',
	{'e', '\u0300'}: 'è', {'e', '\u0301'}: 'é', {'e', '\u0302'}: 'ê', {'e', '\u0308'}: 'ë',
	{'i', '\u0300'}: 'ì', {'i', '\u0301'}: 'í', {'i', '\u0302'}: 'î', {'i', '\u0308'}: 'ï',
	{'o', '\u0300'}: 'ò', {'o', '\u0301'}: 'ó', {'o', '\u0302'}: 'ô', {'o', '\u0303'}: 'õ', {'o', '\u0308'}: 'ö',
	{'u', '\u0300'}: 'ù', {'u', '\u0301'}: 'ú', {'u', '\u0302'}: 'û', {'u', '\u0308'}: 'ü',
	{'y', '\u0301'}: 'ý', {'y', '\u0308'}: 'ÿ', {'n', '\u0303'}: 'ñ', {'n', '\u0301'}: 'ń',
	{'c', '\u0327'}: 'ç', {'c', '\u0301'}: 'ć', {'c', '\u030c'}: 'č',
	{'s', '\u0301'}: 'ś', {'s', '\u030c'}: 'š', {'s', '\u0327'}: 'ş',
	{'z', '\u0301'}: 'ź', {'z', '\u0307'}: 'ż', {'z', '\u030c'}: 'ž', {'g', '\u0306'}: 'ğ',
}

var latinFoldMap = func() map[rune]string {
	m := map[rune]string{'ß': "ss", 'æ': "ae", 'œ': "oe"}
	for _, grp := range strings.Fields("a:àáâãäåāăą c:çćĉċč d:đď e:èéêëēĕėęě g:ĝğġģ h:ĥħ i:ıìíîïĩīĭįİ j:ĵ k:ķ l:łĺļľŀ n:ñńņň o:øòóôõöōŏő r:ŕŗř s:śŝşšș t:ţťŧț u:ùúûüũūŭůűų w:ŵ y:ýÿŷ z:źżž") {
		target, chars, _ := strings.Cut(grp, ":")
		for _, r := range chars {
			m[r] = target
		}
	}
	return m
}()

func basicLower(text string) bool {
	for _, r := range text {
		if r < utf8.RuneSelf {
			if 'A' <= r && r <= 'Z' {
				return false
			}
		} else if r < 'а' || r > 'я' {
			// Includes ё, combining marks and non-Russian scripts.
			return false
		}
	}
	return true
}

// NormalizeText performs NFD->NFC folding (including macOS Cyrillic й/ё), lowercasing, and ё->е folding.
func NormalizeText(text string) string {
	if text == "" || IsASCII(text) {
		return strings.ToLower(text)
	}
	// Most internal calls are on already normalized tokens. A mixed word
	// containing only lowercase basic Cyrillic and ASCII needs no folding.
	if basicLower(text) {
		return text
	}
	runes := []rune(text)
	var b strings.Builder
	b.Grow(len(text))
	for i := 0; i < len(runes); i++ {
		r := unicode.ToLower(runes[i])
		if i+1 < len(runes) && unicode.Is(unicode.Mn, runes[i+1]) {
			if composed, ok := nfdCompose[nfdPair{r, runes[i+1]}]; ok {
				r, i = composed, i+1
			}
		}
		if r == 'ё' {
			r = 'е'
		}
		b.WriteRune(r)
	}
	return b.String()
}

// LatinFold folds European diacritics and special Latin letters to plain lowercase ASCII.
func LatinFold(word string) string {
	var b strings.Builder
	b.Grow(len(word))
	for _, r := range word {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r == '\u0130' {
			b.WriteByte('i')
		} else if repl, ok := latinFoldMap[unicode.ToLower(r)]; ok {
			b.WriteString(repl)
		} else {
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

func isASCIILetter(r rune) bool { return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') }

// IsASCII reports whether every byte in s is < 0x80.
func IsASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
}

// HasLatin reports whether s contains at least one ASCII letter [a-zA-Z].
func HasLatin(s string) bool { return strings.ContainsFunc(s, isASCIILetter) }

// HasCyrillic reports whether s contains at least one Cyrillic rune (\u0400-\u04FF).
func HasCyrillic(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x0400 && r <= 0x04FF })
}

// IsCrossScript returns true strictly when one side is pure Cyrillic and the other is pure Latin.
func IsCrossScript(aLat, aCyr, bLat, bCyr bool) bool {
	return (aCyr && !aLat && bLat && !bCyr) || (aLat && !aCyr && bCyr && !bLat)
}

func isTokenCoreRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// Tokenize extracts Unicode word tokens matching [^\W_]+(?:[-_][^\W_]+)* without regex overhead.
func Tokenize(s string) []string {
	runes := []rune(s)
	var out []string
	for i := 0; i < len(runes); {
		if !isTokenCoreRune(runes[i]) {
			i++
			continue
		}
		start := i
		for i < len(runes) && isTokenCoreRune(runes[i]) {
			i++
		}
		for i+1 < len(runes) && (runes[i] == '-' || runes[i] == '_') && isTokenCoreRune(runes[i+1]) {
			for i++; i < len(runes) && isTokenCoreRune(runes[i]); i++ {
			}
		}
		out = append(out, string(runes[start:i]))
	}
	return out
}

// StemVariants returns suffix-stripped stem candidates strictly from word END across active languages.
func StemVariants(word string, languages []string) []string {
	w := NormalizeText(word)
	var out []string
	var seen map[string]bool
	for _, lang := range defaultLangs(languages) {
		if pack := GetPack(lang); pack != nil {
			for _, cand := range pack.StemFromEnd(w) {
				if cand != "" && cand != w && !seen[cand] {
					if seen == nil {
						seen = make(map[string]bool, 4)
					}
					seen[cand], out = true, append(out, cand)
				}
			}
		}
	}
	return out
}

func anyPack(languages []string, pred func(LanguagePack) bool) bool {
	for _, lang := range defaultLangs(languages) {
		if pack := GetPack(lang); pack != nil && pred(pack) {
			return true
		}
	}
	return false
}

// IsCommonWord returns true if word is an ordinary frequent word that must not trigger fuzzy matching.
func IsCommonWord(word string, languages []string) bool {
	w := NormalizeText(word)
	return enCommonWords[w] || anyPack(languages, func(p LanguagePack) bool { return p.IsCommonWord(w) })
}

// IsRuImperativeVerb reports whether word is a common Russian imperative verb ending in -й
// (e.g. "делай", "читай", "думай"), distinguishing verbs from nouns/names like "шопифай" or "случай".
func IsRuImperativeVerb(word string) bool {
	if !isPureRuLetters(word) || !strings.HasSuffix(word, "й") {
		return false
	}
	for _, suf := range []string{"ай", "яй", "ей", "уй", "ируй"} {
		if root, ok := strings.CutSuffix(word, suf); ok && utf8.RuneCountInString(root) >= 3 {
			if ruCommonVerbRoots[root] {
				return true
			}
			found := false
			stripRuPrefixes(root, 2, func(s string) { found = found || ruCommonVerbRoots[s] })
			if found {
				return true
			}
		}
	}
	return false
}

// IsCommonVerb returns true if word is recognized as a common verb by an active language pack.
func IsCommonVerb(word string, languages []string) bool {
	w := NormalizeText(word)
	return anyPack(languages, func(p LanguagePack) bool { return p.IsCommonVerb(w) })
}

// IsCommonVerbOrWord returns true if word is an everyday word or common prefixed Russian verb.
func IsCommonVerbOrWord(word string, languages []string) bool {
	w := NormalizeText(word)
	return enCommonWords[w] || anyPack(languages, func(p LanguagePack) bool { return p.IsCommonWord(w) || p.IsCommonVerb(w) })
}

// ---- Russian morphology pack ----

// RuGluePrefixes are common Russian prepositions that often glue onto words in voice dictation.
var RuGluePrefixes = strings.Fields("во в со с ко к на по об о из от до у")

var (
	ruNounEndings          = strings.Fields("иями ями ами ого его ому ему ыми ими ою ею ой ей ом ем ов ев ам ям ах ях ия ие ий ию ии ый ая яя ое ее ые у ю а я е и ы о ь")
	ruShortNounCaseEndings = WordSet("а я у ю е и ы о ой ей ом ем ов ев ам ям ами ями ах ях")
	ruVerbEndings          = strings.Fields("ировать ировал ировала ировали ируем ирует ируй овать овал овала овали уем ует уй ывать ывал ывала ывали ываю ывает ываем ивать ивал ивала ивали иваю ивает иваем нуть нула нули нул нем нет ни нешь айте уйте йте ьте ите ать ять ить еть ала али ал ила или ил ела ели ел аем ает аешь ают аю ай им ит ишь ят ат ем ет ешь енный анный ена ено ены ен ана ано аны ан")
	ruReflexiveEndings     = []string{"ся", "сь"}
	ruVerbPrefixes         = strings.Fields("пере под раз рас про при от за до вы по об на с")
	ruAdjCases             = strings.Fields("ого его ому ему ыми ими ою ею ый ий ой ей ая яя ое ее ые ие ую юю ым им ом ем ых их")
	ruDimShkaEndings       = strings.Fields("шками шкам шках шкой шкою шка шку шки шке шек")
	ruDimIkEndings         = strings.Fields("иками икам иках иком иков ика ику ики ике ик")
	ruDimChikEndings       = strings.Fields("чиками чикам чиках чиком чиков чика чику чики чике чик")

	ruDerivAdjBases = []struct {
		base               string
		baseRunes, minStem int
	}{
		{"овск", 4, 3}, {"евск", 4, 3}, {"ов", 2, 3}, {"ев", 2, 3}, {"ск", 2, 4}, {"ьн", 2, 4}, {"н", 1, 4},
	}

	getRuValidSuffixes = sync.OnceValue(func() map[string]bool {
		valid := make(map[string]bool, 512)
		for _, grp := range [][]string{ruNounEndings, ruDimShkaEndings, ruDimIkEndings, ruDimChikEndings} {
			for _, s := range grp {
				valid[s] = true
			}
		}
		for _, s := range ruVerbEndings {
			valid[s] = true
			for _, r := range ruReflexiveEndings {
				valid[s+r] = true
			}
		}
		for _, b := range ruDerivAdjBases {
			for _, c := range ruAdjCases {
				valid[b.base+c] = true
			}
		}
		return valid
	})

	ruCommonWords     = WordSet(`что как где кто чем чего или для при без под над про через после перед между около вместо кроме против чтобы когда тогда потом теперь сейчас здесь там тут сюда туда куда откуда почему зачем отчего потому поэтому также тоже если хотя пока ведь даже лишь только просто прямо точно вообще короче вроде кстати может нужно надо можно нельзя должен должна должно должны будет будут было были быть есть нету нет давай давайте сделай сделать сделал делай делать делаем посмотри проверь проверить найди найти покажи показать скажи сказать напиши написать возьми взять убери убрать добавь добавить поставь поставить запусти открой закрой помоги помочь объясни объясняет объяснить подумай продумай продолжай жди глянуть составить продать продал продала продали продает продаем продают продаю продайте продажа продажи продажу продаж очень много мало больше меньше лучше хуже быстро медленно сразу позже раньше снова опять всегда никогда часто редко этот этого этому этим этом эта эту этой эти этих тот того тому тем том та ту той те тех весь все всех всем вся всю сам сама само сами свой свои своих мой моя мое мои моих наш наша наше наши наших твой твоя твои ваш ваша ваши его ее их они она оно мы вы ты меня мне мной тебя тебе нас нам вас вам него нему ним них ней который которая которое которые которых какой какая какое какие каких такой такая такое такие таких другой другая другое другие других другого другому другим другом новый новая новое новые новых старый старая старое старые старых слабый слабая слабое слабые слабой слабого слабых остальной остальная остальное остальные остальных приватный приватная приватное приватные русский русская русское русские первый второй третий один одна одно одни два две три четыре пять десять половина половины половине половину половиной работа работы работе работу работает работать проект проекта проекте файл файла файле файлы файлов папка папке папку код кода коде текст текста тексте слово слова слов словах фраза фразы язык языка языке поиск поиска поиске проверка проверки анализ анализа разбора разбору разборе отчет отчета сводка сводки контекст контекста чат чата чате чаты чатов сообщение сообщения сообщений вопрос вопросы ответ ответы шаг шага шаги шагов время времени раз раза мин минута минуты час часа часов день дня дней неделя недели месяц месяца год года лет место места дело дела делу делом деле делам делами делах рука руки руку руке рукой руками вода воды воду воде водой часть части итог итоге суть сути рамках список списке данные данных пример примере примеры результат результаты ошибка ошибки ошибку проблема проблемы задача задачи задачу идея идеи мысль вывод план схема система системы сервис сервисы инструмент инструменты модель модели агент агента агенты пользователь человек люди людей ребята привет спасибо пожалуйста слушай смотри понял понятно ладно хорошо отлично круто норм супер штука вещь вещи момент случай случае вариант варианты способ формат уровень версия настройка настройки статус режим команда команды скрипт скрипты ссылка ссылки адрес адреса домен домены сайт сайты сервер серверы хост хосты порт порты клиент клиенты аккаунт профиль доступ ключ ключи пароль токен кнопка окно экран строка строки строк таблица таблицы база базы базе индекс блок блоки раздел разделы пункт пункты карточка заголовок название имя имени словарь словаря словаре сессия сессий прогресс фундамент физика математика наука энергия материя пространство закон закономерность описание лист пост поста канал канала канале книга статья история истории память памяти правка правки правку правок изменение изменения изменений причина эффект смысл качество объем просьба цель цели правило правила условие условия функция функции функцию метод метода методы модуль модуля это вот так еще уже был была возможно сколько плюс минус всего что-то как-то какой-то какая-то какое-то какие-то проч прочее прочего прочие строго кароче крч типа вобще щас чет прост наверн наверное плз пускай пусть прошу просит просить просил билет билеты билета билетом билете футбол футбола футбольный футбольном салат салата погода погоды дорога дороге магазин машина машины письмо письма деньги денег город города страна страны страница страницы страницу странице страницей архитектура архитектуры архитектуру архитектуре наоборот четко аналогично визуально определенно рынок рынка рынку рынке ключевой ключевая ключевое ключевые ключевых склейка склейки склейку склеек склеить склеили наклеить клеить клеится мир мира мире миру миром настрой настроя доки точка точки точек точку фарма фармы добро добра глаз глаза глазах глазам глазу глазки курс курса курсы курсов курсе чек чека чеки чеков чеками символ символа символы символов символу вполне бонус бонуса бонусы бонусов издеваться издеваешься вовсе апдейт апдейты попал попала попали пробка пробки пробку картошка картошки скала скалы виза визу визы девять срок срока сроки сроков прошлый прошлая прошлой прошлое прошла прошли прошло прошел стол стола столом столы гость гости гостей телеком логика логику логик логики пресет пресеты пакет пакета пакеты пакетов паркет месса мессе форма формы форму формой совет совета советы советов доска доски доску доске сжать кейс кейса кейсы кейсов кейсами бегут разбор рилс рилсы рилсов рилсах кмд диплик диплики фаундер фаундера фаундеры фаундеров долго`)
	ruCommonVerbRoots = WordSet(`кид кину кин гляд глян смотр дел вер провер сказ каз чит пис прав исправ кры откр закр сла шл бра бер жд ключ подключ отключ проб чин пуст пуск хран сохран дал удал бав добав нов обнов вед вывед луч получ пил тян дум лож став постав состав нес ход зна мог хот вид слыш говор работ иск ищ наход поним помн заб использ отправ груз скач мен замен лом пад упад леж лез леза сто сид бег лет плат куп помог объясн опис счит сравн выбер выбр настр продолж нач конч законч повто собр собер собир разобр разбер разбир разб убир убр прид уйд дойд пройд выш вош заш оста ста да взя возьм дать чист реш показ скаж найд запуск выпуск перезапуск вис завис трат вытрат кач выкач`)

	getRuCommonStems = sync.OnceValue(func() map[string]bool {
		stems := make(map[string]bool, len(ruCommonWords))
		for w := range ruCommonWords {
			wLen := utf8.RuneCountInString(w)
			if wLen < 6 || IsASCII(w) {
				continue
			}
			cutRuEndings(w, wLen, ruNounBuckets, 5, func(base, _ string) { stems[base] = true })
			cutRuEndings(w, wLen, ruAdjBuckets, 5, func(base, _ string) { stems[base] = true })
		}
		return stems
	})
)

// IsRuSuffix reports whether tail is a valid Russian inflectional, derivational,
// diminutive, or verbal suffix (used for mixed-script token splitting).
func IsRuSuffix(tail string) bool { return tail != "" && getRuValidSuffixes()[tail] }

func isPureRuLetters(s string) bool {
	return s != "" && !strings.ContainsFunc(s, func(r rune) bool { return r < 'а' || r > 'я' })
}

// RuShortVowelStem extracts the 3-rune stem of a 4-rune Russian vowel-ending word
// (e.g. "луна" -> "лун", "репа" -> "реп"), skipping common words and verbs.
func RuShortVowelStem(word string) (string, bool) {
	if utf8.RuneCountInString(word) != 4 || !isPureRuLetters(word) {
		return "", false
	}
	lr, sz := utf8.DecodeLastRuneInString(word)
	if !strings.ContainsRune("аяуюеиыоэ", lr) {
		return "", false
	}
	stem := word[:len(word)-sz]
	if ruCommonWords[word] || ruCommonWords[stem] || (ruPack{}).IsCommonVerb(word) {
		return "", false
	}
	return stem, true
}

// RuSplitShortNounInflection splits a 4..6-rune pure-Cyrillic inflected token into its
// 3-rune stem if its tail is a valid Russian noun case ending.
func RuSplitShortNounInflection(word string) (string, bool) {
	rl := utf8.RuneCountInString(word)
	if rl < 4 || rl > 6 || !isPureRuLetters(word) {
		return "", false
	}
	// Advance past first 3 runes to locate the byte boundary of stem3.
	pos := 0
	for i := 0; i < 3; i++ {
		_, sz := utf8.DecodeRuneInString(word[pos:])
		pos += sz
	}
	stem, end := word[:pos], word[pos:]
	if !ruShortNounCaseEndings[end] {
		return "", false
	}
	return stem, true
}

func stripRuPrefixes(root string, minRem int, yield func(string)) {
	rLen := utf8.RuneCountInString(root)
	for _, pref := range ruVerbPrefixes {
		if rest, ok := strings.CutPrefix(root, pref); ok && rLen-utf8.RuneCountInString(pref) >= minRem {
			yield(rest)
		}
	}
}

// A suffix must share the last byte with the token. Keep the original
// precedence inside a bucket and still compare the complete suffix.
type endingBuckets [256][]string

func bucketEndings(endings []string) *endingBuckets {
	var b endingBuckets
	for _, end := range endings {
		last := end[len(end)-1]
		b[last] = append(b[last], end)
	}
	return &b
}

var (
	ruNounBuckets    = bucketEndings(ruNounEndings)
	ruAdjBuckets     = bucketEndings(ruAdjCases)
	ruVerbBuckets    = bucketEndings(ruVerbEndings)
	ruDimShkaBuckets = bucketEndings(ruDimShkaEndings)
	ruDimIkBuckets   = bucketEndings(ruDimIkEndings)
)

func cutRuEndings(w string, wLen int, endings *endingBuckets, minStem int, fn func(base, end string)) {
	if w == "" || wLen <= minStem {
		return
	}
	for _, end := range endings[w[len(w)-1]] {
		if base, ok := strings.CutSuffix(w, end); ok && wLen-utf8.RuneCountInString(end) >= minStem {
			fn(base, end)
		}
	}
}

type ruPack struct{}

func (ruPack) Name() string                  { return "ru" }
func (ruPack) IsCommonWord(word string) bool { return ruCommonWords[word] || getRuCommonStems()[word] }

// RuStemFromEnd strips Russian noun/adjective/verb inflections strictly from the end (min stem >= 3 runes).
func RuStemFromEnd(word string) []string { return (ruPack{}).StemFromEnd(NormalizeText(word)) }

func (ruPack) StemFromEnd(w string) []string {
	wLen := utf8.RuneCountInString(w)
	if IsASCII(w) || wLen < 4 {
		return nil
	}
	var stems []string
	seen := make(map[string]bool, 8)
	add := func(cand string) {
		if utf8.RuneCountInString(cand) >= 3 && cand != w && !seen[cand] {
			seen[cand], stems = true, append(stems, cand)
		}
	}
	stripVerbBase := func(bw string) (matched bool) {
		cutRuEndings(bw, utf8.RuneCountInString(bw), ruVerbBuckets, 3, func(root, end string) {
			matched = true
			add(root)
			if lr, _ := utf8.DecodeLastRuneInString(root); (strings.HasPrefix(end, "и") || strings.HasPrefix(end, "е") || end == "ят" || end == "йте") && strings.ContainsRune("аеоуяэ", lr) {
				add(root + "й")
			}
		})
		return matched
	}
	cutRuEndings(w, wLen, ruNounBuckets, 3, func(base, _ string) {
		add(base)
		if lr, sz := utf8.DecodeLastRuneInString(base); utf8.RuneCountInString(base) >= 4 && (lr == 'с' || lr == 'з') {
			add(base[:len(base)-sz])
		}
	})
	hadDerivAdj := false
	if lastR, _ := utf8.DecodeLastRuneInString(w); wLen >= 5 && strings.ContainsRune("оуиюйяемх", lastR) {
		for _, adjCase := range ruAdjCases {
			if adjStem, ok := strings.CutSuffix(w, adjCase); ok {
				adjLen := utf8.RuneCountInString(adjStem)
				for _, b := range ruDerivAdjBases {
					if base, ok2 := strings.CutSuffix(adjStem, b.base); ok2 && adjLen-b.baseRunes >= b.minStem {
						if b.base == "н" && strings.HasPrefix(adjCase, "и") {
							if lr, _ := utf8.DecodeLastRuneInString(base); strings.ContainsRune("аеоуыэюяи", lr) {
								continue
							}
						}
						hadDerivAdj = true
						add(base)
					}
				}
			}
		}
	}
	if strings.Contains(w, "ш") {
		cutRuEndings(w, wLen, ruDimShkaBuckets, 3, func(base, _ string) { add(base) })
	}
	if strings.Contains(w, "ик") {
		cutRuEndings(w, wLen, ruDimIkBuckets, 4, func(base, _ string) { add(base) })
	}
	hadVerb := stripVerbBase(w)
	if wLen >= 6 {
		for _, refl := range ruReflexiveEndings {
			if base, ok := strings.CutSuffix(w, refl); ok && stripVerbBase(base) {
				hadVerb = true
			}
		}
	}
	if wLen >= 5 && !hadDerivAdj {
		lr, sz := utf8.DecodeLastRuneInString(w)
		if lr == 'и' || lr == 'ю' {
			imp := w[:len(w)-sz]
			if lastImp, _ := utf8.DecodeLastRuneInString(imp); strings.ContainsRune("аеоуяэ", lastImp) {
				add(imp + "й")
			}
		}
	}
	if !hadVerb && wLen >= 4 {
		if base, ok := strings.CutSuffix(w, "с"); ok {
			add(base)
		}
	}
	return stems
}

// RuAspectVerbStems strips Russian verbal aspect prefixes (за-, по-, пере-, etc.) from
// conjugated loanword verbs (e.g. "задеплоил" -> "деплой", "запушь" -> "пуш").
// Used ONLY at query time against exact unprefixed lexicon keys (never for indexing stems)
// so distinct prefixed verbs with the same root can never collide.
func RuAspectVerbStems(word string) []string {
	w := NormalizeText(word)
	wLen := utf8.RuneCountInString(w)
	if IsASCII(w) || wLen < 5 || (ruPack{}).IsCommonWord(w) || (ruPack{}).IsCommonVerb(w) {
		return nil
	}
	var stems []string
	seen := make(map[string]bool, 4)
	add := func(cand string) {
		if utf8.RuneCountInString(cand) >= 3 && cand != w && !seen[cand] {
			seen[cand], stems = true, append(stems, cand)
		}
	}
	stripPrefixedVerb := func(bw string) {
		cutRuEndings(bw, utf8.RuneCountInString(bw), ruVerbBuckets, 3, func(root, end string) {
			stripRuPrefixes(root, 3, add)
			if lr, _ := utf8.DecodeLastRuneInString(root); (strings.HasPrefix(end, "и") || strings.HasPrefix(end, "е") || end == "ят" || end == "йте") && strings.ContainsRune("аеоуяэ", lr) {
				stripRuPrefixes(root+"й", 3, add)
			}
		})
	}
	stripPrefixedVerb(w)
	if wLen >= 6 {
		for _, refl := range ruReflexiveEndings {
			if base, ok := strings.CutSuffix(w, refl); ok {
				stripPrefixedVerb(base)
			}
		}
	}
	lr, sz := utf8.DecodeLastRuneInString(w)
	if lr == 'й' && !strings.HasSuffix(w, "ый") && !strings.HasSuffix(w, "ий") {
		stripRuPrefixes(w, 3, add)
	} else if lr == 'ь' || lr == 'и' || lr == 'у' || lr == 'ю' {
		imp := w[:len(w)-sz]
		stripRuPrefixes(imp, 3, add)
		if lastImp, _ := utf8.DecodeLastRuneInString(imp); (lr == 'и' || lr == 'ю') && strings.ContainsRune("аеоуяэ", lastImp) {
			stripRuPrefixes(imp+"й", 3, add)
		}
	}
	return stems
}

// RuIsCommonVerb returns true if word is an everyday (possibly prefixed/reflexive) Russian verb.
func RuIsCommonVerb(word string) bool { return (ruPack{}).IsCommonVerb(NormalizeText(word)) }

func (ruPack) IsCommonVerb(w string) bool {
	wLen := utf8.RuneCountInString(w)
	if wLen < 4 {
		return false
	}
	if ruCommonWords[w] {
		return true
	}
	bases := []string{w}
	if wLen >= 6 {
		for _, refl := range ruReflexiveEndings {
			if base, ok := strings.CutSuffix(w, refl); ok {
				bases = append(bases, base)
			}
		}
	}
	for _, bw := range bases {
		bwLen := utf8.RuneCountInString(bw)
		var cands []string
		cutRuEndings(bw, bwLen, ruVerbBuckets, 2, func(root, _ string) { cands = append(cands, root) })
		if bwLen >= 5 {
			if lr, sz := utf8.DecodeLastRuneInString(bw); lr == 'и' || lr == 'ь' || lr == 'у' || lr == 'ю' {
				cands = append(cands, bw[:len(bw)-sz])
			} else if lr == 'й' {
				cands = append(cands, bw)
			}
		}
		for _, root := range cands {
			found := ruCommonVerbRoots[root] || ruCommonWords[root]
			if !found {
				stripRuPrefixes(root, 2, func(s string) { found = found || ruCommonVerbRoots[s] || ruCommonWords[s] })
			}
			if found {
				return true
			}
		}
	}
	return false
}

// ---- English morphology pack ----

var enCommonWords = WordSet(`ltd llc inc org etc est max min avg sum tmp dir err nil var val str int len cap fmt buf src dst cfg pkg lib bin env opt req res msg raw via per pre sub pro non yes not but are was has had can may did got let say see try use way day old own out off all any few one two six ten top end add fix cut job row col bit hex tab bar box checkout checkin researcher researchers download upload rollback fallback callback feedback workflow workspace codebase database username filename hostname pathname datetime metadata dropdown checkbox overview preview shortcut snapshot template pipeline schedule deadline headline timeline baseline benchmark changelog namespace parameter signature statement structure component framework interface migration operation reference selection directory salary speaker speakers segments screening effort gap gaps triggering edtech uae context details offer offers offered permission permissions research keys key the and for that this with from have what when where which their there about would could should just like into some more very also then than only make made need want work time help please thanks hello sure okay done good best next last first same used using each both such much many most other another every after before under over above below between through during without within along around while because since until unless although though still already never always often sometimes again once twice here back down away near well better worse high higher low lower long short small large big full empty fast slow hard easy real right left wrong clear simple plain main base core part side case kind sort form item items thing things place point order group level stage phase step steps plan goal task tasks note notes idea ideas issue issues problem answer question reason result results output input inputs outputs people person team world today tomorrow yesterday week month year years hours minutes seconds number count total value values range limit size length width height weight score rate ratio speed cost price name names title label word words term terms letter string char chars line lines page pages text body content message messages email phone address take taken give given keep kept move moved copy copied show shown find found look looked know known think thought tell told call called come came going went gone seem feel leave left bring brought hold held turn turned send sent wait waiting watch follow listen speak talk write written read reading open opened close closed start started stop stopped begin finish finished continue skip pass passed fail failed break broken build built create created update updated change changed remove removed delete deleted clean cleaned clear cleared reset reload refresh restart check checked verify verified test tested testing debug parse parsed print format match matched filter sorted merge merged split join save saved load loaded store stored fetch fetched push pull clone sync link bind wrap mount install setup enable disable allow block grant deny prepare prepared handle handled process running execute launch trigger return returns export import select insert replace compare measure track report review explain describe confirm ignore retry catch throw file files folder folders path paths root home tree node nodes edge graph table tables column columns field fields record records entry entries index query queries search lookup code script scripts module modules package library binary tool tools agent agents model models prompt prompts chat chats hook hooks event events signal action actions command commands option options flag flags param params arg args config configs setting settings profile state status health mode rule rules policy schema spec draft version release releases build builds target source sources origin branch branches commit commits patch diff tag tags cloud server servers client clients service services worker workers queue queues stream socket port ports host hosts domain route routes endpoint request requests response header headers cookie session sessions token tokens secret secrets memory storage bucket buckets volume disk drive buffer stack heap thread threads container containers image images cluster network proxy gateway bridge tunnel layer layers window windows screen panel button buttons menu modal dialog view views layout style theme color font icon chart card user users admin owner member account login access role true false null none void error errors warn warning info logs trace metric metrics alert crash timeout latency data list lists dict array object class method function async await yield const static public private local global remote shared common custom default extra valid fresh dirty ready active paused pending pick picked picking picker`)

// IsNearCommonWord reports whether a short word is one slip away from an everyday Russian word with the
// same first letter: "доого" is a mistyped "долго" rather than a name.
func IsNearCommonWord(word string) bool {
	rl := utf8.RuneCountInString(word)
	if rl < 4 || rl > 6 || !isPureRuLetters(word) {
		return false
	}
	first, _ := utf8.DecodeRuneInString(word)
	for w := range ruCommonWords {
		if f, _ := utf8.DecodeRuneInString(w); f != first {
			continue
		}
		if n := utf8.RuneCountInString(w); n == rl && DamerauLevenshtein(word, w, 1) <= 1 {
			return true
		}
	}
	return false
}

// IsTranspositionOfCommonWord reports whether swapping any two adjacent runes
// turns word into a known common word (e.g. "полсе" -> "после").
func IsTranspositionOfCommonWord(word string, langs []string) bool {
	rs := []rune(word)
	if len(rs) < 4 || len(rs) > 24 {
		return false
	}
	for i := 0; i < len(rs)-1; i++ {
		if rs[i] == rs[i+1] {
			continue
		}
		rs[i], rs[i+1] = rs[i+1], rs[i]
		if IsCommonWord(string(rs), langs) {
			return true
		}
		rs[i], rs[i+1] = rs[i+1], rs[i]
	}
	return false
}

type enPack struct{}

func (enPack) Name() string                  { return "en" }
func (enPack) IsCommonWord(word string) bool { return enCommonWords[word] }
func (enPack) IsCommonVerb(string) bool      { return false }

func (enPack) StemFromEnd(w string) []string {
	if len(w) < 5 || strings.ContainsFunc(w, func(r rune) bool { return !isASCIILetter(r) }) {
		return nil
	}
	var stems []string
	seen := make(map[string]bool, 4)
	add := func(c string) {
		if len(c) >= 4 && c != w && !seen[c] {
			seen[c], stems = true, append(stems, c)
		}
	}
	addDedup := func(base string) {
		if len(base) >= 5 && base[len(base)-1] == base[len(base)-2] {
			add(base[:len(base)-1])
		}
	}
	if base, ok := strings.CutSuffix(w, "ies"); ok && len(w) >= 6 {
		add(base + "y")
	}
	if base, ok := strings.CutSuffix(w, "es"); ok && len(w) >= 6 {
		add(base)
		add(w[:len(w)-1])
	} else if base, ok := strings.CutSuffix(w, "s"); ok && !strings.HasSuffix(w, "ss") {
		add(base)
	}
	if base, ok := strings.CutSuffix(w, "ied"); ok && len(w) >= 6 {
		add(base + "y")
	} else if base, ok := strings.CutSuffix(w, "ed"); ok && len(w) >= 6 {
		add(base)
		add(w[:len(w)-1])
		addDedup(base)
	}
	if base, ok := strings.CutSuffix(w, "ing"); ok && len(w) >= 7 {
		add(base)
		add(base + "e")
		addDedup(base)
	}
	return stems
}
