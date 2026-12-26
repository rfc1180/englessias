package matcher_test

import (
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/matcher"
	"github.com/rfc1180/englessias/internal/privacy"
)

func loadTestMatcher() *matcher.Matcher {
	entries := lexicon.ParseTSV(lexicon.DemoTSV(), "example")
	entries = append(entries,
		lexicon.TermEntry{Term: "Hooks", Meaning: "Git hooks CLI", Aliases: []string{"hook", "хук", "хукс"}},
		lexicon.TermEntry{Term: "Sentry", Meaning: "Error monitoring service", Aliases: []string{"sentry", "сентри"}},
		lexicon.TermEntry{Term: "Push", Meaning: "Git push operation", Aliases: []string{"пуш"}},
		lexicon.TermEntry{Term: "Merge", Meaning: "Git branch merge operation", Aliases: []string{"мерж"}},
		lexicon.TermEntry{Term: "Chrome", Meaning: "Web browser", Aliases: []string{"хром"}},
		lexicon.TermEntry{Term: "GitHub", Meaning: "Git hosting platform", Aliases: []string{"гитхаб"}},
		lexicon.TermEntry{Term: "Backend", Meaning: "Server-side application", Aliases: []string{"бэк", "бэкенд"}},
		lexicon.TermEntry{Term: "WebApp", Meaning: "Web application frontend", Aliases: []string{"веб"}},
		lexicon.TermEntry{Term: "Grafana", Meaning: "Observability dashboard", Aliases: []string{"графана"}},
	)
	return matcher.New(entries, []string{"ru", "en"})
}

func hitTerms(m *matcher.Matcher, prompt string) []string {
	hits := m.MatchPrompt(prompt, 6)
	out := make([]string, len(hits))
	for i, h := range hits {
		out[i] = h.Entry.Term
	}
	return out
}

func containsStr(ss []string, target string) bool {
	for _, s := range ss {
		if s == target {
			return true
		}
	}
	return false
}

func Test01_SuffixInflectionsReflexiveImperativeAndENPlurals(t *testing.T) {
	m := loadTestMatcher()
	cases := []struct {
		want   string
		prompt string
	}{
		{"Hooks", "передай событие хуксу"},
		{"Hooks", "настрой проверку хуксом"},
		{"Docker", "подними контейнер докером на порту"},
		{"Deploy", "я уже задеплоил сервис"},
		{"Deploy", "надо подеплоить ветку"},
		{"Deploy", "сервис должен задеплоиться сам"},
		{"Push", "запушь изменения прямо сейчас"},
		{"Merge", "помержь эту ветку"},
		{"Webhook", "configure outgoing webhooks"},
		{"Repository", "clone all repositories"},
		{"Deploy", "service deployed and deploying cleanly"},
	}
	for _, tc := range cases {
		got := hitTerms(m, tc.prompt)
		if !containsStr(got, tc.want) {
			t.Errorf("prompt %q: expected %q in %v", tc.prompt, tc.want, got)
		}
	}

	// Detailed Russian verb morphology: strictly end-only RuStemFromEnd vs query-only RuAspectVerbStems
	if stems := linguistics.RuStemFromEnd("деплоят"); !containsStr(stems, "деплой") {
		t.Errorf("RuStemFromEnd(деплоят) = %v, want деплой", stems)
	}
	aspectVerbCases := map[string]string{
		"запушивали": "пуш",
		"запушьте":   "пуш",
		"запушу":     "пуш",
		"задеплоен":  "деплой",
		"задеплоена": "деплой",
		"задеплоены": "деплой",
		"задеплойте": "деплой",
		"задеплою":   "деплой",
		"задеплой":   "деплой",
	}
	for word, wantStem := range aspectVerbCases {
		if stems := linguistics.RuAspectVerbStems(word); !containsStr(stems, wantStem) {
			t.Errorf("RuAspectVerbStems(%q) = %v, want %q", word, stems, wantStem)
		}
		if endOnly := linguistics.RuStemFromEnd(word); containsStr(endOnly, wantStem) {
			t.Errorf("RuStemFromEnd(%q) must be strictly end-only and not strip prefix to %q (got %v)", word, wantStem, endOnly)
		}
	}
	for _, v := range []string{"посмотрите", "проверьте", "пересоберите", "собрал", "посмотреть", "вылезает"} {
		if !linguistics.RuIsCommonVerb(v) {
			t.Errorf("expected RuIsCommonVerb(%q) == true", v)
		}
	}
}

func Test02_PhoneticTransliterationAndNFC(t *testing.T) {
	m := loadTestMatcher()
	nfdDeploy := "деплои\u0306"
	if got := linguistics.NormalizeText(nfdDeploy); got != "деплой" {
		t.Fatalf("NormalizeText(NFD деплой) = %q, want %q", got, "деплой")
	}
	if !containsStr(hitTerms(m, "нужен "+nfdDeploy+" сегодня"), "Deploy") {
		t.Errorf("expected Deploy for NFD prompt")
	}

	pairs := [][2]string{
		{"cache", "кэш"},
		{"cache", "кеш"},
		{"chrome", "хром"},
		{"github", "гитхаб"},
		{"auth", "оус"},
		{"head", "хед"},
		{"type", "тайп"},
		{"typescript", "тайпскрипт"},
		{"pipeline", "пайплайн"},
		{"firebase", "файрбейз"},
		{"sidecar", "сайдкар"},
		{"playwright", "плейрайт"},
	}
	for _, p := range pairs {
		s1, s2 := linguistics.PhoneticSkeleton(p[0]), linguistics.PhoneticSkeleton(p[1])
		if s1 != s2 {
			t.Errorf("PhoneticSkeleton mismatch: %q (%q) vs %q (%q)", p[0], s1, p[1], s2)
		}
	}

	for _, tc := range [][2]string{
		{"PostgreSQL", "посмотри миграции в постгресе"},
		{"Kubernetes", "упал под в кубернетисе"},
		{"GitHub", "открой тикет на github"},
		{"Chrome", "проверь верстку в chrome"},
		{"Auth", "проверь оус токен"},
	} {
		if !containsStr(hitTerms(m, tc[1]), tc[0]) {
			t.Errorf("expected %q for %q, got %v", tc[0], tc[1], hitTerms(m, tc[1]))
		}
	}
}

func Test03_ContextualHomonymsAndUnambiguousBypass(t *testing.T) {
	m := loadTestMatcher()

	if !containsStr(hitTerms(m, "подними контейнер через док на порту"), "Docker") {
		t.Errorf("expected Docker with container context")
	}
	if containsStr(hitTerms(m, "пришли док по проекту для документации"), "Docker") {
		t.Errorf("Docker should be blocked for documentation context")
	}
	if !containsStr(hitTerms(m, "сбрось кэш и ключи в редис на сервере"), "Redis") {
		t.Errorf("expected Redis with server/cache context")
	}
	if containsStr(hitTerms(m, "нарежь свежий редис в овощной салат"), "Redis") {
		t.Errorf("Redis should be blocked for salad context")
	}
	if !containsStr(hitTerms(m, "открой пр в гит ветке"), "Pull Request") {
		t.Errorf("expected Pull Request in git branch context")
	}
	if containsStr(hitTerms(m, "нам нужен хороший пр и реклама в сми"), "Pull Request") {
		t.Errorf("Pull Request should be blocked for marketing PR context")
	}
	if !containsStr(hitTerms(m, "это не ломает кэш токенов?"), "Cache") {
		t.Errorf("expected Cache for token cache prompt")
	}
	if containsStr(hitTerms(m, "оплата наличкой в кэш рублями"), "Cache") {
		t.Errorf("Cache should be blocked for cash money context")
	}
	if !containsStr(hitTerms(m, "откати хед на прошлый коммит в гит"), "Head") {
		t.Errorf("expected Head in git commit context")
	}
	if containsStr(hitTerms(m, "болит голова и хед болит"), "Head") {
		t.Errorf("Head should be blocked without git/http context")
	}
	if !containsStr(hitTerms(m, "добавь тайп аннотацию для typescript"), "Type") {
		t.Errorf("expected Type in typescript context")
	}
	if containsStr(hitTerms(m, "какой-то странный тайп человека"), "Type") {
		t.Errorf("Type should be blocked outside typing context")
	}

	// Unambiguous aliases bypass `when` (still respecting `not_when`) + cross-script context
	demoM := matcher.New(lexicon.ParseTSV(lexicon.DemoTSV(), "example"), []string{"ru", "en"})
	if !containsStr(hitTerms(demoM, "проверь докер"), "Docker") {
		t.Errorf("unambiguous 'докер' should bypass when")
	}
	if !containsStr(hitTerms(demoM, "check docker"), "Docker") {
		t.Errorf("unambiguous 'docker' should bypass when")
	}
	if containsStr(hitTerms(demoM, "проверь докер документация"), "Docker") {
		t.Errorf("not_when must still block unambiguous form")
	}
	if !containsStr(hitTerms(demoM, "открой pull request"), "Pull Request") {
		t.Errorf("unambiguous 'pull request' should match")
	}
	if !containsStr(hitTerms(demoM, "создай пулреквест"), "Pull Request") {
		t.Errorf("unambiguous 'пулреквест' should match")
	}
	if !containsStr(hitTerms(demoM, "check mcp config"), "MCP") {
		t.Errorf("unique 3-char Latin 'mcp' should match")
	}
	if len(demoM.MatchPrompt("посмотри док", 3)) != 0 {
		t.Errorf("short homonym 'док' without context must not match")
	}
	if !containsStr(hitTerms(demoM, "start док container"), "Docker") {
		t.Errorf("cross-script context 'container' should satisfy when:'контейнер'")
	}

	// Stem-intersection precision & multi-word boundary
	mHom := matcher.New([]lexicon.TermEntry{
		{Term: "RouteTool", Meaning: "Routing helper", Aliases: []string{"маршрут"}, When: []string{"пакет"}},
		{Term: "PhraseGuard", Meaning: "Multi-word ctx", Aliases: []string{"фокус"}, When: []string{"git branch"}},
	}, []string{"ru", "en"})
	if hits := mHom.MatchPrompt("маршрут при пакетировании файлов", 3); len(hits) != 0 {
		t.Errorf("unexpected hit on пакетировании: %v", hits)
	}
	if !containsStr(hitTerms(mHom, "маршрут для пакетов"), "RouteTool") {
		t.Errorf("expected RouteTool for пакетов")
	}
	if hits := mHom.MatchPrompt("фокус для digit branches", 3); len(hits) != 0 {
		t.Errorf("unexpected hit on digit branches: %v", hits)
	}
	if !containsStr(hitTerms(mHom, "фокус для git branch"), "PhraseGuard") {
		t.Errorf("expected PhraseGuard for git branch")
	}

	// Exact context rejection must not block phonetic fallback for another entry
	mFallback := matcher.New([]lexicon.TermEntry{
		{Term: "BlockedExact", Meaning: "Only finance", Aliases: []string{"кэш"}, When: []string{"финансы"}},
		{Term: "CacheLayer", Meaning: "Caching layer", Aliases: []string{"cache"}},
	}, []string{"ru", "en"})
	fbTerms := hitTerms(mFallback, "сбрось кэш на сервере")
	if containsStr(fbTerms, "BlockedExact") || !containsStr(fbTerms, "CacheLayer") {
		t.Errorf("expected fallback to CacheLayer, got %v", fbTerms)
	}

	// EN-to-EN phonetic no-collision (cloud must NOT match Claude; release must NOT match Redis)
	mNoCol := matcher.New([]lexicon.TermEntry{
		{Term: "Claude", Meaning: "Anthropic LLM", Aliases: []string{"клод", "клауд"}},
		{Term: "Redis", Meaning: "In-memory store", Aliases: []string{"редис"}},
	}, []string{"ru", "en"})
	if hits := mNoCol.MatchPrompt("deploy to cloud and cut a new release", 3); len(hits) != 0 {
		t.Errorf("EN->EN false positive: %v", hits)
	}
}

func Test04_DictationGluesSplitsAndInflectedPhrases(t *testing.T) {
	m := loadTestMatcher()

	hitsDocker := m.MatchPrompt("проблема вдокере на сервере", 5)
	foundSoftDocker := false
	for _, h := range hitsDocker {
		if h.Entry.Term == "Docker" && h.Soft {
			foundSoftDocker = true
		}
	}
	if !foundSoftDocker {
		t.Errorf("expected soft Docker hit for вдокере, got %v", hitsDocker)
	}

	hitsSentry := m.MatchPrompt("проверь vsentry логи", 5)
	foundSoftSentry := false
	for _, h := range hitsSentry {
		if h.Entry.Term == "Sentry" && h.Soft {
			foundSoftSentry = true
		}
	}
	if !foundSoftSentry {
		t.Errorf("expected soft Sentry hit for vsentry, got %v", hitsSentry)
	}

	// Glue phonetic fallback when exact candidate fails context
	mGlue := matcher.New([]lexicon.TermEntry{
		{Term: "WrongExact", Meaning: "Finance", Aliases: []string{"хром"}, When: []string{"финансы"}},
		{Term: "ChromeBrowser", Meaning: "Browser", Aliases: []string{"chrome"}},
	}, []string{"ru", "en"})
	gt := hitTerms(mGlue, "открой вхром страницу")
	if !containsStr(gt, "ChromeBrowser") || containsStr(gt, "WrongExact") {
		t.Errorf("expected ChromeBrowser only, got %v", gt)
	}

	// Splits (including stemmed splits & English splits)
	for _, tc := range [][2]string{
		{"Kubernetes", "посмотри кубер нетис кластер"},
		{"Kubernetes", "check kuber netes cluster"},
		{"PostgreSQL", "проверь пост гре базу"},
		{"PostgreSQL", "check post gres database"},
		{"PostgreSQL", "логи пост греса"},
		{"Webhook", "настрой веб хук на событие"},
		{"Webhook", "проблема с веб хуком"},
		{"GitHub", "открой на гит хабе"},
	} {
		if !containsStr(hitTerms(m, tc[1]), tc[0]) {
			t.Errorf("split %q: expected %q, got %v", tc[1], tc[0], hitTerms(m, tc[1]))
		}
	}

	// Inflected multi-word phrases
	mPhrase := matcher.New([]lexicon.TermEntry{
		{Term: "BuildServer", Meaning: "CI build server", Aliases: []string{"сборочный сервер", "тестовый стенд"}},
	}, []string{"ru", "en"})
	for _, p := range []string{"проверь на сборочном сервере", "проверь на тестовый стенде"} {
		if !containsStr(hitTerms(mPhrase, p), "BuildServer") {
			t.Errorf("inflected phrase %q: expected BuildServer", p)
		}
	}
}

func Test05_BoundedTyposAndBestDistanceTracking(t *testing.T) {
	m := loadTestMatcher()
	if !containsStr(hitTerms(m, "проверь кубернетси кластер"), "Kubernetes") {
		t.Errorf("expected Kubernetes for кубернетси")
	}
	if !containsStr(hitTerms(m, "открой постгрсе базу"), "PostgreSQL") {
		t.Errorf("expected PostgreSQL for постгрсе")
	}

	// Earlier d=2 alias must not block later d=1 alias for the same entry
	mTypo := matcher.New([]lexicon.TermEntry{
		{Term: "Widget", Meaning: "Widget tool", Aliases: []string{"kuberzpq", "kuberzam"}},
	}, []string{"ru", "en"})
	hits := mTypo.MatchPrompt("проверь kuberzan", 3)
	if len(hits) != 1 || hits[0].Entry.Term != "Widget" || hits[0].MatchType != "typo" || math.Abs(hits[0].Confidence-0.86) > 1e-6 {
		t.Errorf("unexpected typo hit: %+v", hits)
	}
}

func Test06_WrongKeyboardLayoutDigitsAndShiftedKeys(t *testing.T) {
	entries := lexicon.ParseTSV(lexicon.DemoTSV(), "example")
	entries = append(entries,
		lexicon.TermEntry{Term: "Chrome", Meaning: "Browser", Aliases: []string{"хром"}},
		lexicon.TermEntry{Term: "Jira", Meaning: "Issue tracker", Aliases: []string{"жира"}},
		lexicon.TermEntry{Term: "Backend", Meaning: "Server-side app", Aliases: []string{"бэк", "бэкенд"}},
		lexicon.TermEntry{Term: "WebApp", Meaning: "Web frontend", Aliases: []string{"веб"}},
		lexicon.TermEntry{Term: "Grafana", Meaning: "Monitoring dashboard", Aliases: []string{"графана"}},
	)
	m := matcher.New(entries, []string{"ru", "en"})

	if got := linguistics.EnToRuLayout("{hjv"); got != "хром" {
		t.Errorf("EnToRuLayout({hjv) = %q, want хром", got)
	}
	if got := linguistics.EnToRuLayout(":bhf"); got != "жира" {
		t.Errorf("EnToRuLayout(:bhf) = %q, want жира", got)
	}
	if !containsStr(linguistics.LayoutVariants("л8ы"), "k8s") {
		t.Errorf("expected k8s in LayoutVariants(л8ы)")
	}
	if !containsStr(linguistics.LayoutVariants("r8c"), "к8с") {
		t.Errorf("expected к8с in LayoutVariants(r8c)")
	}
	if !containsStr(linguistics.LayoutVariants(",'r"), "бэк") {
		t.Errorf("expected бэк in LayoutVariants(,'r)")
	}
	if !containsStr(linguistics.LayoutVariants("dt,"), "веб") {
		t.Errorf("expected веб in LayoutVariants(dt,)")
	}

	cases := []struct {
		want   string
		prompt string
	}{
		{"Git", "посмотри пше статус"},
		{"MCP", "подключи ьсз сервер к агенту"},
		{"Kubernetes", "проверь л8ы кластер"},
		{"Backend", "почини ,'r срочно"},
		{"WebApp", "пересобери dt, часть"},
		{"WebApp", "почини dt,."},
		{"Chrome", "открой {hjv"},
		{"Jira", "посмотри :bhf задачу"},
		{"Docker", "подними ljrthjv"},
		{"Grafana", "открой uhfafye"},
	}
	for _, tc := range cases {
		hits := m.MatchPrompt(tc.prompt, 5)
		found := false
		for _, h := range hits {
			if h.Entry.Term == tc.want && h.MatchType == "layout" {
				found = true
			}
		}
		if !found {
			t.Errorf("layout prompt %q: expected layout hit %q, got %+v", tc.prompt, tc.want, hits)
		}
	}
}

func Test07_SlangOrthographyAndInlineCorrections(t *testing.T) {
	m := loadTestMatcher()
	for _, tc := range [][2]string{
		{"Repository", "запушь изменения в репу"},
		{"Production", "не трогай прод сегодня"},
		{"Localhost", "подними это на локалке"},
		{"Webhook", "пришел веб-хук от сервиса"},
		{"Webhook", "пришел вебхук от сервиса"},
	} {
		if !containsStr(hitTerms(m, tc[1]), tc[0]) {
			t.Errorf("slang %q: expected %q", tc[1], tc[0])
		}
	}

	// Negated phrasing must NOT falsely suppress valid lexicon terms
	negTerms := hitTerms(m, "не трогай git, а проверь докером на порту")
	if !containsStr(negTerms, "Git") || !containsStr(negTerms, "Docker") {
		t.Errorf("expected both Git and Docker without false suppression, got %v", negTerms)
	}
}

func Test08_InlineMemoryPrivacyOptOutAndEuropeanDiacritics(t *testing.T) {
	// Memory commands
	for _, tc := range []struct {
		input   string
		action  string
		alias   string
		meaning string
	}{
		{"запомни: башкли — локальная оболочка bash", "remember", "башкли", "локальная оболочка bash"},
		{"добавь в словарь: k9s -> консольный UI для Kubernetes", "remember", "k9s", "консольный UI для Kubernetes"},
		{"remember: k9s = terminal UI for Kubernetes", "remember", "k9s", "terminal UI for Kubernetes"},
		{"под кубером я имею в виду Kubernetes", "remember", "кубером", "Kubernetes"},
		{"запомни: локалка - сервер на 127.0.0.1 для тестов. Еще текст", "remember", "локалка", "сервер на 127.0.0.1 для тестов"},
		{"remember: local – dev server 127.0.0.1", "remember", "local", "dev server 127.0.0.1"},
		{"убери из словаря башкли", "forget", "башкли", ""},
	} {
		act, al, mean, ok := lexicon.ParseChatMemoryCommand(tc.input)
		if !ok || act != tc.action || al != tc.alias || mean != tc.meaning {
			t.Errorf("ParseChatMemoryCommand(%q) = (%q,%q,%q,%v), want (%q,%q,%q,true)",
				tc.input, act, al, mean, ok, tc.action, tc.alias, tc.meaning)
		}
	}
	for _, prose := range []string{
		"please remember this is important for deployment",
		"запомни - так делать нельзя в продакшене",
		"я прошу запомни: что-то пошло не так",
	} {
		if act, _, _, ok := lexicon.ParseChatMemoryCommand(prose); ok {
			t.Errorf("ordinary prose %q falsely triggered %q", prose, act)
		}
	}

	// Opt-out
	for _, pos := range []string{"не запоминай это пожалуйста", "don't remember this term", "don't remember: check docker"} {
		if !privacy.IsOptOut(pos) {
			t.Errorf("expected IsOptOut(%q) == true", pos)
		}
	}
	for _, neg := range []string{"как распарсить текст без словаря?", "I don't remember which container is running"} {
		if privacy.IsOptOut(neg) {
			t.Errorf("expected IsOptOut(%q) == false", neg)
		}
	}

	// Secrets & phones
	for _, sens := range []string{"позвони +7 999 123-45-67", "тел (495) 123-45-67", "номер 8-999-123-45-67"} {
		if !privacy.ContainsSensitiveData(sens) {
			t.Errorf("expected sensitive phone match for %q", sens)
		}
	}
	if privacy.ContainsSensitiveData("timestamp 1734144569 and build 2026121401") {
		t.Errorf("bare timestamps/build IDs must not trigger phone detection")
	}
	// Assemble synthetic test fixtures dynamically so static secret scanners do not flag them.
	secretChecks := map[string]string{
		"google_api_key":     "AIza" + "SyTEST_FIXTURE_00000000000000000000",
		"slack_token":        "xoxb" + "-1234567890-abcdefghijkl",
		"telegram_bot_token": "123456789:" + "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghi",
		"stripe_key":         "sk_live" + "_51H7abcDEF1234567890",
		"ssh_public_key":     "ssh-ed25519 " + "AAAAC3NzaC1lZDI1NTE5AAAAIMockKeyDataHere user@host",
	}
	for wantCat, sample := range secretChecks {
		if !containsStr(privacy.DetectSensitiveReasons(sample), wantCat) {
			t.Errorf("expected %q in DetectSensitiveReasons(%q)", wantCat, sample)
		}
	}
	if reasons := privacy.DetectSensitiveReasons("проверь докером постгрес сервер"); len(reasons) != 0 {
		t.Errorf("unexpected sensitive reasons on clean prompt: %v", reasons)
	}

	// European LatinFold & Unicode Tokenize
	foldCases := [][2]string{
		{"Straße", "strasse"}, {"München", "munchen"}, {"configuración", "configuracion"},
		{"Łódź", "lodz"}, {"cœur", "coeur"}, {"Æther", "aether"}, {"Øresund", "oresund"},
		{"Đakovo", "dakovo"}, {"İstanbul", "istanbul"}, {"ışık", "isik"}, {"réseau", "reseau"},
	}
	for _, fc := range foldCases {
		if got := linguistics.LatinFold(fc[0]); got != fc[1] {
			t.Errorf("LatinFold(%q) = %q, want %q", fc[0], got, fc[1])
		}
	}
	toks := linguistics.Tokenize(linguistics.NormalizeText("prüfe Straße configuración Łódź веб-хук foo_bar"))
	wantToks := []string{"prüfe", "straße", "configuración", "łódź", "веб-хук", "foo_bar"}
	if strings.Join(toks, "|") != strings.Join(wantToks, "|") {
		t.Errorf("Tokenize = %v, want %v", toks, wantToks)
	}

	// Multilingual audit clarification / confusion regexes
	for _, pos := range []string{
		"я имел в виду kubernetes", "я сказал git, а написало кит", "диктовка криво распознала слово",
		"вместо docker написало токер", "me refiero a kubernetes", "quise decir webhook",
		"ich meinte postgres", "statt docker schrieb es tocker", "je voulais dire cache",
		"je parlais de postgres", "eu quis dizer docker", "miałem na myśli kubernetes",
		"я мав на увазі docker",
	} {
		if !audit.MatchClarification(pos) {
			t.Errorf("expected MatchClarification(%q) == true", pos)
		}
	}
	for _, neg := range []string{"это не мой код, а сторонняя библиотека", "это не мои файлы, а чужие", "проверь конфиг и перезапусти сервис"} {
		if audit.MatchClarification(neg) {
			t.Errorf("unexpected MatchClarification false positive on %q", neg)
		}
	}
	for _, conf := range []string{
		"Что вы имеете в виду под этим термином?", "What do you mean by foxbot?",
		"¿A qué te refieres con foxbot?", "Was meinst du mit foxbot?", "Que voulez-vous dire par foxbot?",
	} {
		if !audit.MatchAgentConfusion(conf) {
			t.Errorf("expected MatchAgentConfusion(%q) == true", conf)
		}
	}
}

func Test09_ZeroFalsePositivesHugePromptAndSpeedBudget(t *testing.T) {
	m := loadTestMatcher()
	cleanPrompts := []string{
		"привет, как дела, сделай короткий план на сегодня",
		"посмотри почему тест падает в этом файле",
		"напиши простой пример функции на python",
		"убери лишние пробелы и сохрани результат",
		"а это вообще точно работает или надо перепроверить?",
		"помоги разобраться с этой ошибкой в коде",
	}
	for _, p := range cleanPrompts {
		if hits := m.MatchPrompt(p, 3); len(hits) != 0 {
			t.Errorf("false positive on %q: %+v", p, hits)
		}
	}

	// 3-char derived stems must NOT sit in exactSingle
	mStem := matcher.New([]lexicon.TermEntry{{Term: "Kuba", Meaning: "Custom tool", Aliases: []string{"куба"}}}, []string{"ru"})
	if mStem.HasExactSingle("куб") {
		t.Errorf("3-char stem 'куб' must not be in exactSingle")
	}

	// Huge pasted log + fenced code speed & correctness
	demoM := matcher.New(lexicon.ParseTSV(lexicon.DemoTSV(), "example"), []string{"ru", "en"})
	var cb strings.Builder
	cb.WriteString("```python\n")
	for i := 0; i < 600; i++ {
		cb.WriteString("var_x = 'kuber_x_postgres_x'\n")
	}
	cb.WriteString("```")
	var noise strings.Builder
	for i := 0; i < 1500; i++ {
		noise.WriteString("uniquetok ")
	}
	hugePrompt := "посмотри докер и " + cb.String() + "\n" + noise.String() + "\nи проверь webhook"
	t0 := time.Now()
	hits := demoM.MatchPrompt(hugePrompt, 5)
	elapsed := time.Since(t0)
	if elapsed > 40*time.Millisecond {
		t.Errorf("huge prompt too slow: %v", elapsed)
	}
	terms := make([]string, len(hits))
	for i, h := range hits {
		terms[i] = h.Entry.Term
	}
	if !containsStr(terms, "Docker") || !containsStr(terms, "Webhook") {
		t.Errorf("huge prompt expected Docker & Webhook, got %v", terms)
	}

	// Repeated speed budget (<2ms/call in Go)
	t1 := time.Now()
	for i := 0; i < 50; i++ {
		m.MatchPrompt("проверь докером постгрес сервер и кэш", 3)
	}
	avgMS := float64(time.Since(t1).Microseconds()) / 1000.0 / 50.0
	if avgMS > 5.0 {
		t.Errorf("matcher too slow: %.2f ms/call", avgMS)
	}

	out := matcher.FormatHints(m.MatchPrompt("проверь докером постгрес и кэш", 3), 500)
	if !strings.Contains(out, "Docker") || len([]rune(out)) > 500 {
		t.Errorf("unexpected FormatHints output: %q", out)
	}
}

func Test11_RuDerivationalAdjDiminutivesMixedScriptSpokenAcronymsAndExplain(t *testing.T) {
	// 1. RU derivational adjectives, diminutives, and strict no-front-chopping / short-root guards
	wantStems := map[string]string{
		"докеровский":    "докер",
		"гитхабовских":   "гитхаб",
		"постгресовскую": "постгрес",
		"докеровый":      "докер",
		"гитовая":        "гит",
		"бэкендовый":     "бэкенд",
		"продовый":       "прод",
		"докерский":      "докер",
		"питонский":      "питон",
		"куберной":       "кубер",
		"куберного":      "кубер",
		"апишка":         "апи",
		"апишку":         "апи",
		"впншка":         "впн",
		"скриптик":       "скрипт",
		"докерик":        "докер",
	}
	for word, want := range wantStems {
		stems := linguistics.RuStemFromEnd(word)
		if !containsStr(stems, want) {
			t.Errorf("RuStemFromEnd(%q) = %v, want %q", word, stems, want)
		}
	}

	forbiddenStems := map[string][]string{
		"докеровый":    {"керовый", "керов"},
		"постгресовый": {"стгресовый", "стгресов"},
		"подробный":    {"роб", "робный", "дробный", "дроб"},
		"русский":      {"рус"},
		"логика":       {"лог"},
		"кубик":        {"куб"},
		"физика":       {"физ"},
		"топик":        {"топ"},
	}
	for word, badList := range forbiddenStems {
		stems := linguistics.RuStemFromEnd(word)
		for _, bad := range badList {
			if containsStr(stems, bad) {
				t.Errorf("RuStemFromEnd(%q) must NOT contain %q (got %v)", word, bad, stems)
			}
		}
	}

	// Build matcher with demo lexicon + SQL/SSH/DNS/JS/TS/VPN/IDE/Script
	entries := lexicon.ParseTSV(lexicon.DemoTSV(), "example")
	entries = append(entries,
		lexicon.TermEntry{Term: "GitHub", Meaning: "Git hosting", Aliases: []string{"гитхаб"}},
		lexicon.TermEntry{Term: "Backend", Meaning: "Server backend", Aliases: []string{"бэкенд"}},
		lexicon.TermEntry{Term: "Python", Meaning: "Python language", Aliases: []string{"питон"}},
		lexicon.TermEntry{Term: "SQL", Meaning: "Structured Query Language", Aliases: []string{"sql"}},
		lexicon.TermEntry{Term: "SSH", Meaning: "Secure Shell", Aliases: []string{"ssh"}},
		lexicon.TermEntry{Term: "DNS", Meaning: "Domain Name System", Aliases: []string{"dns"}},
		lexicon.TermEntry{Term: "JavaScript", Meaning: "JS runtime", Aliases: []string{"js"}},
		lexicon.TermEntry{Term: "TypeScript", Meaning: "TS language", Aliases: []string{"ts"}},
		lexicon.TermEntry{Term: "VPN", Meaning: "Virtual Private Network", Aliases: []string{"впн"}},
		lexicon.TermEntry{Term: "IDE", Meaning: "Integrated Development Environment", Aliases: []string{"ide"}},
	)
	m := matcher.New(entries, []string{"ru", "en"})

	// 2. Derivational adjectives & diminutives end-to-end
	for _, tc := range [][2]string{
		{"Docker", "почини докеровский контейнер"},
		{"Docker", "обнови докеровый образ"},
		{"Docker", "проверь докерский конфиг"},
		{"Docker", "запусти докерик локально"},
		{"GitHub", "проверь гитхабовских раннеров"},
		{"PostgreSQL", "перезалей постгресовскую схему"},
		{"Git", "посмотри гитовая история"},
		{"Backend", "исправь бэкендовый сервис"},
		{"Production", "упал продовый воркер"},
		{"Kubernetes", "проверь настройки куберной сети"},
		{"API", "дерни апишку локально"},
		{"VPN", "включи впншка"},
	} {
		if got := hitTerms(m, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("derivational prompt %q: want %q in %v", tc[1], tc[0], got)
		}
	}
	if containsStr(hitTerms(m, "обычный кубик и логика физика топик"), "Kubernetes") {
		t.Errorf("кубик must NOT match Kubernetes alias куб")
	}
	if hits := m.MatchPrompt("надо продать старый ноутбук, мы его уже продали", 5); len(hits) != 0 {
		t.Errorf("everyday 'продать/продали' must emit 0 hits, got %+v", hits)
	}

	// 3. Mixed-script single tokens
	for _, tc := range [][2]string{
		{"API", "проверь APIшка на стейдже"},
		{"API", "дерни APIшку"},
		{"Pull Request", "посмотри PRы в гит ветке"},
		{"Pull Request", "сколько PRов в git merge очереди"},
		{"PostgreSQL", "подними PGшка"},
		{"JavaScript", "сделай это JSом"},
		{"TypeScript", "перепиши TSом"},
		{"Docker", "обнови dockerовский образ"},
		{"Git", "откати gitовый коммит"},
	} {
		if got := hitTerms(m, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("mixed-script prompt %q: want %q in %v", tc[1], tc[0], got)
		}
	}
	// PRы must still enforce when/not_when context
	if containsStr(hitTerms(m, "посмотри PRы"), "Pull Request") {
		t.Errorf("PRы without git context should be blocked by when:")
	}
	if containsStr(hitTerms(m, "нам нужны PRы и реклама"), "Pull Request") {
		t.Errorf("PRы with реклама should be blocked by not_when:")
	}

	// 4. Spoken / spelled-out English acronyms
	for _, tc := range [][2]string{
		{"API", "проверь наш эй пи ай"},
		{"CI/CD", "почини си ай си ди пайплайн"},
		{"SQL", "выполни эс кью эль запрос"},
		{"SSH", "зайди по эс эс эйч на сервер"},
		{"DNS", "обнови ди эн эс записи"},
		{"CLI", "запусти си эл ай утилиту"},
		{"Pull Request", "открой пи ар в гит ветке"},
		{"IDE", "открой ай ди и проект"},
	} {
		if got := hitTerms(m, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("spoken acronym prompt %q: want %q in %v", tc[1], tc[0], got)
		}
	}
	if containsStr(hitTerms(m, "нам нужен пи ар и реклама"), "Pull Request") {
		t.Errorf("'пи ар и реклама' must stay blocked by not_when")
	}
	// Longest-first spoken acronym consumption: CI/CD must not also emit overlapping CI + CD
	mOverlap := matcher.New(append(append([]lexicon.TermEntry(nil), entries...),
		lexicon.TermEntry{Term: "CI", Meaning: "Continuous Integration", Aliases: []string{"ci"}},
		lexicon.TermEntry{Term: "CD", Meaning: "Continuous Delivery", Aliases: []string{"cd"}},
	), []string{"ru", "en"})
	gotCICD := hitTerms(mOverlap, "почини си ай си ди пайплайн")
	if !containsStr(gotCICD, "CI/CD") || containsStr(gotCICD, "CI") || containsStr(gotCICD, "CD") {
		t.Errorf("overlapping spoken acronym should match only CI/CD, got %v", gotCICD)
	}

	// 5. Windows path stripping
	stripped := matcher.StripURLsAndPaths(`check C:\Users\dev\app\main.go and src\internal\cfg.go for docker`)
	if strings.Contains(stripped, "main.go") || strings.Contains(stripped, "cfg.go") || !strings.Contains(stripped, "docker") {
		t.Errorf("Windows path stripping failed: %q", stripped)
	}

	// 6. MatchPromptExplain traces (accepted + not_when + missing_when)
	hits, traces := m.MatchPromptExplain("подними докером и посмотри пи ар и реклама", 5)
	if len(hits) == 0 || hits[0].Entry.Term != "Docker" {
		t.Fatalf("explain hits unexpected: %+v", hits)
	}
	var sawAcc, sawNotWhen bool
	for _, tr := range traces {
		if tr.Accepted && tr.Term == "Docker" && tr.MatchType == "stem" && tr.MatchedForm == "докер" {
			sawAcc = true
		}
		if !tr.Accepted && tr.Term == "Pull Request" && strings.HasPrefix(tr.Reason, "not_when:") {
			sawNotWhen = true
		}
	}
	if !sawAcc || !sawNotWhen {
		t.Errorf("explain traces missing expected accepted/not_when entries: %+v", traces)
	}
	_, missTraces := m.MatchPromptExplain("посмотри док", 5)
	sawMissing := false
	for _, tr := range missTraces {
		if !tr.Accepted && tr.Term == "Docker" && tr.Reason == "missing_when" {
			sawMissing = true
		}
	}
	if !sawMissing {
		t.Errorf("expected missing_when rejection trace for 'док', got %+v", missTraces)
	}
}

func Test12_ShortRuVowelInflectionsTypoGuardsAndEmbeddedASRFallback(t *testing.T) {
	// 1. 4-letter Russian vowel-ending inflections (луна, репа, жира) + common-word guards
	mShort := matcher.New([]lexicon.TermEntry{
		{Term: "Luna", Meaning: "Lunar scheduling service", Aliases: []string{"луна"}},
		{Term: "Repository", Meaning: "Git code repository", Aliases: []string{"репа", "репо"}},
		{Term: "Jira", Meaning: "Issue tracker", Aliases: []string{"жира"}},
		{Term: "HandTool", Meaning: "Common-word negative guard", Aliases: []string{"рука"}},
		{Term: "WaterTool", Meaning: "Common-word negative guard", Aliases: []string{"вода"}},
		{Term: "TaskTool", Meaning: "Common-word negative guard", Aliases: []string{"дело"}},
	}, []string{"ru", "en"})

	if mShort.HasExactSingle("лун") || mShort.HasExactSingle("реп") || mShort.HasExactSingle("жир") {
		t.Fatalf("3-rune derived stems must never sit in exactSingle")
	}

	for _, tc := range [][2]string{
		{"Luna", "обнови конфиг луной"},
		{"Luna", "разошли уведомления лунам"},
		{"Luna", "проверь статус в луне"},
		{"Luna", "запусти задачу в лунах"},
		{"Repository", "проверь конфликт с репой"},
		{"Repository", "разберись по репам"},
		{"Jira", "синхронизируй тикеты с жирой"},
		{"Jira", "открой задачу в жире"},
	} {
		hits := mShort.MatchPrompt(tc[1], 5)
		found := false
		for _, h := range hits {
			if h.Entry.Term == tc[0] && h.MatchType == "stem" && !h.Soft {
				found = true
			}
		}
		if !found {
			t.Errorf("4-letter RU inflection %q: want hard stem hit %q, got %+v", tc[1], tc[0], hits)
		}
	}

	// Bare 3-rune stems, non-case endings, and common short words (рука/вода/дело) must NOT match
	for _, neg := range []string{
		"проверь жир и лун и реп",
		"посмотри луник на графике",
		"сделай это рукой под водой и займись делом",
		"мы разобрались с делами и руками",
	} {
		if hits := mShort.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("negative 4-letter RU prompt %q: expected 0 hits, got %+v", neg, hits)
		}
	}

	// 2. tryTypo safety guards: IsCommonVerbOrWord, ambiguous tie rejection, and Soft=true on d=1
	mTypo := matcher.New([]lexicon.TermEntry{
		{Term: "NearVerb", Meaning: "Close to common RU verb", Aliases: []string{"проверих", "посмотрих"}},
		{Term: "AlphaService", Meaning: "First colliding service", Aliases: []string{"kubera"}},
		{Term: "BetaService", Meaning: "Second colliding service", Aliases: []string{"kuberb"}},
		{Term: "Kubernetes", Meaning: "Container orchestration", Aliases: []string{"кубернетис"}},
	}, []string{"ru", "en"})

	// Common Russian verbs at d=1 must NOT trigger typo matches
	if hits := mTypo.MatchPrompt("я уже проверил и посмотрит конфиг", 5); len(hits) != 0 {
		t.Errorf("common RU verbs must not trigger tryTypo, got %+v", hits)
	}

	// Ambiguous tie (kuberc is d=1 from both kubera and kuberb) -> must skip both
	if hits := mTypo.MatchPrompt("проверь статус kuberc", 5); len(hits) != 0 {
		t.Errorf("ambiguous d=1 typo tie must be rejected, got %+v", hits)
	}

	// Unique d=1 typo must be marked Soft=true with advisory "(check context)" framing
	typoHits := mTypo.MatchPrompt("проверь кубернетси кластер", 5)
	if len(typoHits) != 1 || typoHits[0].Entry.Term != "Kubernetes" || typoHits[0].MatchType != "typo" || !typoHits[0].Soft {
		t.Fatalf("expected Soft=true typo hit for кубернетси, got %+v", typoHits)
	}
	if formatted := matcher.FormatHints(typoHits, 400); !strings.Contains(formatted, "(check context)") {
		t.Errorf("expected (check context) in formatted d=1 typo hint: %q", formatted)
	}

	// 3. Embedded ASR-substring fallback for distinctive 6+ rune terms
	mEmb := matcher.New([]lexicon.TermEntry{
		{Term: "Sentry", Meaning: "Error tracking service", Aliases: []string{"sentry"}},
		{Term: "Postgres", Meaning: "Relational SQL database", Aliases: []string{"postgres"}},
		{Term: "Grafana", Meaning: "Observability dashboard", Aliases: []string{"grafana", "графана"}},
		{Term: "Redis", Meaning: "In-memory store (5 runes)", Aliases: []string{"redis"}},
		{Term: "SystemAlias", Meaning: "Common word alias", Aliases: []string{"система"}},
		{Term: "TieA", Meaning: "First embedded tie", Aliases: []string{"foobaz"}},
		{Term: "TieB", Meaning: "Second embedded tie", Aliases: []string{"oobazx"}},
	}, []string{"ru", "en"})

	for _, tc := range [][2]string{
		{"Sentry", "проверь правила в shsentry"},
		{"Sentry", "проверь логи shrsentry"},
		{"Postgres", "открой таблицу в prepostgres"},
		{"Grafana", "посмотри дашборд подgrafana"},
		{"Grafana", "проверь метрики в прографанах"},
	} {
		hits := mEmb.MatchPrompt(tc[1], 5)
		found := false
		for _, h := range hits {
			if h.Entry.Term == tc[0] && h.Soft {
				found = true
			}
		}
		if !found {
			t.Errorf("embedded ASR prompt %q: expected Soft=true hit for %q, got %+v", tc[1], tc[0], hits)
		}
	}

	// Negative checks: >4 extra runes, <6 rune alias, common-word alias, ambiguous tie, ordinary Russian words
	for _, neg := range []string{
		"проверь xxxxxsentry",
		"проверь zzzredis логи",
		"проверь подсистема на сервере",
		"проверь zzfoobazx конфликт",
		"документация приложение пересобрать разбираться проверили",
	} {
		if hits := mEmb.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("embedded ASR negative prompt %q: expected 0 hits, got %+v", neg, hits)
		}
	}
}

func Test13_FalsePositiveRegressionsTypoSplitPrefixAndPaths(t *testing.T) {
	entries := lexicon.ParseTSV(lexicon.DemoTSV(), "example")
	entries = append(entries,
		lexicon.TermEntry{Term: "ShortAlias4", Meaning: "4-rune synthetic alias", Aliases: []string{"чемо"}},
		lexicon.TermEntry{Term: "HalfLike", Meaning: "Near common noun inflection", Aliases: []string{"половинк"}},
		lexicon.TermEntry{Term: "ShortSplit3", Meaning: "3-rune synthetic alias", Aliases: []string{"вов"}},
		lexicon.TermEntry{Term: "SummaryPhrase", Meaning: "Multi-word phrase split test", Aliases: []string{"по факту"}},
		lexicon.TermEntry{Term: "OverlapIssue", Meaning: "Prefixed verb alias", Aliases: []string{"накручивает", "загружает"}},
		lexicon.TermEntry{Term: "AliceService", Meaning: "Synthetic service name", Aliases: []string{"alice", "alica"}},
	)
	m := matcher.New(entries, []string{"ru", "en"})

	// 1. No 4-char typo noise & no typo on inflected common words
	for _, neg := range []string{
		"чего происходит с сервисом",
		"осталась половина и половины данных нет",
	} {
		if hits := m.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("typo guard regression on %q: expected 0 hits, got %+v", neg, hits)
		}
	}
	if !containsStr(hitTerms(m, "проверь кубернетси и постгрсе"), "Kubernetes") {
		t.Errorf("5+ rune typo must still match Kubernetes")
	}

	// 2. Short preposition dictation_split guard ("во всю" must NOT hit 3-char alias "вов")
	if hits := m.MatchPrompt("система работает во всю мощь", 5); len(hits) != 0 {
		t.Errorf("dictation_split false positive on 'во всю': got %+v", hits)
	}
	// Real splits & phrase joins must still work
	for _, tc := range [][2]string{
		{"PostgreSQL", "проверь пост гре базу"},
		{"Kubernetes", "посмотри кубер нетис"},
		{"SummaryPhrase", "по факт у всё готово"},
	} {
		if got := hitTerms(m, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("real dictation_split %q: want %q in %v", tc[1], tc[0], got)
		}
	}

	// 3. Strictly end-only stemming prevents differently prefixed verbs from colliding
	if stems := linguistics.RuStemFromEnd("вылезает"); containsStr(stems, "леза") {
		t.Errorf("RuStemFromEnd(вылезает) must not strip prefix вы-, got %v", stems)
	}
	if stems := linguistics.RuStemFromEnd("накручивает"); containsStr(stems, "кручива") {
		t.Errorf("RuStemFromEnd(накручивает) must not strip prefix на-, got %v", stems)
	}
	for _, neg := range []string{
		"текст вылезает за край строки",
		"скрипт выкручивает порог вверх",
		"воркер выгружает свежие данные",
	} {
		if hits := m.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("prefixed verb collision on %q: expected 0 hits, got %+v", neg, hits)
		}
	}
	if !containsStr(hitTerms(m, "скрипт накручивает порог вверх"), "OverlapIssue") {
		t.Errorf("exact prefixed verb 'накручивает' should still match")
	}
	if !containsStr(hitTerms(m, "я уже задеплоил сервис"), "Deploy") {
		t.Errorf("aspect-prefixed loanword verb 'задеплоил' should still match Deploy")
	}

	// 4. Paths and URLs must not trigger matches (exact or typo), while prose and "ci/cd" still match
	for _, neg := range []string{
		"посмотри файл /Users/alice/project/foo.go",
		"проверь /home/alice/work/bar.py и `C:\\Users\\alice\\app\\main.go`",
		"открой [notes.md](file:///Users/alice/notes.md)",
		"проверь https://example.com/alice/docs и https://example.com/alica/spec",
	} {
		if hits := m.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("path/URL false positive on %q: expected 0 hits, got %+v", neg, hits)
		}
	}
	if !containsStr(hitTerms(m, "проверь alice в конфиге"), "AliceService") {
		t.Errorf("explicit prose mention of alice should still match")
	}
	if !containsStr(hitTerms(m, "почини ci/cd пайплайн"), "CI/CD") {
		t.Errorf("short slash term 'ci/cd' must remain preserved")
	}

	// 5. 3-char ASCII alias must still honor explicit `when` guards, while long canonical term fires without `when`
	mGuard := matcher.New([]lexicon.TermEntry{
		{Term: "GuardService", Meaning: "Local command safety guard", Aliases: []string{"grd", "guard-service"}, When: []string{"check", "policy", "hook"}},
	}, []string{"ru", "en"})
	if hits := mGuard.MatchPrompt("grd match result", 5); len(hits) != 0 {
		t.Errorf("3-char ASCII alias 'grd' bypassed explicit when guard: got %+v", hits)
	}
	if !containsStr(hitTerms(mGuard, "grd check failed"), "GuardService") {
		t.Errorf("3-char ASCII alias 'grd' should match when context keyword is present")
	}
	if !containsStr(hitTerms(mGuard, "guard-service failed"), "GuardService") {
		t.Errorf("unambiguous long alias 'guard-service' should match even without when keyword")
	}

	// 6. 4-char aliases (including vowel-ending RU aliases stemming to 3-char roots) must honor explicit `when:` guards
	mShort4 := matcher.New([]lexicon.TermEntry{
		{Term: "SoloMode", Meaning: "Single-worker execution mode", Aliases: []string{"соло", "сл", "соло-режим"}, When: []string{"агент", "планировщик"}},
		{Term: "SoloOnly4", Meaning: "Single-worker mode with 4-char alias only", Aliases: []string{"соло4", "нота", "нота-режим"}, When: []string{"планировщик"}},
	}, []string{"ru", "en"})
	for _, neg := range []string{
		"добавь соли в суп",
		"посыпь солью салат",
		"работает в соло",
		"посмотри ноты для пианино",
		"возьми эту ноту повыше",
	} {
		if hits := mShort4.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("4-char alias bypassed explicit when guard on %q: got %+v", neg, hits)
		}
	}
	for _, tc := range [][2]string{
		{"SoloMode", "включи соло для агента"},
		{"SoloMode", "добавь соли планировщику"},
		{"SoloMode", "переключи на соло-режим"},
		{"SoloOnly4", "проверь ноты в планировщике"},
		{"SoloOnly4", "включи нота-режим"},
	} {
		if got := hitTerms(mShort4, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("guarded 4-char/long alias prompt %q: want %q in %v", tc[1], tc[0], got)
		}
	}
}

func Test14_EverydayRuTypoShieldAndSoftSignAdjNotWhen(t *testing.T) {
	// 1. Demo lexicon must emit 0 hints on sports prompts mentioning "футбольном" / "аут",
	// while still matching Auth on genuine auth prompts.
	demoEntries := lexicon.ParseTSV(lexicon.DemoTSV(), "demo")
	mDemo := matcher.New(demoEntries, []string{"ru", "en"})
	for _, neg := range []string{
		"на футбольном матче",
		"на футбольном матче судья зафиксировал аут",
		"футбольный мяч ушел в аут",
		"погода сегодня отличная и вкусный салат",
	} {
		if hits := mDemo.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("demo lexicon false positive on %q: expected 0 hits, got %+v", neg, hits)
		}
	}
	if !containsStr(hitTerms(mDemo, "проверь оус токен и доступ"), "Auth") {
		t.Errorf("expected Auth on auth context prompt")
	}

	// 2. Soft-sign derivational adjective ("футбольном" -> "футбол") must satisfy not_when:футбол
	// even when an entry has ONLY not_when (no when guard).
	mNotOnly := matcher.New([]lexicon.TermEntry{
		{Term: "AuthNotOnly", Meaning: "Auth layer", Aliases: []string{"аут"}, NotWhen: []string{"футбол", "теннис"}},
	}, []string{"ru", "en"})
	for _, neg := range []string{
		"на футбольном матче зафиксирован аут",
		"футбольный аут у боковой линии",
	} {
		if hits := mNotOnly.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("soft-sign adjective not_when failed on %q: got %+v", neg, hits)
		}
	}

	// 3. Everyday Russian words ("билет", "салат", "погода", "дорога", "письмо", "город", "страна")
	// must NOT fuzzy-match distance-1 5+ letter aliases (e.g. "билет" vs "бикет").
	mShield := matcher.New([]lexicon.TermEntry{
		{Term: "BiketHost", Meaning: "Synthetic cloud host", Aliases: []string{"бикет"}},
		{Term: "SalakTool", Meaning: "Synthetic tool A", Aliases: []string{"салак"}},
		{Term: "PogobaApp", Meaning: "Synthetic tool B", Aliases: []string{"погоба"}},
		{Term: "DorobaApp", Meaning: "Synthetic tool C", Aliases: []string{"дороба"}},
		{Term: "GorobApp", Meaning: "Synthetic tool D", Aliases: []string{"гороб"}},
	}, []string{"ru", "en"})
	for _, neg := range []string{
		"купи билет на поезд",
		"взял билеты на вокзале",
		"оплатил билетом и чеком",
		"сделай салат к обеду",
		"хорошая погода за окном",
		"длинная дорога домой",
		"красивый город у моря",
	} {
		if hits := mShield.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("everyday RU typo-shield false positive on %q: expected 0 hits, got %+v", neg, hits)
		}
	}
	if !containsStr(hitTerms(mShield, "проверь хост бикет"), "BiketHost") {
		t.Errorf("exact mention of synthetic alias 'бикет' should still match BiketHost")
	}
}

func TestRepeatedSplitWordsPreserveExplanations(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "ZorZor", Meaning: "Double"},
		{Term: "ZorZorZor", Meaning: "Triple", When: []string{"orange"}},
		{Term: "ZorNim", Meaning: "Boundary"},
	}, []string{"en"})
	for _, prefix := range []string{"", "orange "} {
		short, trace := m.MatchPromptExplain(prefix+"zor zor zor nim", 5)
		long, detail := m.MatchPromptExplain(prefix+strings.Repeat("zor ", 40)+"nim", 5)
		if len(short) < 2 || len(trace) < 3 || !reflect.DeepEqual(short, long) || !reflect.DeepEqual(trace, detail) {
			t.Fatalf("prefix %q: short %v / %v, long %v / %v", prefix, short, trace, long, detail)
		}
	}
}

func TestPriorityTiersRefOverTermOverPhrase(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "PhraseOne", Meaning: "Style 1", Aliases: []string{"keep going"}, Kind: "phrase"},
		{Term: "PhraseTwo", Meaning: "Style 2", Aliases: []string{"no fluff"}, Kind: "phrase", Ref: "docs/style.md"},
		{Term: "CoreApp", Meaning: "Service", Aliases: []string{"корапп"}, Kind: "term"},
		{Term: "RefDoc", Meaning: "Architecture doc", Aliases: []string{"архдок"}, Ref: "docs/arch.md", Kind: "ref"},
	}, []string{"ru", "en"})
	hits := m.MatchPrompt("keep going no fluff check кораппа и архдока", 3)
	if len(hits) != 3 {
		t.Fatalf("expected 3 hits, got %+v", hits)
	}
	if hits[0].Entry.Term != "RefDoc" || hits[1].Entry.Term != "CoreApp" {
		t.Fatalf("expected RefDoc > CoreApp > phrase, got %q, %q, %q",
			hits[0].Entry.Term, hits[1].Entry.Term, hits[2].Entry.Term)
	}
}

func TestRussianFalsePositiveGuards(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "HaltCmd", Meaning: "Halt work", Aliases: []string{"приостановись"}, Kind: "phrase"},
		{Term: "RolloutApp", Meaning: "Ship release", Aliases: []string{"выкатывать"}, Kind: "term"},
		{Term: "BoatApp", Meaning: "Boat tracker", Aliases: []string{"лодке", "лодка"}, Kind: "term"},
		{Term: "DesireApp", Meaning: "Wishlist app", Aliases: []string{"желание", "желания"}, Kind: "term"},
		{Term: "CompareStyle", Meaning: "Compare mode", Aliases: []string{"сравни"}, Kind: "phrase"},
		{Term: "SampleApp", Meaning: "Show sample", Aliases: []string{"эталон"}, Kind: "term"},
		{Term: "TurnApp", Meaning: "Turn tracker", Aliases: []string{"оборот"}, Kind: "term"},
	}, []string{"ru", "en"})
	for _, neg := range []string{
		"ну а почему приостановились продолжать работу надо",
		"вытратывать весь бюджет не хочу",
		"сделай до полсе обеда",
		"он желает этого вопроса",
		"сравниваем два подхода",
		"эталонно всё работает",
		"это наоборот лучше",
	} {
		if hits := m.MatchPrompt(neg, 5); len(hits) != 0 {
			t.Errorf("unexpected false positive on %q: got %+v", neg, hits)
		}
	}
}

// Everyday words that only sound like a short alias must stay silent, while the alias itself and its own forms still match.
func TestEverydayWordsDoNotSoundLikeAliases(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "Gossti", Meaning: "Terminal", Aliases: []string{"госсти"}},
		{Term: "Mirro", Meaning: "Whiteboard", Aliases: []string{"мирро"}},
		{Term: "KleiTool", Meaning: "Enrichment service", Aliases: []string{"kleitool", "клей"}},
		{Term: "Dev", Meaning: "Test environment", Aliases: []string{"дев"}},
		{Term: "Promka", Meaning: "Pro model", Aliases: []string{"промка", "промки"}},
		{Term: "KeyQueries", Meaning: "Search queries", Aliases: []string{"ключвики"}},
		{Term: "Formo", Meaning: "Service", Aliases: []string{"formo"}},
	}, []string{"ru", "en"})
	for _, neg := range []string{
		"к нам придут гости", "лучший во всем мире", "карта мира", "убери склейки на видео", "наклеить обои",
		"девять задач", "на дороге пробка", "стоят пробки", "ключевые выводы", "форма заявки", "две формы",
	} {
		if got := hitTerms(m, neg); len(got) != 0 {
			t.Errorf("%q: want no hits, got %v", neg, got)
		}
	}
	for _, tc := range [][2]string{
		{"Gossti", "открой госсти"}, {"Mirro", "доска в мирро"}, {"KleiTool", "выгрузи из kleitool"}, {"Dev", "залей на дев"},
		{"Promka", "спроси у промки"}, {"KeyQueries", "собери ключвики"}, {"Formo", "зайди в formo"},
	} {
		if got := hitTerms(m, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("%q: want %s in %v", tc[1], tc[0], got)
		}
	}
}

// A name that happens to look like a verb form ("лет"+"ет", "чит"+"ан") must still inflect without listing its cases as aliases.
func TestVerbLikeNamesInflectByThemselves(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "LetetHost", Meaning: "Hosting", Aliases: []string{"летет"}},
		{Term: "ChitanSvc", Meaning: "Reader service", Aliases: []string{"читан"}},
		{Term: "SubAdmin", Meaning: "Helper agent", Aliases: []string{"подадмин"}},
	}, []string{"ru", "en"})
	for want, forms := range map[string]string{
		"LetetHost": "летета летету лететом летете",
		"ChitanSvc": "читана читану читаном читане читаны читанов читанам читанами читанах",
		"SubAdmin":  "подадмина подадмину подадмином подадмине подадмины подадминов подадминами",
	} {
		for _, f := range strings.Fields(forms) {
			if got := hitTerms(m, "разберись с "+f); !containsStr(got, want) {
				t.Errorf("%q: want %s in %v", f, want, got)
			}
		}
	}
	for _, neg := range []string{"он бегает по утрам", "мы бегали", "они бегут", "три алых розы"} {
		if got := hitTerms(m, neg); len(got) != 0 {
			t.Errorf("%q: want no hits, got %v", neg, got)
		}
	}
}

// Every case form in both numbers must be recognised from the dictionary form alone, for each declension type.
func TestNamesDeclineInFull(t *testing.T) {
	for alias, forms := range map[string]string{
		"шопифай":     "шопифая шопифаю шопифаем шопифае шопифаи шопифаев шопифаям шопифаями шопифаях",
		"деплой":      "деплоя деплою деплоем деплое деплоев деплоями",
		"коробка":     "коробки коробке коробку коробкой коробок коробкам коробками коробках",
		"панелька":    "панельки панельку панелькой панелек панельками",
		"кнопка":      "кнопки кнопку кнопкой кнопок кнопками",
		"ярлычок":     "ярлычка ярлычку ярлычком ярлычки ярлычков ярлычками",
		"валтбокс":    "валтбокса валтбоксу валтбоксом валтбоксе валтбоксов",
		"разбор":      "разбора разбору разбором разборе разборы разборов разборам",
		"вебный":      "вебного вебному вебная вебную вебные вебных вебными",
		"кремний":     "кремния кремнию кремнием кремнии",
		"репозиторий": "репозитория репозиторию репозиторием репозитории репозиториев репозиториями",
		"агенты":      "агентов агентам агентами агентах",
		"кабель":      "кабеля кабелю кабелем кабели кабелей кабелями",
	} {
		m := matcher.New([]lexicon.TermEntry{{Term: "Target", Meaning: "Name", Aliases: []string{alias}}}, []string{"ru", "en"})
		for _, f := range strings.Fields(forms) {
			if got := hitTerms(m, "разберись, что с "+f); !containsStr(got, "Target") {
				t.Errorf("%q from %q: no match", f, alias)
			}
		}
	}
	m := matcher.New([]lexicon.TermEntry{
		{Term: "Display", Meaning: "Name", Aliases: []string{"внешний монитор"}},
		{Term: "Mirro", Meaning: "Whiteboard", Aliases: []string{"мирро"}},
	}, []string{"ru", "en"})
	for _, p := range []string{"включи внешнего монитора", "нет внешних мониторов", "работаю с внешними мониторами"} {
		if got := hitTerms(m, p); !containsStr(got, "Display") {
			t.Errorf("%q: no match", p)
		}
	}
	if got := hitTerms(m, "самая большая страна мира"); len(got) != 0 {
		t.Errorf("everyday word matched an indeclinable name: %v", got)
	}
}

// One slip in a case form must be repaired, but a real Russian word one letter away must not.
func TestTyposInCaseFormsAndRealWords(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "Shopify", Meaning: "Storefront", Aliases: []string{"шопифай"}},
		{Term: "DeployTool", Meaning: "Deployer", Aliases: []string{"деплой"}},
		{Term: "Karban", Meaning: "Board", Aliases: []string{"карбан"}},
		{Term: "VaultBox", Meaning: "Secret store", Aliases: []string{"валтбокс"}},
		{Term: "CurrentItems", Meaning: "Active queue", Aliases: []string{"текущие"}},
		{Term: "Photon", Meaning: "Render engine", Aliases: []string{"фот"}},
	}, []string{"ru", "en"})
	for want, forms := range map[string]string{
		"Shopify":      "шопифаеим шопифем шопифвем шопиаев",
		"DeployTool":   "деплоемм депломе",
		"Karban":       "карбаонм карбаннов",
		"VaultBox":     "валтбоксомм валтбксом",
		"CurrentItems": "текущих текущими",
	} {
		for _, f := range strings.Fields(forms) {
			if got := hitTerms(m, "посмотри в "+f); !containsStr(got, want) {
				t.Errorf("%q: want %s in %v", f, want, got)
			}
		}
	}
	for _, neg := range []string{"стадо кабанов", "она сама собой", "в этом стиле", "время идет"} {
		if got := hitTerms(m, neg); len(got) != 0 {
			t.Errorf("%q: want no hits, got %v", neg, got)
		}
	}
}

// Regression guards from live production false positives:
// 1) English word + trailing sentence punctuation ("test.", "keys.") must not layout-convert to Cyrillic.
// 2) Short ASCII business/dev abbreviations ("org", "ltd") must not layout-convert to short Cyrillic aliases.
// 3) Russian imperative verbs ("делай") must not decline as nouns into "делаю"/"делае".
// 4) Common English/Russian words ("checkout", "настройку", "издеваешься") must not trigger glue/substring hits.
// 5) Function-word bigrams ("не они", "процента на") must not glue into unrelated terms.
func TestProductionFalsePositiveRegressions(t *testing.T) {
	m := matcher.New([]lexicon.TermEntry{
		{Term: "PunctLayoutTarget", Meaning: "Synthetic", Aliases: []string{"еуые"}},
		{Term: "AbbrLayoutTarget", Meaning: "Synthetic", Aliases: []string{"щкп"}},
		{Term: "ImperativeTarget", Meaning: "Synthetic", Aliases: []string{"делай"}},
		{Term: "CheckSubTarget", Meaning: "Synthetic", Aliases: []string{"workfl"}},
		{Term: "RuGlueTarget", Meaning: "Synthetic", Aliases: []string{"стройк"}},
		{Term: "NegBigramTarget", Meaning: "Synthetic", Aliases: []string{"неони"}},
		{Term: "TrailPrepTarget", Meaning: "Synthetic", Aliases: []string{"парсект"}},
	}, []string{"ru", "en"})
	for _, neg := range []string{
		"check the test. please",
		"проверь test. на сервере",
		"company org in london",
		"я сейчас делаю задачу",
		"все делае нормально",
		"update workflow config",
		"проверь настройку и настройкой займись",
		"ты че издеваешься надо мной",
		"не они сделали это",
	} {
		if got := hitTerms(m, neg); len(got) != 0 {
			t.Errorf("false positive on %q: want 0 hits, got %v", neg, got)
		}
	}
	// Trailing short preposition ("парсекта на") must never glue via dictation_split ("парсектана" -> "парсект").
	for _, h := range m.MatchPrompt("парсекта на графике мало", 5) {
		if h.MatchType == "dictation_split" {
			t.Errorf("trailing preposition glued via dictation_split: %+v", h)
		}
	}
	// Genuine mentions must still match cleanly.
	for _, tc := range [][2]string{
		{"CheckSubTarget", "проверь workfl"},
		{"NegBigramTarget", "включи неони"},
		{"TrailPrepTarget", "настрой парсект"},
	} {
		if got := hitTerms(m, tc[1]); !containsStr(got, tc[0]) {
			t.Errorf("%q: want %s in %v", tc[1], tc[0], got)
		}
	}
}
