//go:build !js

// Command ruglossary builds the static Russian reference alongside the downloadable files.
package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/rfc1180/englessias/internal/lexicon"
)

//go:embed index.tmpl
var page string

type pack struct {
	ID, Title string
	Entries   []lexicon.TermEntry
}

func load(dir string) ([]pack, string, error) {
	groups := []pack{
		{ID: "data", Title: "Базы данных и аналитика"},
		{ID: "infra", Title: "Код и инфраструктура"},
		{ID: "web", Title: "Веб-разработка"},
		{ID: "agents", Title: "ИИ и инструменты"},
	}
	const header = "term\taliases\tmeaning\tcontext\tref\n"
	var merged strings.Builder
	merged.WriteString(header)
	seen := map[string]bool{}
	for i := range groups {
		g := &groups[i]
		raw, err := os.ReadFile(filepath.Join(dir, g.ID+".tsv"))
		if err != nil {
			return nil, "", err
		}
		text := strings.ReplaceAll(string(raw), "\r\n", "\n")
		rows, ok := strings.CutPrefix(text, header)
		entries := lexicon.ParseTSV(text, "glossary")
		if !ok || len(entries) == 0 || len(entries) != strings.Count(strings.TrimSpace(rows), "\n")+1 {
			return nil, "", fmt.Errorf("invalid rows in %s", g.ID)
		}
		for _, e := range entries {
			key := strings.ToLower(e.Term)
			if seen[key] || len(e.Aliases) == 0 || !strings.HasPrefix(e.Ref, "https://") {
				return nil, "", fmt.Errorf("invalid or duplicate entry %s", e.Term)
			}
			seen[key] = true
		}
		g.Entries = entries
		merged.WriteString(strings.TrimSpace(rows) + "\n")
	}
	return groups, merged.String(), nil
}

func build(dir string) error {
	groups, merged, err := load(dir)
	if err != nil {
		return err
	}
	var names, md strings.Builder
	md.WriteString("# Русский словарь для разработки\n\nВозможные значения слов после диктовки. Учитывай контекст. Ссылка ведёт на документацию по термину.\n")
	total := 0
	for _, g := range groups {
		fmt.Fprintf(&md, "\n## %s\n\n", g.Title)
		for _, e := range g.Entries {
			total++
			fmt.Fprintln(&names, e.Term)
			fmt.Fprintf(&md, "- [%s](%s) — %s. Варианты написания — %s.", e.Term, e.Ref, e.Meaning, strings.Join(e.Aliases, ", "))
			if len(e.NotWhen) > 0 {
				fmt.Fprintf(&md, " Исключения — %s.", strings.Join(e.NotWhen, ", "))
			}
			md.WriteString("\n")
		}
	}
	for name, content := range map[string]string{"ru-it.tsv": merged, "vocab.txt": names.String(), "glossary.md": md.String()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0644); err != nil {
			return err
		}
	}
	slug := func(term string) string { return strings.ReplaceAll(strings.ToLower(term), " ", "-") }
	t, err := template.New("index").Funcs(template.FuncMap{"slug": slug}).Parse(page)
	if err != nil {
		return err
	}
	out, err := os.Create(filepath.Join(dir, "index.html"))
	if err != nil {
		return err
	}
	err = t.Execute(out, struct {
		Groups []pack
		Count  int
	}{groups, total})
	closeErr := out.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run ./cmd/ruglossary <copied docs/ru/slovar directory>")
	}
	if err := build(os.Args[1]); err != nil {
		log.Fatal(err)
	}
}
