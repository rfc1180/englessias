package codemap

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/privacy"
)

// WorkspaceOptions configures explicit, user-supplied directory discovery for local
// skills (SKILL.md), documented CLI scripts, and git repositories.
// Zero paths are auto-scanned unless explicitly passed.
type WorkspaceOptions struct {
	SkillsDirs   []string
	BinDirs      []string
	ProjectsDirs []string
	Limit        int
}

var (
	reDistinctCmdName = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*$`)
	reSecretLikeDesc  = regexp.MustCompile(`(?i)(password|passwd|token|secret|api[_-]?key)\s*[=:]\s*\S`)
)

// ScanWorkspace discovers documented skills, CLI scripts, and git projects strictly inside
// the directories explicitly listed in opts. Entries without safe descriptions are skipped.
func ScanWorkspace(opts WorkspaceOptions) (Report, error) {
	t0 := time.Now()
	limit := opts.Limit
	if limit <= 0 {
		limit = defaultLimit
	}
	var all []Entry
	seen := make(map[string]bool)
	filesScanned := 0

	addEntry := func(e Entry) {
		norm := strings.ToLower(strings.TrimSpace(e.Term))
		if norm == "" || seen[norm] || e.Meaning == "" {
			return
		}
		if privacy.ContainsSensitiveData(e.Term) || privacy.ContainsSensitiveData(e.Meaning) {
			return
		}
		seen[norm] = true
		all = append(all, e)
	}

	for _, rawDir := range opts.SkillsDirs {
		dir := config.ExpandHome(strings.TrimSpace(rawDir))
		if dir == "" {
			continue
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range ents {
			if !de.IsDir() && de.Type()&os.ModeSymlink == 0 {
				continue
			}
			skillDir := filepath.Join(dir, de.Name())
			skillMD := filepath.Join(skillDir, "SKILL.md")
			raw, err := os.ReadFile(skillMD)
			if err != nil {
				continue
			}
			filesScanned++
			name := de.Name()
			if !isDistinctToolName(name) {
				continue
			}
			desc := extractSkillDescription(raw)
			if desc == "" {
				continue
			}
			addEntry(Entry{
				Term:    name,
				Meaning: cleanWorkspaceDesc("Agent skill: "+desc, maxMeaningRunes),
				Ref:     skillDir,
				Kind:    "skill",
				Score:   90,
			})
		}
	}

	for _, rawDir := range opts.BinDirs {
		dir := config.ExpandHome(strings.TrimSpace(rawDir))
		if dir == "" {
			continue
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range ents {
			name := de.Name()
			if !isDistinctToolName(name) || isSensitiveFile(name) {
				continue
			}
			full := filepath.Join(dir, name)
			fi, err := os.Stat(full)
			if err != nil || !fi.Mode().IsRegular() || fi.Mode()&0o111 == 0 {
				continue
			}
			filesScanned++
			desc := extractScriptHeaderComment(full, name)
			if desc == "" {
				continue
			}
			addEntry(Entry{
				Term:    name,
				Meaning: cleanWorkspaceDesc(desc, maxMeaningRunes),
				Ref:     full,
				Kind:    "command",
				Score:   85,
			})
		}
	}

	for _, rawDir := range opts.ProjectsDirs {
		dir := config.ExpandHome(strings.TrimSpace(rawDir))
		if dir == "" {
			continue
		}
		ents, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, de := range ents {
			if !de.IsDir() {
				continue
			}
			name := de.Name()
			if !isDistinctToolName(strings.ToLower(name)) {
				continue
			}
			projDir := filepath.Join(dir, name)
			gitInfo, err := os.Stat(filepath.Join(projDir, ".git"))
			if err != nil || !gitInfo.IsDir() {
				continue
			}
			readmePath := filepath.Join(projDir, "README.md")
			raw, err := os.ReadFile(readmePath)
			if err != nil {
				continue
			}
			filesScanned++
			desc := extractReadmeSummary(raw)
			if desc == "" {
				continue
			}
			addEntry(Entry{
				Term:    name,
				Meaning: cleanWorkspaceDesc("Project: "+desc, maxMeaningRunes),
				Ref:     projDir,
				Kind:    "project",
				Score:   80,
			})
		}
	}

	slices.SortFunc(all, func(a, b Entry) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(strings.ToLower(a.Term), strings.ToLower(b.Term)))
	})
	if len(all) > limit {
		all = all[:limit]
	}
	return Report{
		RootDir:      "workspace",
		FilesScanned: filesScanned,
		DurationMS:   float64(time.Since(t0).Microseconds()) / 1000.0,
		Entries:      all,
	}, nil
}

func isDistinctToolName(name string) bool {
	if !reDistinctCmdName.MatchString(name) || len(name) < 4 {
		return false
	}
	if genericNames[name] {
		return false
	}
	if !strings.ContainsRune(name, '-') && linguistics.IsCommonWord(name, []string{"en", "ru"}) {
		return false
	}
	return true
}

func cleanWorkspaceDesc(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" || reSecretLikeDesc.MatchString(s) {
		return ""
	}
	if utf8.RuneCountInString(s) > maxRunes {
		cut := string([]rune(s)[:maxRunes])
		if i := strings.LastIndexAny(cut, ".;"); i > maxRunes/2 {
			cut = cut[:i]
		} else if i := strings.LastIndex(cut, " "); i > 0 {
			cut = cut[:i]
		}
		s = cut
	}
	return strings.TrimRight(s, " ,;:")
}

func extractSkillDescription(raw []byte) string {
	if len(raw) > 4096 {
		raw = raw[:4096]
	}
	lines := strings.Split(strings.ToValidUTF8(string(raw), ""), "\n")
	for i, l := range lines {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "description:"); ok {
			v = strings.Trim(strings.TrimSpace(v), `"'>|-`)
			if v == "" && i+1 < len(lines) {
				v = strings.TrimSpace(lines[i+1])
			}
			return v
		}
	}
	return ""
}

func extractScriptHeaderComment(path, name string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	buf := make([]byte, 3072)
	n, _ := f.Read(buf)
	if n == 0 || strings.IndexByte(string(buf[:n]), 0) >= 0 {
		return ""
	}
	text := strings.ToValidUTF8(string(buf[:n]), "")
	quote := ""
	for _, line := range strings.Split(text, "\n") {
		s := strings.TrimSpace(line)
		switch {
		case quote != "":
			before, _, closed := strings.Cut(s, quote)
			if s = strings.TrimSpace(before); closed {
				quote = ""
			}
		case strings.HasPrefix(s, `"""`) || strings.HasPrefix(s, `'''`):
			quote = s[:3]
			before, _, closed := strings.Cut(s[3:], quote)
			if s = strings.TrimSpace(before); closed {
				quote = ""
			}
		case strings.HasPrefix(s, "#!") || strings.Contains(s, "coding:"):
			continue
		case strings.HasPrefix(s, "//"):
			s = strings.TrimSpace(strings.TrimLeft(s, "/"))
		case strings.HasPrefix(s, "#"):
			s = strings.TrimSpace(strings.TrimLeft(s, "#"))
		case s == "" || strings.HasPrefix(s, "set ") || strings.HasPrefix(s, "setopt ") || strings.HasPrefix(s, "from __future__"):
			continue
		default:
			return ""
		}
		if utf8.RuneCountInString(s) >= 15 {
			for _, pref := range []string{name + ":", name + " —", name + " -", name + " –"} {
				if v, ok := strings.CutPrefix(s, pref); ok {
					s = strings.TrimSpace(v)
				}
			}
			return s
		}
	}
	return ""
}

func extractReadmeSummary(raw []byte) string {
	if len(raw) > 6144 {
		raw = raw[:6144]
	}
	for _, l := range strings.Split(strings.ToValidUTF8(string(raw), ""), "\n") {
		s := strings.Trim(strings.TrimSpace(l), "*_> ")
		if utf8.RuneCountInString(s) < 25 || strings.ContainsAny(s[:1], "#<![|`-") {
			continue
		}
		if r, _ := utf8.DecodeRuneInString(s); !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			continue
		}
		return s
	}
	return ""
}
