package main

import (
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/rfc1180/englessias/skills"
)

// modeBrief returns just the requested instructions plus the shared scope limits.
func modeBrief(kit fs.FS, lang, mode string) ([]byte, error) {
	if mode != "quick" && mode != "full" && mode != "panel" && mode != "sources" && mode != "weekly" && mode != "rounds" {
		return nil, fmt.Errorf("choose quick, full, panel, sources, weekly or rounds")
	}
	name := "references/modes.md"
	if lang == "ru" {
		name = "references/modes.ru.md"
	}
	data, err := fs.ReadFile(kit, name)
	if err != nil {
		return nil, err
	}
	_, rest, ok := strings.Cut(string(data), "<!-- "+mode+" -->")
	body, _, next := strings.Cut(rest, "<!--")
	_, ending, end := strings.Cut(string(data), "<!-- end -->")
	if !ok || !next || !end || strings.TrimSpace(body) == "" {
		return nil, fmt.Errorf("incomplete reading instructions")
	}
	return []byte(strings.TrimSpace(body) + "\n\n" + strings.TrimSpace(ending) + "\n"), nil
}

// cmdStudy only exports bundled resources. It never opens a user profile,
// looks for transcripts or starts the optional Python tools.
func cmdStudy(args []string, stdout io.Writer) error {
	var lang, out, mode string
	var export bool
	flags, err := parseFlags("study", args, stdout, 0, "", func(f *flag.FlagSet) {
		f.Func("mode", "Select quick, full, panel, sources, weekly or rounds reading instructions", func(value string) error {
			if value == "" {
				return fmt.Errorf("empty mode")
			}
			mode = value
			return nil
		})
		f.StringVar(&lang, "lang", "en", "Language of the printable guide (en or ru)")
		f.Func("out", "Write the complete offline study kit to a new directory", func(path string) error {
			if strings.TrimSpace(path) == "" {
				return fmt.Errorf("empty directory name")
			}
			export = true
			out = path
			return nil
		})
		f.Usage = func() {
			fmt.Fprintln(stdout, "Usage: englessias study [--lang en|ru] [--mode quick|full|panel|sources|weekly|rounds] [--out NEW_DIRECTORY]")
			fmt.Fprintln(stdout, "Print an agent brief, or export both guides and the local study tools. No history is read.")
			f.PrintDefaults()
		}
	})
	if err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("study takes no positional arguments")
	}
	if lang != "en" && lang != "ru" {
		return fmt.Errorf("use --lang en or --lang ru")
	}
	kit, err := fs.Sub(skills.Study, "englessias")
	if err != nil {
		return err
	}
	var brief []byte
	if mode != "" {
		brief, err = modeBrief(kit, lang, mode)
		if err != nil {
			return err
		}
	}
	if !export {
		if brief != nil {
			_, err = stdout.Write(brief)
			return err
		}
		guide := "references/start.md"
		if lang == "ru" {
			guide = "references/start.ru.md"
		}
		b, e := fs.ReadFile(kit, guide)
		if e != nil {
			return e
		}
		_, e = stdout.Write(b)
		return e
	}

	// Claim a new leaf exclusively. Refuse existing directories and symlinks.
	if err = os.Mkdir(out, 0700); err != nil {
		return fmt.Errorf("create study directory: %w", err)
	}
	err = fs.WalkDir(kit, ".", func(p string, entry fs.DirEntry, e error) error {
		if e != nil || p == "." {
			return e
		}
		dest := filepath.Join(out, filepath.FromSlash(p))
		if entry.IsDir() {
			return os.Mkdir(dest, 0700)
		}
		b, e := fs.ReadFile(kit, p)
		if e != nil {
			return e
		}
		f, e := os.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(b)
		closed := f.Close()
		if e != nil {
			return e
		}
		return closed
	})
	if err != nil {
		return fmt.Errorf("incomplete study kit: %w", err)
	}
	if brief != nil {
		// Keep the selected file beside the references so its links remain valid.
		path := filepath.Join(out, "references", "selected.md")
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e != nil {
			return e
		}
		_, e = f.Write(brief)
		closeErr := f.Close()
		if e != nil {
			return e
		}
		if closeErr != nil {
			return closeErr
		}
		_, err = fmt.Fprintln(stdout, path)
		return err
	}
	if lang == "ru" {
		_, err = fmt.Fprintf(stdout, "Готово. Откройте %s или передайте агенту %s.\n", filepath.Join(out, "references", "start.ru.md"), filepath.Join(out, "SKILL.md"))
	} else {
		_, err = fmt.Fprintf(stdout, "Start with %s or give your agent %s.\n", filepath.Join(out, "references", "start.md"), filepath.Join(out, "SKILL.md"))
	}
	return err
}
