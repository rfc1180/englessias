package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/rfc1180/englessias/internal/codemap"
	"github.com/rfc1180/englessias/internal/lexicon"
)

func cmdMap(args []string, stdout io.Writer) error {
	var dir, format, outPath, checkPath string
	var skillsDirs, binDirs, projectsDirs multiFlag
	var limit int
	var includeDocs, doImport, asJSON bool

	_, err := parseFlags("map", args, stdout, 0, "englessias map [--dir DIR | --skills-dir DIR --bin-dir DIR --projects-dir DIR] [--format tsv|json|md] [--limit N] [--out FILE] [--import] [--check FILE]", func(fs *flag.FlagSet) {
		fs.StringVar(&dir, "dir", ".", "Repository or project directory to scan offline.")
		fs.Var(&skillsDirs, "skills-dir", "Explicit directory of agent skills (*/SKILL.md) to map (repeatable).")
		fs.Var(&binDirs, "bin-dir", "Explicit directory of documented CLI scripts to map (repeatable).")
		fs.Var(&projectsDirs, "projects-dir", "Explicit directory of git repositories (*/.git + README.md) to map (repeatable).")
		fs.StringVar(&format, "format", "tsv", "Output format: tsv (project-glossary.tsv), json, or md.")
		fs.IntVar(&limit, "limit", 40, "Maximum number of glossary entries to output.")
		fs.BoolVar(&includeDocs, "include-docs", true, "Include top-level Markdown guides alongside code modules and symbols.")
		fs.StringVar(&outPath, "out", "", "Write generated glossary to FILE (e.g. project-glossary.tsv).")
		fs.BoolVar(&doImport, "import", false, "Import discovered entries (with verified local refs) into the active lexicon.")
		fs.StringVar(&checkPath, "check", "", "Verify all relative refs in an existing project-glossary.tsv against --dir.")
		fs.BoolVar(&asJSON, "json", false, "Output structured JSON (shorthand for --format json, or JSON output for --check).")
	})
	if err != nil {
		return err
	}

	if strings.TrimSpace(checkPath) != "" {
		rep, err := codemap.CheckGlossary(checkPath, dir)
		if err != nil {
			return err
		}
		if asJSON || strings.EqualFold(format, "json") {
			if err := writeJSON(stdout, rep); err != nil {
				return err
			}
		} else if rep.BrokenCount == 0 {
			fmt.Fprintf(stdout, "PASS: %d/%d project glossary refs valid (%s)\n", rep.Valid, rep.Checked, rep.GlossaryPath)
		} else {
			fmt.Fprintf(stdout, "FAIL: %d broken of %d checked refs (%s)\n", rep.BrokenCount, rep.Checked, rep.GlossaryPath)
			for _, iss := range rep.Issues {
				fmt.Fprintf(stdout, "  - line %d: %s -> %s [%s]\n", iss.Line, iss.Term, iss.Ref, iss.Reason)
			}
		}
		if rep.BrokenCount > 0 {
			return errSilentFail
		}
		return nil
	}

	if asJSON {
		format = "json"
	}
	format = strings.ToLower(strings.TrimSpace(format))
	if format != "tsv" && format != "json" && format != "md" {
		return fmt.Errorf("unsupported --format %q: use tsv, json, or md", format)
	}

	var rep codemap.Report
	if len(skillsDirs) > 0 || len(binDirs) > 0 || len(projectsDirs) > 0 {
		rep, err = codemap.ScanWorkspace(codemap.WorkspaceOptions{
			SkillsDirs:   skillsDirs,
			BinDirs:      binDirs,
			ProjectsDirs: projectsDirs,
			Limit:        limit,
		})
	} else {
		rep, err = codemap.Scan(codemap.Options{
			Dir:         dir,
			Limit:       limit,
			IncludeDocs: includeDocs,
		})
	}
	if err != nil {
		return err
	}

	if doImport {
		entries := codemap.ToTermEntries(rep)
		payload, err := json.Marshal(entries)
		if err != nil {
			return err
		}
		added, err := lexicon.ImportJSONText(string(payload), "", "codemap")
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Imported %d project entries from %s (%d files scanned in %.1f ms)\n",
			added, rep.RootDir, rep.FilesScanned, rep.DurationMS)
		if strings.TrimSpace(outPath) == "" {
			return nil
		}
	}

	var rendered string
	switch format {
	case "tsv":
		rendered = codemap.FormatTSV(rep.Entries)
	case "md":
		rendered = codemap.FormatMarkdown(rep)
	case "json":
		raw, err := json.MarshalIndent(rep, "", "  ")
		if err != nil {
			return err
		}
		rendered = string(raw) + "\n"
	}

	if strings.TrimSpace(outPath) != "" {
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		tmp := outPath + ".tmp"
		if err := os.WriteFile(tmp, []byte(rendered), 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, outPath); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		fmt.Fprintf(stdout, "Mapped %d terms from %d files in %.1f ms -> %s\n",
			len(rep.Entries), rep.FilesScanned, rep.DurationMS, outPath)
		return nil
	}

	_, err = io.WriteString(stdout, rendered)
	return err
}
