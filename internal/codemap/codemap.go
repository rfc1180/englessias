// Package codemap scans a local codebase offline and generates or validates a
// portable project glossary mapping domain symbols, modules, tasks, and docs
// to verified relative repository paths.
package codemap

import (
	"bufio"
	"cmp"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/lexicon"
)

const (
	defaultLimit       = 40
	maxFileBytes       = 256 * 1024
	maxFilesScanned    = 4000
	maxMeaningRunes    = 120
	maxAliasesPerEntry = 5
)

// Options controls codebase scanning behavior.
type Options struct {
	Dir         string
	Limit       int
	IncludeDocs bool
}

// Entry represents one discovered project glossary mapping.
type Entry struct {
	Term     string   `json:"term"`
	Aliases  []string `json:"aliases,omitempty"`
	Meaning  string   `json:"meaning"`
	NotWhen  []string `json:"not_when,omitempty"`
	Ref      string   `json:"ref"`
	Kind     string   `json:"kind"` // module | symbol | task | doc
	Language string   `json:"language,omitempty"`
	Score    int      `json:"-"`
}

// Report summarizes an offline codebase glossary scan.
type Report struct {
	RootDir      string  `json:"root_dir"`
	FilesScanned int     `json:"files_scanned"`
	DurationMS   float64 `json:"duration_ms"`
	Entries      []Entry `json:"entries"`
}

// CheckIssue describes a broken, stale, or unsafe glossary row.
type CheckIssue struct {
	Line   int    `json:"line"`
	Term   string `json:"term"`
	Ref    string `json:"ref"`
	Reason string `json:"reason"`
}

// CheckReport summarizes offline verification of a project glossary TSV.
type CheckReport struct {
	GlossaryPath string       `json:"glossary_path"`
	RootDir      string       `json:"root_dir"`
	Checked      int          `json:"checked"`
	Valid        int          `json:"valid"`
	BrokenCount  int          `json:"broken_count"`
	Issues       []CheckIssue `json:"issues,omitempty"`
}

var skipDirs = map[string]bool{
	".git": true, ".hg": true, ".svn": true, ".idea": true, ".vscode": true,
	"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true,
	"target": true, ".next": true, ".nuxt": true, ".venv": true, "venv": true,
	"__pycache__": true, ".pytest_cache": true, ".mypy_cache": true, ".ruff_cache": true,
	".cache": true, "coverage": true, "tmp": true, "temp": true, "testdata": true,
	"fixtures": true, "migrations": true, "assets": true, "static": true,
}

var genericNames = map[string]bool{
	"main": true, "index": true, "utils": true, "util": true, "helper": true, "helpers": true,
	"common": true, "shared": true, "types": true, "type": true, "config": true, "cfg": true,
	"init": true, "setup": true, "test": true, "tests": true, "spec": true, "mock": true,
	"mocks": true, "stub": true, "data": true, "item": true, "items": true, "value": true,
	"values": true, "error": true, "errors": true, "err": true, "run": true, "new": true,
	"get": true, "set": true, "list": true, "read": true, "write": true, "load": true,
	"save": true, "parse": true, "format": true, "check": true, "valid": true, "validate": true,
	"default": true, "defaults": true, "base": true, "core": true, "app": true, "src": true,
	"lib": true, "pkg": true, "cmd": true, "internal": true, "client": true, "server": true,
	"handler": true, "handlers": true, "service": true, "services": true, "model": true,
	"models": true, "api": true, "cli": true, "web": true, "docs": true, "doc": true,
	"readme": true, "license": true, "changelog": true, "contributing": true, "security": true,
	"agents": true, "claude": true, "skill": true, "demo": true, "lookup": true,
	"makefile": true, "dockerfile": true, "build": true, "clean": true, "all": true,
	"install": true, "lint": true, "fmt": true, "dev": true, "start": true, "stop": true,
	"string": true, "strings": true, "options": true, "option": true, "result": true,
	"report": true, "status": true, "version": true, "help": true, "usage": true,
	"close": true, "open": true, "reset": true, "update": true, "delete": true, "remove": true,
	"create": true, "apply": true, "render": true, "print": true, "encode": true, "decode": true,
	"route": true, "page": true, "layout": true, "loading": true, "template": true, "middleware": true,
	"post": true, "put": true, "patch": true, "head": true,
	"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true, "HEAD": true, "OPTIONS": true,
	"MarshalJSON": true, "UnmarshalJSON": true, "String": true, "Error": true,
}

var (
	reGoType    = regexp.MustCompile(`^type\s+([A-Z][A-Za-z0-9_]{2,})\s+(struct|interface)\b`)
	reGoFunc    = regexp.MustCompile(`^func\s+(?:\([^)]+\)\s+)?([A-Z][A-Za-z0-9_]{3,})\s*\(`)
	rePyClass   = regexp.MustCompile(`^class\s+([A-Za-z][A-Za-z0-9_]{2,})\b`)
	rePyDef     = regexp.MustCompile(`^(?:async\s+)?def\s+([a-zA-Z][A-Za-z0-9_]{3,})\s*\(`)
	reTSExport  = regexp.MustCompile(`^export\s+(?:default\s+)?(?:async\s+)?(?:function|class|const|interface|type)\s+([A-Za-z][A-Za-z0-9_]{2,})\b`)
	reRustPub   = regexp.MustCompile(`^pub(?:\([^)]*\))?\s+(?:async\s+)?(?:fn|struct|enum|trait)\s+([A-Za-z][A-Za-z0-9_]{2,})\b`)
	reSwiftDecl = regexp.MustCompile(`^(?:public\s+|open\s+)?(?:final\s+)?(?:struct|class|actor|enum|protocol|func)\s+([A-Za-z][A-Za-z0-9_]{2,})\b`)
	reMakeTgt   = regexp.MustCompile(`^([a-zA-Z][a-zA-Z0-9_-]{2,})\s*:(?:[^=]|$)`)
	reMDHeading = regexp.MustCompile(`^#{1,2}\s+(.+)$`)
)

func isSensitiveFile(name string) bool {
	low := strings.ToLower(name)
	if low == ".env" || strings.HasPrefix(low, ".env.") || strings.HasSuffix(low, ".pem") ||
		strings.HasSuffix(low, ".key") || strings.HasSuffix(low, ".p12") || strings.HasSuffix(low, ".sqlite") ||
		strings.HasSuffix(low, ".db") || strings.Contains(low, "secret") || strings.Contains(low, "credential") ||
		strings.HasPrefix(low, "id_rsa") || strings.HasPrefix(low, "id_ed25519") {
		return true
	}
	return false
}

func isTestFile(rel string) bool {
	base := strings.ToLower(filepath.Base(rel))
	if strings.HasSuffix(base, "_test.go") || strings.HasPrefix(base, "test_") ||
		strings.HasSuffix(base, "_test.py") || strings.Contains(base, ".test.") ||
		strings.Contains(base, ".spec.") || strings.HasSuffix(base, ".d.ts") || base == "selftest.py" {
		return true
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		pl := strings.ToLower(part)
		if pl == "tests" || pl == "__tests__" || pl == "testdata" {
			return true
		}
	}
	return false
}

func loadGitignoreDirs(root string) map[string]bool {
	out := make(map[string]bool)
	raw, err := os.ReadFile(filepath.Join(root, ".gitignore"))
	if err != nil {
		return out
	}
	for _, line := range strings.Split(string(raw), "\n") {
		s := strings.TrimSpace(line)
		if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "!") {
			continue
		}
		s = strings.TrimPrefix(s, "/")
		s = strings.TrimSuffix(s, "/")
		if s != "" && !strings.ContainsAny(s, "*?[]") {
			out[s] = true
		}
	}
	return out
}

// SplitIdentifier splits camelCase, PascalCase, snake_case, and kebab-case into lowercase words.
func SplitIdentifier(s string) []string {
	var words []string
	var cur []rune
	runes := []rune(s)
	flush := func() {
		if len(cur) > 0 {
			w := strings.ToLower(string(cur))
			if w != "" {
				words = append(words, w)
			}
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if i > 0 && unicode.IsUpper(r) && len(cur) > 0 {
			prev := runes[i-1]
			nextLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

func buildAliases(term string, extra ...string) []string {
	normTerm := strings.ToLower(strings.TrimSpace(term))
	seen := map[string]bool{normTerm: true}
	var out []string
	add := func(cand string) {
		c := strings.TrimSpace(cand)
		low := strings.ToLower(c)
		if c == "" || seen[low] || utf8.RuneCountInString(c) < 3 || genericNames[low] {
			return
		}
		seen[low] = true
		out = append(out, c)
	}
	parts := SplitIdentifier(term)
	if len(parts) >= 2 {
		add(strings.Join(parts, " "))
		add(strings.Join(parts, "-"))
	}
	for _, ex := range extra {
		add(ex)
		ep := SplitIdentifier(ex)
		if len(ep) >= 2 {
			add(strings.Join(ep, " "))
		}
	}
	if len(out) > maxAliasesPerEntry {
		out = out[:maxAliasesPerEntry]
	}
	return out
}

func cleanDocLine(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "/*#-\t ")
	s = strings.TrimSuffix(s, "*/")
	s = strings.TrimSpace(s)
	if strings.HasPrefix(strings.ToLower(s), "package ") {
		return s
	}
	if utf8.RuneCountInString(s) > maxMeaningRunes {
		rs := []rune(s)
		s = strings.TrimSpace(string(rs[:maxMeaningRunes-1])) + "..."
	}
	return s
}

func isNoisySymbol(name string) bool {
	if utf8.RuneCountInString(name) < 4 {
		return true
	}
	low := strings.ToLower(name)
	if genericNames[low] || genericNames[name] {
		return true
	}
	if strings.HasPrefix(low, "test") || strings.HasPrefix(low, "mock") || strings.HasPrefix(low, "bench") {
		return true
	}
	return false
}

func extractLeadingComment(lines []string, idx int) string {
	var block []string
	for i := idx - 1; i >= 0 && i >= idx-5; i-- {
		s := strings.TrimSpace(lines[i])
		if s == "" {
			break
		}
		if strings.HasPrefix(s, "//") || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "*") {
			c := cleanDocLine(s)
			if c != "" && !strings.HasPrefix(strings.ToLower(c), "go:") && !strings.HasPrefix(strings.ToLower(c), "nolint") {
				block = append(block, c)
			}
		} else {
			break
		}
	}
	if len(block) == 0 {
		return ""
	}
	// Return the top-most line of the comment block (the summary sentence).
	return block[len(block)-1]
}

func langForExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".go":
		return "go"
	case ".py":
		return "python"
	case ".ts", ".tsx", ".mts":
		return "typescript"
	case ".js", ".jsx", ".mjs", ".cjs":
		return "javascript"
	case ".rs":
		return "rust"
	case ".swift":
		return "swift"
	case ".sh", ".bash", ".zsh":
		return "shell"
	default:
		return ""
	}
}

func scanSourceFile(rel, abs, lang string) []Entry {
	raw, err := os.ReadFile(abs)
	if err != nil || len(raw) == 0 || len(raw) > maxFileBytes {
		return nil
	}
	// Skip binary content
	sample := raw[:min(len(raw), 512)]
	for _, b := range sample {
		if b == 0 {
			return nil
		}
	}
	lines := strings.Split(string(raw), "\n")
	var out []Entry

	// Module-level anchor from meaningful directory or filename (including Next.js App Router route.ts)
	dirSlash := filepath.ToSlash(filepath.Dir(rel))
	baseNoExt := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	if (baseNoExt == "route" || baseNoExt == "page") && dirSlash != "." {
		parent := filepath.Base(dirSlash)
		if parent != "" && !strings.HasPrefix(parent, "[") && !genericNames[strings.ToLower(parent)] {
			suffix := "-page"
			if baseNoExt == "route" {
				suffix = "-api"
			}
			out = append(out, Entry{
				Term:     parent + suffix,
				Aliases:  buildAliases(parent + suffix),
				Meaning:  fmt.Sprintf("Route entrypoint %s", filepath.ToSlash(rel)),
				Ref:      filepath.ToSlash(rel),
				Kind:     "module",
				Language: lang,
				Score:    76,
			})
		}
	}
	if !isNoisySymbol(baseNoExt) && len(SplitIdentifier(baseNoExt)) >= 1 {
		fileDoc := ""
		for i := 0; i < min(len(lines), 8); i++ {
			s := strings.TrimSpace(lines[i])
			if strings.HasPrefix(s, "//") || (lang == "python" && (strings.HasPrefix(s, `"""`) || strings.HasPrefix(s, "#"))) {
				c := cleanDocLine(strings.Trim(s, `"`))
				if utf8.RuneCountInString(c) >= 10 && !strings.HasPrefix(strings.ToLower(c), "!/") && !strings.HasPrefix(strings.ToLower(c), "coding:") && !strings.HasPrefix(strings.ToLower(c), "go:build") && !strings.HasPrefix(strings.ToLower(c), "+build") {
					fileDoc = c
					break
				}
			}
		}
		if fileDoc == "" {
			if dirSlash != "." {
				fileDoc = fmt.Sprintf("%s module in %s", strings.ToUpper(lang[:1])+lang[1:], dirSlash)
			} else {
				fileDoc = fmt.Sprintf("%s source file %s", strings.ToUpper(lang[:1])+lang[1:], rel)
			}
		}
		score := 65
		if strings.HasPrefix(dirSlash, "internal/") || strings.HasPrefix(dirSlash, "pkg/") || strings.HasPrefix(dirSlash, "cmd/") || strings.HasPrefix(dirSlash, "src/") || strings.HasPrefix(dirSlash, "services/") {
			score = 80
		}
		out = append(out, Entry{
			Term:     baseNoExt,
			Aliases:  buildAliases(baseNoExt),
			Meaning:  fileDoc,
			Ref:      filepath.ToSlash(rel),
			Kind:     "module",
			Language: lang,
			Score:    score,
		})
	}

	symbolsAdded := 0
	for i, line := range lines {
		if symbolsAdded >= 8 {
			break
		}
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "#") {
			continue
		}
		var name, symKind string
		var score int
		switch lang {
		case "go":
			if m := reGoType.FindStringSubmatch(line); m != nil {
				name, symKind, score = m[1], m[2], 90
			} else if m := reGoFunc.FindStringSubmatch(line); m != nil {
				name, symKind, score = m[1], "function", 78
			}
		case "python":
			if m := rePyClass.FindStringSubmatch(line); m != nil {
				name, symKind, score = m[1], "class", 88
			} else if m := rePyDef.FindStringSubmatch(line); m != nil && !strings.HasPrefix(m[1], "_") {
				name, symKind, score = m[1], "function", 74
			}
		case "typescript", "javascript":
			if m := reTSExport.FindStringSubmatch(line); m != nil {
				name, symKind, score = m[1], "export", 82
			}
		case "rust":
			if m := reRustPub.FindStringSubmatch(line); m != nil {
				name, symKind, score = m[1], "pub item", 84
			}
		case "swift":
			if m := reSwiftDecl.FindStringSubmatch(line); m != nil {
				name, symKind, score = m[1], "declaration", 82
			}
		}
		if name == "" || isNoisySymbol(name) {
			continue
		}
		parts := SplitIdentifier(name)
		// Favor multi-word domain symbols (e.g. MarkReturnCleared, ResolvePrompt) over single generic nouns
		if len(parts) >= 2 {
			score += 12
		}
		if len(parts) >= 3 {
			score += 5
		}
		meaning := extractLeadingComment(lines, i)
		if meaning == "" {
			meaning = fmt.Sprintf("%s %s in %s", strings.ToUpper(lang[:1])+lang[1:], symKind, filepath.ToSlash(rel))
		}
		out = append(out, Entry{
			Term:     name,
			Aliases:  buildAliases(name),
			Meaning:  meaning,
			Ref:      filepath.ToSlash(rel),
			Kind:     "symbol",
			Language: lang,
			Score:    score,
		})
		symbolsAdded++
	}
	return out
}

func scanMakefile(rel, abs string) []Entry {
	raw, err := os.ReadFile(abs)
	if err != nil || len(raw) > maxFileBytes {
		return nil
	}
	var out []Entry
	for _, line := range strings.Split(string(raw), "\n") {
		m := reMakeTgt.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		tgt := m[1]
		if isNoisySymbol(tgt) || strings.HasPrefix(tgt, ".") {
			continue
		}
		out = append(out, Entry{
			Term:    "make " + tgt,
			Aliases: buildAliases(tgt, "make "+tgt),
			Meaning: fmt.Sprintf("Makefile target %q in %s", tgt, filepath.ToSlash(rel)),
			Ref:     filepath.ToSlash(rel),
			Kind:    "task",
			Score:   60,
		})
	}
	return out
}

func scanPackageJSON(rel, abs string) []Entry {
	raw, err := os.ReadFile(abs)
	if err != nil || len(raw) > maxFileBytes {
		return nil
	}
	var pkg struct {
		Name    string            `json:"name"`
		Scripts map[string]string `json:"scripts"`
	}
	if json.Unmarshal(raw, &pkg) != nil {
		return nil
	}
	var out []Entry
	keys := make([]string, 0, len(pkg.Scripts))
	for k := range pkg.Scripts {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if isNoisySymbol(k) {
			continue
		}
		cmd := strings.TrimSpace(pkg.Scripts[k])
		if utf8.RuneCountInString(cmd) > 70 {
			cmd = string([]rune(cmd)[:69]) + "..."
		}
		out = append(out, Entry{
			Term:    k,
			Aliases: buildAliases(k, "npm run "+k),
			Meaning: fmt.Sprintf("Package script (%s) in %s", cmd, filepath.ToSlash(rel)),
			Ref:     filepath.ToSlash(rel),
			Kind:    "task",
			Score:   62,
		})
	}
	return out
}

func scanMarkdownDoc(rel, abs string) []Entry {
	raw, err := os.ReadFile(abs)
	if err != nil || len(raw) > maxFileBytes {
		return nil
	}
	base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	if isNoisySymbol(base) {
		return nil
	}
	title := ""
	sc := bufio.NewScanner(strings.NewReader(string(raw)))
	for i := 0; sc.Scan() && i < 20; i++ {
		if m := reMDHeading.FindStringSubmatch(strings.TrimSpace(sc.Text())); m != nil {
			title = cleanDocLine(m[1])
			break
		}
	}
	if title == "" {
		title = fmt.Sprintf("Documentation file %s", filepath.ToSlash(rel))
	}
	return []Entry{{
		Term:    base,
		Aliases: buildAliases(base),
		Meaning: title,
		Ref:     filepath.ToSlash(rel),
		Kind:    "doc",
		Score:   55,
	}}
}

// Scan inspects a local directory offline and returns ranked project glossary entries.
func Scan(opts Options) (Report, error) {
	t0 := time.Now()
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		dir = "."
	}
	absRoot, err := filepath.Abs(dir)
	if err != nil {
		return Report{}, err
	}
	info, err := os.Stat(absRoot)
	if err != nil || !info.IsDir() {
		return Report{}, fmt.Errorf("not a directory: %s", dir)
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	ignored := loadGitignoreDirs(absRoot)

	var candidates []Entry
	filesScanned := 0

	err = filepath.WalkDir(absRoot, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == absRoot {
			return nil
		}
		name := d.Name()
		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return nil
		}
		relSlash := filepath.ToSlash(rel)

		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		if d.IsDir() {
			low := strings.ToLower(name)
			if strings.HasPrefix(name, ".") || skipDirs[low] || ignored[relSlash] || ignored[name] {
				return filepath.SkipDir
			}
			return nil
		}
		if filesScanned >= maxFilesScanned {
			return filepath.SkipAll
		}
		if strings.HasPrefix(name, ".") || isSensitiveFile(name) || isTestFile(relSlash) || ignored[relSlash] {
			return nil
		}

		ext := filepath.Ext(name)
		lang := langForExt(ext)
		switch {
		case lang != "":
			filesScanned++
			candidates = append(candidates, scanSourceFile(relSlash, path, lang)...)
		case name == "Makefile" || name == "GNUmakefile":
			filesScanned++
			candidates = append(candidates, scanMakefile(relSlash, path)...)
		case name == "package.json":
			filesScanned++
			candidates = append(candidates, scanPackageJSON(relSlash, path)...)
		case opts.IncludeDocs && strings.EqualFold(ext, ".md"):
			filesScanned++
			candidates = append(candidates, scanMarkdownDoc(relSlash, path)...)
		}
		return nil
	})
	if err != nil && !errors.Is(err, filepath.SkipAll) {
		return Report{}, err
	}

	// Sort deterministically by score desc, then multi-word preference, then path/term.
	slices.SortFunc(candidates, func(a, b Entry) int {
		return cmp.Or(
			cmp.Compare(b.Score, a.Score),
			cmp.Compare(a.Ref, b.Ref),
			cmp.Compare(strings.ToLower(a.Term), strings.ToLower(b.Term)),
		)
	})

	// Group candidates by top directory so round-robin selection covers the whole repository evenly.
	dirBuckets := make(map[string][]Entry)
	var dirOrder []string
	seenTerm := make(map[string]bool, len(candidates))
	perFile := make(map[string]int)
	for _, c := range candidates {
		key := strings.ToLower(strings.TrimSpace(c.Term))
		if key == "" || seenTerm[key] || perFile[c.Ref] >= 4 {
			continue
		}
		seenTerm[key] = true
		perFile[c.Ref]++
		dirKey := filepath.ToSlash(filepath.Dir(c.Ref))
		if _, ok := dirBuckets[dirKey]; !ok {
			dirOrder = append(dirOrder, dirKey)
		}
		dirBuckets[dirKey] = append(dirBuckets[dirKey], c)
	}
	slices.Sort(dirOrder)

	selected := make([]Entry, 0, min(limit, len(candidates)))
	for round := 0; len(selected) < limit; round++ {
		addedInRound := 0
		for _, dk := range dirOrder {
			if round < len(dirBuckets[dk]) {
				selected = append(selected, dirBuckets[dk][round])
				addedInRound++
				if len(selected) >= limit {
					break
				}
			}
		}
		if addedInRound == 0 {
			break
		}
	}

	return Report{
		RootDir:      absRoot,
		FilesScanned: filesScanned,
		DurationMS:   float64(time.Since(t0).Microseconds()) / 1000.0,
		Entries:      selected,
	}, nil
}

// FormatTSV renders entries in the portable 5-column project-glossary.tsv format.
func FormatTSV(entries []Entry) string {
	var b strings.Builder
	b.WriteString("term\taliases\tmeaning\tnot_when\tref\n")
	clean := func(s string) string {
		s = strings.ReplaceAll(s, "\t", " ")
		s = strings.ReplaceAll(s, "\r", " ")
		s = strings.ReplaceAll(s, "\n", " ")
		return strings.TrimSpace(s)
	}
	for _, e := range entries {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\n",
			clean(e.Term),
			clean(strings.Join(e.Aliases, ",")),
			clean(e.Meaning),
			clean(strings.Join(e.NotWhen, ",")),
			clean(e.Ref),
		)
	}
	return b.String()
}

// FormatMarkdown renders entries as a clean Markdown table ready for AGENTS.md / CLAUDE.md.
func FormatMarkdown(rep Report) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Project Glossary (%d entries · %d files scanned in %.1f ms)\n\n",
		len(rep.Entries), rep.FilesScanned, rep.DurationMS)
	b.WriteString("| Term | Aliases | Meaning | Path |\n")
	b.WriteString("| --- | --- | --- | --- |\n")
	esc := func(s string) string {
		return strings.ReplaceAll(strings.TrimSpace(s), "|", "\\|")
	}
	for _, e := range rep.Entries {
		fmt.Fprintf(&b, "| `%s` | %s | %s | `%s` |\n",
			esc(e.Term), esc(strings.Join(e.Aliases, ", ")), esc(e.Meaning), esc(e.Ref))
	}
	return b.String()
}

// ToTermEntries converts scanned entries into lexicon.TermEntry values with absolute verified refs.
func ToTermEntries(rep Report) []lexicon.TermEntry {
	out := make([]lexicon.TermEntry, 0, len(rep.Entries))
	for _, e := range rep.Entries {
		ref := e.Ref
		if ref != "" && !filepath.IsAbs(ref) {
			ref = filepath.Join(rep.RootDir, filepath.FromSlash(ref))
		}
		out = append(out, lexicon.TermEntry{
			Term:    e.Term,
			Meaning: e.Meaning,
			Aliases: e.Aliases,
			NotWhen: e.NotWhen,
			Ref:     ref,
			Kind:    "ref",
			Source:  "codemap",
		})
	}
	return out
}

// CheckGlossary verifies every relative ref in a project-glossary.tsv stays within rootDir and exists on disk.
func CheckGlossary(glossaryPath, rootDir string) (CheckReport, error) {
	if strings.TrimSpace(rootDir) == "" {
		rootDir = filepath.Dir(glossaryPath)
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return CheckReport{}, err
	}
	resolvedRoot, err := filepath.EvalSymlinks(absRoot)
	if err != nil {
		resolvedRoot = absRoot
	}
	f, err := os.Open(glossaryPath)
	if err != nil {
		return CheckReport{}, err
	}
	defer f.Close()

	r := csv.NewReader(f)
	r.Comma = '\t'
	r.FieldsPerRecord = -1
	r.LazyQuotes = true

	rep := CheckReport{GlossaryPath: glossaryPath, RootDir: absRoot}
	refIdx, termIdx := 4, 0
	lineNum := 0

	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return rep, fmt.Errorf("line %d: %w", lineNum+1, err)
		}
		lineNum++
		if len(rec) == 0 || strings.HasPrefix(strings.TrimSpace(rec[0]), "#") {
			continue
		}
		if lineNum == 1 && strings.EqualFold(strings.TrimSpace(rec[0]), "term") {
			for i, col := range rec {
				switch strings.ToLower(strings.TrimSpace(col)) {
				case "term":
					termIdx = i
				case "ref", "path":
					refIdx = i
				}
			}
			continue
		}
		if termIdx >= len(rec) || refIdx >= len(rec) {
			continue
		}
		term := strings.TrimSpace(rec[termIdx])
		rawRef := strings.TrimSpace(rec[refIdx])
		if term == "" || rawRef == "" {
			continue
		}
		rep.Checked++

		if lexicon.IsRemoteRef(rawRef) {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "remote_ref_not_allowed_in_portable_glossary"})
			continue
		}
		if filepath.IsAbs(rawRef) || strings.HasPrefix(rawRef, "~") {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "absolute_path_not_portable"})
			continue
		}

		// Strip optional :line or #anchor suffix before checking file existence.
		filePart := rawRef
		lineSpec := 0
		if base, frag, ok := strings.Cut(filePart, "#"); ok {
			filePart = base
			_ = frag
		}
		if idx := strings.LastIndexByte(filePart, ':'); idx > 0 {
			if n, convErr := strconv.Atoi(filePart[idx+1:]); convErr == nil && n > 0 {
				lineSpec = n
				filePart = filePart[:idx]
			}
		}

		cleaned := filepath.Clean(filepath.FromSlash(filePart))
		if cleaned == ".." || strings.HasPrefix(cleaned, ".."+string(filepath.Separator)) {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "path_escapes_root"})
			continue
		}
		target := filepath.Join(absRoot, cleaned)
		if isSensitiveFile(filepath.Base(target)) {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "sensitive_file"})
			continue
		}
		st, statErr := os.Stat(target)
		if statErr != nil {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "not_found"})
			continue
		}
		resolvedTarget, err := filepath.EvalSymlinks(target)
		if err != nil {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "broken_symlink"})
			continue
		}
		relCheck, err := filepath.Rel(resolvedRoot, resolvedTarget)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
			rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: "symlink_escapes_root"})
			continue
		}
		if lineSpec > 0 && !st.IsDir() {
			if raw, rerr := os.ReadFile(target); rerr == nil {
				totalLines := strings.Count(string(raw), "\n") + 1
				if lineSpec > totalLines {
					rep.Issues = append(rep.Issues, CheckIssue{Line: lineNum, Term: term, Ref: rawRef, Reason: fmt.Sprintf("line_%d_exceeds_%d", lineSpec, totalLines)})
					continue
				}
			}
		}
		rep.Valid++
	}
	rep.BrokenCount = len(rep.Issues)
	return rep, nil
}
