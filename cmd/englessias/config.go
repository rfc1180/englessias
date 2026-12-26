package main

import (
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rfc1180/englessias/internal/config"
)

func cmdConfig(args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "show" {
		rest := args
		if len(rest) > 0 && rest[0] == "show" {
			rest = rest[1:]
		}
		var asJSON bool
		if _, err := parseFlags("config show", rest, stdout, 0, "englessias config [show] [--json]", func(fs *flag.FlagSet) {
			fs.BoolVar(&asJSON, "json", false, "Output active config as JSON.")
		}); err != nil {
			return err
		}
		root := config.ResolveBase("")
		cfg, err := config.Load(root, true)
		if err != nil {
			return err
		}
		if asJSON {
			return writeJSON(stdout, cfg)
		}
		fmt.Fprintf(stdout, "Config path:     %s\n", filepath.Join(root, "config.json"))
		fmt.Fprintf(stdout, "Languages:       %s\n", strings.Join(cfg.Languages, ", "))
		fmt.Fprintf(stdout, "Max hints:       %d\n", cfg.MaxHintsPerPrompt)
		fmt.Fprintf(stdout, "Max hint chars:  %d\n", cfg.MaxHintChars)
		fmt.Fprintf(stdout, "Inline memory:   %s\n", condStr(cfg.AllowInlineMemory, "enabled", "disabled"))
		fmt.Fprintf(stdout, "History sources: %d\n", len(cfg.HistorySources))
		fmt.Fprintf(stdout, "Skip prefixes:   %d\n", len(cfg.SkipPrefixes))
		for _, p := range cfg.SkipPrefixes {
			fmt.Fprintf(stdout, "  - %s\n", p)
		}
		return nil
	}

	switch args[0] {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, `usage: englessias config <subcommand> [flags]

Subcommands:
  show [--json]                                  Show active config
  set [--max-hints N] [--max-chars N]            Update config settings
      [--languages ru,en] [--inline-memory bool]
  skip-prefix list [--json]                      List prompt prefixes skipped by hooks and audits
  skip-prefix add <prefix> [prefix...]           Add one or more robot/template prompt prefixes
  skip-prefix remove <prefix> [prefix...]        Remove one or more skip prefixes`)
		return nil

	case "set":
		var maxHints, maxChars int
		var languages, inlineMem string
		if _, err := parseFlags("config set", args[1:], stdout, 0, "englessias config set [--max-hints N] [--max-chars N] [--languages ru,en] [--inline-memory true|false]", func(fs *flag.FlagSet) {
			fs.IntVar(&maxHints, "max-hints", 0, "Maximum hints injected per prompt (>= 1).")
			fs.IntVar(&maxChars, "max-chars", 0, "Maximum total hint characters per prompt (>= 80).")
			fs.StringVar(&languages, "languages", "", "Comma-separated language codes (e.g. ru,en).")
			fs.StringVar(&inlineMem, "inline-memory", "", "Enable or disable inline chat memory commands (true|false).")
		}); err != nil {
			return err
		}
		root, err := config.EnsureDataDir("")
		if err != nil {
			return err
		}
		cfg, err := config.Load(root, true)
		if err != nil {
			return err
		}
		changed := false
		if maxHints > 0 {
			cfg.MaxHintsPerPrompt, changed = maxHints, true
		}
		if maxChars > 0 {
			if maxChars < 80 {
				return fmt.Errorf("--max-chars must be >= 80")
			}
			cfg.MaxHintChars, changed = maxChars, true
		}
		if strings.TrimSpace(languages) != "" {
			var list []string
			for _, part := range splitCSV(languages) {
				if code := strings.ToLower(strings.TrimSpace(part)); code != "" && !slices.Contains(list, code) {
					list = append(list, code)
				}
			}
			if len(list) == 0 {
				return fmt.Errorf("--languages must specify at least one language code")
			}
			cfg.Languages, changed = list, true
		}
		if strings.TrimSpace(inlineMem) != "" {
			switch strings.ToLower(strings.TrimSpace(inlineMem)) {
			case "true", "1", "yes", "on":
				cfg.AllowInlineMemory, changed = true, true
			case "false", "0", "no", "off":
				cfg.AllowInlineMemory, changed = false, true
			default:
				return fmt.Errorf("invalid --inline-memory %q: use true or false", inlineMem)
			}
		}
		if !changed {
			return fmt.Errorf("no settings specified; pass --max-hints, --max-chars, --languages, or --inline-memory")
		}
		saved, err := config.Save(cfg, root)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Updated %s (languages=%s, max_hints=%d, max_chars=%d, inline_memory=%v)\n",
			saved, strings.Join(cfg.Languages, ","), cfg.MaxHintsPerPrompt, cfg.MaxHintChars, cfg.AllowInlineMemory)
		return nil

	case "skip-prefix":
		return cmdConfigSkipPrefix(args[1:], stdout)

	default:
		return fmt.Errorf("unknown config subcommand %q (use show, set, or skip-prefix)", args[0])
	}
}

func cmdConfigSkipPrefix(args []string, stdout io.Writer) error {
	if len(args) == 0 || args[0] == "list" {
		rest := args
		if len(rest) > 0 && rest[0] == "list" {
			rest = rest[1:]
		}
		var asJSON bool
		if _, err := parseFlags("config skip-prefix list", rest, stdout, 0, "", func(fs *flag.FlagSet) {
			fs.BoolVar(&asJSON, "json", false, "Output skip prefixes as JSON.")
		}); err != nil {
			return err
		}
		cfg, err := config.Load(config.ResolveBase(""), true)
		if err != nil {
			return err
		}
		if asJSON {
			out := cfg.SkipPrefixes
			if out == nil {
				out = []string{}
			}
			return writeJSON(stdout, out)
		}
		if len(cfg.SkipPrefixes) == 0 {
			fmt.Fprintln(stdout, "(no skip_prefixes configured)")
			return nil
		}
		for _, p := range cfg.SkipPrefixes {
			fmt.Fprintln(stdout, p)
		}
		return nil
	}

	sub := args[0]
	vals := args[1:]
	if len(vals) == 0 {
		return fmt.Errorf("usage: englessias config skip-prefix %s <prefix> [prefix...]", sub)
	}
	root, err := config.EnsureDataDir("")
	if err != nil {
		return err
	}
	cfg, err := config.Load(root, true)
	if err != nil {
		return err
	}

	switch sub {
	case "add":
		existing := make(map[string]bool, len(cfg.SkipPrefixes))
		for _, p := range cfg.SkipPrefixes {
			existing[strings.ToLower(strings.TrimSpace(p))] = true
		}
		added := 0
		for _, raw := range vals {
			p := strings.TrimSpace(raw)
			key := strings.ToLower(p)
			if p == "" || existing[key] {
				continue
			}
			existing[key] = true
			cfg.SkipPrefixes = append(cfg.SkipPrefixes, p)
			added++
		}
		if _, err := config.Save(cfg, root); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Added %d skip prefix(es) (total: %d)\n", added, len(cfg.SkipPrefixes))
		return nil

	case "remove", "rm", "delete":
		drop := make(map[string]bool, len(vals))
		for _, raw := range vals {
			if k := strings.ToLower(strings.TrimSpace(raw)); k != "" {
				drop[k] = true
			}
		}
		before := len(cfg.SkipPrefixes)
		kept := make([]string, 0, before)
		for _, p := range cfg.SkipPrefixes {
			if !drop[strings.ToLower(strings.TrimSpace(p))] {
				kept = append(kept, p)
			}
		}
		cfg.SkipPrefixes = kept
		if _, err := config.Save(cfg, root); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Removed %d skip prefix(es) (total: %d)\n", before-len(kept), len(kept))
		return nil

	default:
		return fmt.Errorf("unknown skip-prefix action %q (use list, add, or remove)", sub)
	}
}
