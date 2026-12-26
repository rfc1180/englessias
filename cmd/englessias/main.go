// Command englessias is a zero-dependency multilingual & voice-dictation term layer for AI coding agents.
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/linguistics"
	"github.com/rfc1180/englessias/internal/matcher"
)

var version = "0.8.0"

var errSilentFail = errors.New("silent fail")

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

var commands = map[string]func([]string, io.Writer) error{
	"init": cmdInit, "config": cmdConfig, "resolve": cmdResolve, "remember": cmdRemember, "forget": cmdForget,
	"list": cmdList, "lexicon": cmdList, "status": cmdStatus, "map": cmdMap,
	"study": cmdStudy, "doctor": cmdDoctor, "audit": cmdAudit, "scan": cmdScan, "impact": cmdImpact, "export": cmdExport,
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printMainHelp(stdout)
		return 0
	}
	switch args[0] {
	case "--version", "-v", "version":
		fmt.Fprintf(stdout, "englessias %s\n", version)
		return 0
	case "hook":
		if slices.Contains(args[1:], "-h") || slices.Contains(args[1:], "--help") {
			fmt.Fprintln(stdout, "usage: englessias hook [--format standard|wrapped|antigravity|auto]\n\nRun as a fail-open stdin/stdout pre-prompt JSON hook.")
			return 0
		}
		fmtMode := ""
		for i := 1; i < len(args); i++ {
			cand := ""
			if args[i] == "--format" && i+1 < len(args) {
				cand, i = args[i+1], i+1
			} else if v, ok := strings.CutPrefix(args[i], "--format="); ok {
				cand = v
			}
			if cand = strings.ToLower(strings.TrimSpace(cand)); cand == "standard" || cand == "wrapped" || cand == "antigravity" || cand == "auto" {
				fmtMode = cand
			}
		}
		return hooks.RunHookStdio(fmtMode, stdin, stdout, "")
	}
	var err error
	if args[0] == "import" {
		err = cmdImport(args[1:], stdin, stdout)
	} else if args[0] == "verify" {
		err = cmdVerify(args[1:], stdin, stdout)
	} else if fn := commands[args[0]]; fn != nil {
		err = fn(args[1:], stdout)
	} else {
		fmt.Fprintf(stderr, "error: unknown command %q (run `englessias --help`)\n", args[0])
		return 2
	}
	if errors.Is(err, errSilentFail) {
		return 1
	}
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	return 0
}

// parseFlags creates a FlagSet, reorders flags before positional args, parses, and validates minArgs.
func parseFlags(name string, args []string, stdout io.Writer, minArgs int, usage string, define func(*flag.FlagSet)) (*flag.FlagSet, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stdout)
	if define != nil {
		define(fs)
	}
	valueFlags := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		if bf, ok := f.Value.(interface{ IsBoolFlag() bool }); !ok || !bf.IsBoolFlag() {
			valueFlags["-"+f.Name], valueFlags["--"+f.Name] = true, true
		}
	})
	var fl, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			fl = append(fl, a)
			if !strings.Contains(a, "=") && valueFlags[a] && i+1 < len(args) {
				i++
				fl = append(fl, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	if err := fs.Parse(append(fl, pos...)); err != nil {
		return fs, err
	}
	if minArgs > 0 && fs.NArg() < minArgs {
		return fs, errors.New("usage: " + usage)
	}
	return fs, nil
}

type multiFlag []string

func (m *multiFlag) String() string     { return strings.Join(*m, ",") }
func (m *multiFlag) Set(v string) error { *m = append(*m, v); return nil }

func splitCSV(s string) (out []string) {
	for _, part := range strings.Split(s, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func writeJSON(w io.Writer, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(b))
	return err
}

func condStr(cond bool, t, f string) string {
	if cond {
		return t
	}
	return f
}

func printMainHelp(w io.Writer) {
	fmt.Fprintf(w, `englessias %s — Multilingual & voice-dictation term-understanding layer for AI coding agents.

Usage:
  englessias <command> [flags]

Commands:
  init       Initialize ~/.englessias config, --with-demo lexicon, and --source globs
  config     Inspect or update local settings and skip_prefixes (show, set, skip-prefix)
  resolve    Test how englessias resolves a prompt (--explain, --json, --no-metrics)
  hook       Run as a fail-open stdin/stdout pre-prompt JSON hook (--format standard|wrapped|antigravity|auto)
  remember   Add or update a term in the local lexicon (--kind term|phrase|ref)
  forget     Remove a term or alias from the local lexicon
  lexicon    List all entries in your local lexicon (alias: list)
  export     Export lexicon as json, tsv, vocab-txt, or rules-md (--kind term|phrase|ref|all)
  import     Import terms from JSON, CSV, TSV, Markdown table, or stdin ('-')
  verify     Run offline regression & anti-collision checks from a file or stdin ('-')
  map        Build or verify a portable project-glossary.tsv directly from source code (--dir, --out, --check, --import)
  study      Print the agent guide or export a whole-conversation study kit (--lang en|ru, --out DIR)
  audit      Audit local transcripts (.jsonl/.zst/.json/.md) for term friction & discovery (--full, --html)
  scan       Incrementally scan new transcripts since scan_state.json (--advance to save checkpoint)
  impact     Show observed hook telemetry and before/after per-chat impact (--html, --markdown)
  doctor     Check local config, lexicon, and transcript source health
  status     Show concise config and lexicon summary

Flags:
  --version  Print version
  --help     Show this help
`, version)
}

func cmdInit(args []string, stdout io.Writer) error {
	var withDemo bool
	var sources multiFlag
	if _, err := parseFlags("init", args, stdout, 0, "", func(fs *flag.FlagSet) {
		fs.BoolVar(&withDemo, "with-demo", false, "Load generic starter tech lexicon entries (built-in RU+EN pack).")
		fs.Var(&sources, "source", "Transcript glob pattern to add to history_sources (repeatable).")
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
	seen := make(map[string]bool, len(cfg.HistorySources))
	for _, s := range cfg.HistorySources {
		if pat := s.EffectivePattern(); pat != "" {
			seen[pat] = true
		}
	}
	for _, raw := range sources {
		if pat := strings.TrimSpace(raw); pat != "" && !seen[pat] {
			seen[pat], cfg.HistorySources = true, append(cfg.HistorySources, config.SourceSpec{Glob: pat})
		}
	}
	if _, err := config.Save(cfg, root); err != nil {
		return err
	}
	added := 0
	if withDemo {
		if added, err = lexicon.ImportTSVText(lexicon.DemoTSV(), root, "example"); err != nil {
			return err
		}
	}
	srcMsg := condStr(len(sources) > 0, fmt.Sprintf(", history sources: %d", len(cfg.HistorySources)), "")
	fmt.Fprintf(stdout, "Initialized %s (demo entries imported: %d%s)\n", root, added, srcMsg)
	return nil
}

func cmdResolve(args []string, stdout io.Writer) error {
	var asJSON, noMetrics, explain bool
	fs, err := parseFlags("resolve", args, stdout, 1, "englessias resolve <prompt> [--explain] [--json] [--no-metrics]", func(fs *flag.FlagSet) {
		fs.BoolVar(&asJSON, "json", false, "Output structured JSON.")
		fs.BoolVar(&noMetrics, "no-metrics", false, "Do not append to metrics.jsonl.")
		fs.BoolVar(&explain, "explain", false, "Explain accepted matches and rejected context/correction candidates.")
	})
	if err != nil {
		return err
	}
	res := hooks.ResolvePromptExplain(strings.Join(fs.Args(), " "), "", 0, "", !noMetrics, explain)
	if asJSON {
		return writeJSON(stdout, res)
	}
	fmt.Fprintf(stdout, "[%s] %.1f ms | hints=%d (~%d tok) | types=%v\n",
		res.Stage, res.LatencyMS, res.HintsCount, res.ApproxHintTokens, res.MatchTypes)
	if res.MemoryAction != "" {
		fmt.Fprintf(stdout, "memory: %s\n", res.MemoryAction)
	}
	if res.AdditionalContext != "" {
		fmt.Fprintln(stdout, res.AdditionalContext)
	}
	if explain {
		fmt.Fprintln(stdout, "Trace:")
		if len(res.Trace) == 0 {
			fmt.Fprintln(stdout, "  (no lexicon candidates matched)")
		}
		for _, tr := range res.Trace {
			if tr.Accepted {
				fmt.Fprintf(stdout, "  + %q -> %s (%s, form=%q, conf=%.2f%s)\n",
					tr.Token, tr.Term, tr.MatchType, tr.MatchedForm, tr.Confidence, condStr(tr.Soft, ", soft", ""))
			} else {
				fmt.Fprintf(stdout, "  - %q -> %s (rejected: %s)\n", tr.Token, tr.Term, tr.Reason)
			}
		}
	}
	return nil
}

func cmdRemember(args []string, stdout io.Writer) error {
	var aliases, when, notWhen, ref, kind string
	fs, err := parseFlags("remember", args, stdout, 2, "englessias remember <term> <meaning> [--aliases ...] [--when ...] [--not-when ...] [--ref <path>] [--kind term|phrase|ref]", func(fs *flag.FlagSet) {
		fs.StringVar(&aliases, "aliases", "", "Comma-separated aliases.")
		fs.StringVar(&when, "when", "", "Comma-separated context words required for homonyms.")
		fs.StringVar(&notWhen, "not-when", "", "Comma-separated context words that suppress match.")
		fs.StringVar(&ref, "ref", "", "Optional canonical source-of-truth pointer (local file/dir, Git/GitHub/GitLab URL, or docs/tracker link).")
		fs.StringVar(&kind, "kind", "", "Optional entry kind: term, phrase, or ref.")
	})
	if err != nil {
		return err
	}
	entry, err := lexicon.RememberWithOptions(fs.Arg(0), strings.Join(fs.Args()[1:], " "), lexicon.RememberOptions{
		Aliases: splitCSV(aliases),
		When:    splitCSV(when),
		NotWhen: splitCSV(notWhen),
		Ref:     ref,
		Kind:    kind,
		Source:  "manual",
	}, "")
	if err != nil {
		return err
	}
	kindMsg := condStr(entry.Kind != "" && entry.Kind != "term", " ["+entry.Kind+"]", "")
	refMsg := condStr(entry.Ref != "", " [ref: "+entry.Ref+"]", "")
	fmt.Fprintf(stdout, "Saved: %s (%d aliases)%s — %s%s\n", entry.Term, len(entry.Aliases), kindMsg, entry.Meaning, refMsg)
	return nil
}

func cmdForget(args []string, stdout io.Writer) error {
	fs, err := parseFlags("forget", args, stdout, 1, "englessias forget <term>", nil)
	if err != nil {
		return err
	}
	ok, err := lexicon.Forget(strings.Join(fs.Args(), " "), "")
	if err != nil {
		return err
	}
	fmt.Fprintln(stdout, condStr(ok, "Removed.", "Not found."))
	return nil
}

func cmdImport(args []string, stdin io.Reader, stdout io.Writer) error {
	fs, err := parseFlags("import", args, stdout, 1, "englessias import <file|->", nil)
	if err != nil {
		return err
	}
	var n int
	if fs.Arg(0) == "-" {
		n, err = lexicon.ImportReader(stdin, "", "", "import")
	} else {
		n, err = lexicon.ImportFile(fs.Arg(0), "", "import")
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "Imported %d entries.\n", n)
	return nil
}

func cmdList(args []string, stdout io.Writer) error {
	if _, err := parseFlags("lexicon", args, stdout, 0, "", nil); err != nil {
		return err
	}
	entries, err := lexicon.Load("", true)
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(stdout, "Lexicon is empty. Run `englessias init --with-demo` or `englessias remember ...`.")
		return nil
	}
	for _, e := range entries {
		ctx := condStr(e.Kind != "" && e.Kind != "term", " ["+e.Kind+"]", "") +
			condStr(len(e.When) > 0, " [when: "+strings.Join(e.When, ", ")+"]", "") +
			condStr(len(e.NotWhen) > 0, " [not: "+strings.Join(e.NotWhen, ", ")+"]", "") +
			condStr(e.Ref != "", " [ref: "+e.Ref+"]", "")
		al := condStr(len(e.Aliases) > 0, " ("+strings.Join(e.Aliases, ", ")+")", "")
		fmt.Fprintf(stdout, "- %s%s: %s%s\n", e.Term, al, e.Meaning, ctx)
	}
	return nil
}

func cmdStatus(args []string, stdout io.Writer) error {
	if _, err := parseFlags("status", args, stdout, 0, "", nil); err != nil {
		return err
	}
	root := config.DataDir()
	cfg, err := config.Load(root, true)
	if err != nil {
		return err
	}
	entries, err := lexicon.Load(root, true)
	if err != nil {
		return err
	}
	aliasesN := 0
	for _, e := range entries {
		aliasesN += len(e.Aliases)
	}
	fmt.Fprintf(stdout, "Data dir:        %s\nTerms:           %d (%d aliases)\nLanguages:       %s\nInline memory:   %s\nHistory sources: %d\n",
		root, len(entries), aliasesN, strings.Join(cfg.Languages, ", "),
		condStr(cfg.AllowInlineMemory, "enabled", "disabled (opt-in)"), len(cfg.HistorySources))
	return nil
}

func cmdDoctor(args []string, stdout io.Writer) error {
	var asJSON, checkRefs, checkGuards bool
	var lexiconPath string
	if _, err := parseFlags("doctor", args, stdout, 0, "", func(fs *flag.FlagSet) {
		fs.BoolVar(&checkRefs, "check-refs", false, "Verify local lexicon --ref paths on disk (offline; skips remote URLs).")
		fs.BoolVar(&checkGuards, "check-guards", false, "Lint lexicon when/not_when guards and unguarded short aliases (offline).")
		fs.StringVar(&lexiconPath, "lexicon", "", "Optional lexicon file (.json/.tsv/.csv/.md) for --check-refs/--check-guards (defaults to active lexicon).")
		fs.BoolVar(&asJSON, "json", false, "Output JSON.")
	}); err != nil {
		return err
	}
	if strings.TrimSpace(lexiconPath) != "" {
		if _, err := lexicon.ParseFile(config.ExpandHome(lexiconPath)); err != nil {
			return fmt.Errorf("failed reading lexicon %s: %w", lexiconPath, err)
		}
	}
	info := audit.RunDoctorWithOptions(audit.DoctorOptions{
		CheckRefs:   checkRefs,
		CheckGuards: checkGuards,
		LexiconPath: lexiconPath,
	})
	if asJSON {
		return writeJSON(stdout, info)
	}
	cfgState := condStr(info.ConfigExists, condStr(info.ConfigValid, "yes, valid", "yes, CORRUPT"), "no")
	fmt.Fprintf(stdout, "Runtime:         %s (englessias %s)\nData dir:        %s (config=%s)\nLexicon:         %d terms, %d aliases%s\nHistory sources: %d configured (%d matched files)\nzstd CLI:        %s\nInline memory:   %s\n",
		info.GoVersion, version, info.DataDir, cfgState, info.Lexicon.Terms, info.Lexicon.Aliases,
		condStr(info.Lexicon.Valid, "", " [CORRUPT]"), info.HistorySources.Configured, info.HistorySources.TotalMatchedFiles,
		condStr(info.ZstdAvailable, "available", "not installed (.jsonl.zst skipped)"),
		condStr(info.AllowInlineMemory, "enabled", "disabled (opt-in)"))
	if rc := info.RefCheck; rc != nil {
		switch {
		case rc.BrokenCount > 0:
			fmt.Fprintf(stdout, "Ref check:       %d broken of %d checked (%d local valid, %d remote skipped)\n",
				rc.BrokenCount, rc.Checked, rc.LocalValid, rc.RemoteSkipped)
			fmt.Fprintln(stdout, "\nBroken --ref paths:")
			for _, b := range rc.Broken {
				fmt.Fprintf(stdout, "  - %s: %s [%s]\n", b.Term, b.Ref, b.Reason)
			}
		case rc.LocalValid > 0:
			remoteNote := ""
			if rc.RemoteSkipped > 0 {
				remoteNote = fmt.Sprintf(" (%d remote skipped)", rc.RemoteSkipped)
			}
			fmt.Fprintf(stdout, "Ref check:       All %d local --ref paths valid%s\n", rc.LocalValid, remoteNote)
		case rc.RemoteSkipped > 0:
			fmt.Fprintf(stdout, "Ref check:       0 local --ref paths (%d remote skipped)\n", rc.RemoteSkipped)
		default:
			fmt.Fprintln(stdout, "Ref check:       0 --ref paths found in lexicon")
		}
	}
	if gc := info.GuardCheck; gc != nil {
		if gc.IssuesCount == 0 {
			fmt.Fprintf(stdout, "Guard check:     All %d entries passed guard lint\n", gc.EntriesChecked)
		} else {
			fmt.Fprintf(stdout, "Guard check:     %d issue(s) across %d entries\n", gc.IssuesCount, gc.EntriesChecked)
			kindOrder := []struct {
				kind  string
				label string
			}{
				{"self_word_in_when", "Self-triggering when: guards (self_word_in_when)"},
				{"same_stem_in_not_when", "Self-blocking not_when: guards (same_stem_in_not_when)"},
				{"unguarded_short_alias", "Unguarded short aliases <=3 runes (unguarded_short_alias)"},
			}
			byKind := make(map[string][]audit.GuardIssueRecord, 3)
			for _, iss := range gc.Issues {
				byKind[iss.Kind] = append(byKind[iss.Kind], iss)
			}
			for _, grp := range kindOrder {
				items := byKind[grp.kind]
				if len(items) == 0 {
					continue
				}
				fmt.Fprintf(stdout, "\n%s (%d):\n", grp.label, len(items))
				for _, iss := range items {
					fmt.Fprintf(stdout, "  - %s [%s]: %s\n", iss.Term, iss.Alias, iss.Message)
				}
			}
		}
	}
	if len(info.Warnings) > 0 {
		fmt.Fprintln(stdout, "\nWarnings:")
		for _, w := range info.Warnings {
			fmt.Fprintf(stdout, "  - %s\n", w)
		}
	}
	return nil
}

func cmdExport(args []string, stdout io.Writer) error {
	var format, outPath, kind string
	if _, err := parseFlags("export", args, stdout, 0, "", func(fs *flag.FlagSet) {
		fs.StringVar(&format, "format", "", "Export format: json, tsv, vocab-txt, or rules-md.")
		fs.StringVar(&outPath, "out", "", "Optional output file path (prints to stdout if omitted).")
		fs.StringVar(&kind, "kind", "", "Filter entries by kind: term, phrase, ref, or all (vocab-txt defaults to term+ref).")
	}); err != nil {
		return err
	}
	if strings.TrimSpace(format) == "" {
		return errors.New("usage: englessias export --format json|tsv|vocab-txt|rules-md [--kind term|phrase|ref|all] [--out PATH]")
	}
	txt, err := lexicon.ExportWithOptions(lexicon.ExportOptions{Format: format, OutputPath: outPath, Kind: kind})
	if err != nil {
		return err
	}
	if outPath != "" {
		fmt.Fprintf(stdout, "Exported (%s) to %s\n", format, outPath)
	} else {
		fmt.Fprint(stdout, txt)
	}
	return nil
}

type verifyCaseResult struct {
	Line     int      `json:"line"`
	Mode     string   `json:"mode"`
	Target   string   `json:"target,omitempty"`
	Prompt   string   `json:"prompt"`
	Pass     bool     `json:"pass"`
	GotTerms []string `json:"got_terms"`
	Reason   string   `json:"reason,omitempty"`
}

type verifyReport struct {
	Total   int                `json:"total"`
	Passed  int                `json:"passed"`
	Failed  int                `json:"failed"`
	Pass    bool               `json:"pass"`
	Results []verifyCaseResult `json:"results"`
}

func cmdVerify(args []string, stdin io.Reader, stdout io.Writer) error {
	var asJSON bool
	var lexiconPath string
	fs, err := parseFlags("verify", args, stdout, 1, "englessias verify <path|-> [--json] [--lexicon PATH]", func(fs *flag.FlagSet) {
		fs.BoolVar(&asJSON, "json", false, "Output structured JSON report.")
		fs.StringVar(&lexiconPath, "lexicon", "", "Optional path to a lexicon file (.json/.tsv/.csv/.md) to test against read-only.")
	})
	if err != nil {
		return err
	}
	var src io.Reader
	if fs.Arg(0) == "-" {
		src = stdin
	} else {
		f, err := os.Open(config.ExpandHome(fs.Arg(0)))
		if err != nil {
			return err
		}
		defer f.Close()
		src = f
	}

	cfg, _ := config.Load("", false)
	var entries []lexicon.TermEntry
	if strings.TrimSpace(lexiconPath) != "" {
		entries, err = lexicon.ParseFile(config.ExpandHome(lexiconPath))
		if err != nil {
			return fmt.Errorf("failed reading lexicon %s: %w", lexiconPath, err)
		}
	} else {
		entries, err = lexicon.Load("", true)
		if err != nil {
			return err
		}
	}
	m := matcher.New(entries, cfg.Languages)

	rep := verifyReport{Pass: true, Results: []verifyCaseResult{}}
	sc := bufio.NewScanner(src)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), "\uFEFF"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		left, prompt, ok := strings.Cut(line, "|")
		if !ok {
			return fmt.Errorf("verify line %d: missing '|' separator (expected Term|prompt, -|prompt, or !Term|prompt)", lineNo)
		}
		left, prompt = strings.TrimSpace(left), strings.TrimSpace(prompt)
		if left == "" || prompt == "" {
			return fmt.Errorf("verify line %d: empty expectation or prompt", lineNo)
		}

		res := hooks.ResolvePromptStateless(prompt, m, cfg.MaxHintsPerPrompt, cfg.MaxHintChars)
		got := res.MatchedTerms
		if got == nil {
			got = []string{}
		}
		hasTerm := func(target string) bool {
			nt := linguistics.NormalizeText(target)
			for _, g := range got {
				if linguistics.NormalizeText(g) == nt || strings.EqualFold(g, target) {
					return true
				}
			}
			return false
		}

		cr := verifyCaseResult{Line: lineNo, Prompt: prompt, GotTerms: got}
		switch {
		case left == "-":
			cr.Mode = "negative"
			cr.Pass = len(got) == 0
			if !cr.Pass {
				cr.Reason = fmt.Sprintf("expected no hints (-), got %v", got)
			}
		case strings.HasPrefix(left, "!"):
			target := strings.TrimSpace(strings.TrimPrefix(left, "!"))
			if target == "" {
				return fmt.Errorf("verify line %d: empty forbidden term after '!'", lineNo)
			}
			cr.Mode, cr.Target = "forbid", target
			cr.Pass = !hasTerm(target)
			if !cr.Pass {
				cr.Reason = fmt.Sprintf("forbidden %q matched, got %v", target, got)
			}
		default:
			cr.Mode, cr.Target = "expect", left
			cr.Pass = hasTerm(left)
			if !cr.Pass {
				cr.Reason = fmt.Sprintf("expected %q, got %v", left, got)
			}
		}
		rep.Total++
		if cr.Pass {
			rep.Passed++
		} else {
			rep.Failed++
			rep.Pass = false
		}
		rep.Results = append(rep.Results, cr)
	}
	if err := sc.Err(); err != nil {
		return err
	}

	if asJSON {
		if err := writeJSON(stdout, rep); err != nil {
			return err
		}
	} else {
		if rep.Pass {
			fmt.Fprintf(stdout, "PASS: %d/%d\n", rep.Passed, rep.Total)
		} else {
			fmt.Fprintf(stdout, "FAIL: %d/%d\n", rep.Passed, rep.Total)
			for _, r := range rep.Results {
				if !r.Pass {
					fmt.Fprintf(stdout, "  line %d: %s — prompt: %q\n", r.Line, r.Reason, audit.TruncateRunes(r.Prompt, 80))
				}
			}
		}
	}
	if !rep.Pass {
		return errSilentFail
	}
	return nil
}

func toSourceSpecs(globs []string) []config.SourceSpec {
	if len(globs) == 0 {
		return nil
	}
	out := make([]config.SourceSpec, len(globs))
	for i, g := range globs {
		out[i] = config.SourceSpec{Glob: g}
	}
	return out
}

func normalizeOptionalHTMLFlag(args []string, defaultName string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if (a == "--html" || a == "-html") && (i+1 >= len(args) || strings.HasPrefix(args[i+1], "-")) {
			a = "--html=" + defaultName
		}
		out[i] = a
	}
	return out
}

func registerInventory(fs *flag.FlagSet, path *string) {
	fs.Func("inventory", "Check ranked terms, acronyms, phrases and search targets against an explicit file of names (one per line, JSON output).", func(value string) error {
		if strings.TrimSpace(value) == "" {
			return errors.New("inventory file path cannot be empty")
		}
		*path = value
		return nil
	})
}

func cmdAudit(args []string, stdout io.Writer) error {
	var sources multiFlag
	var limit, days, top, sampleUtterances int
	var htmlPath, lexiconPath, inventoryPath, comparePath string
	var full, allCandidates, sinceCheckpoint, saveCheckpoint, saveBaseline, markdown, redact, allTurns, uncovered, controlCues, verbose, asJSON bool
	fs, err := parseFlags("audit", normalizeOptionalHTMLFlag(args, "englessias-audit.html"), stdout, 0, "", func(fs *flag.FlagSet) {
		fs.Var(&sources, "source", "Transcript glob pattern (.jsonl/.jsonl.gz/.jsonl.zst/.json/.md; repeatable; defaults to config history_sources).")
		fs.IntVar(&limit, "limit", 80, "Max recent transcripts to scan (0 = all discovered live sessions).")
		fs.BoolVar(&full, "full", false, "Scan across sources with higher reading limits. Inspect source_coverage for omissions.")
		fs.IntVar(&days, "days", 0, "Only scan transcripts modified within the last N days.")
		fs.IntVar(&top, "top", 10, "Max top items to display/return (up to 300; 0 = up to 150 in JSON).")
		registerInventory(fs, &inventoryPath)
		fs.Func("compare-lexicon", "Replay prompts with --lexicon and a second complete glossary (read-only JSON).", func(value string) error {
			if strings.TrimSpace(value) == "" {
				return errors.New("comparison file path cannot be empty")
			}
			comparePath = value
			return nil
		})
		fs.BoolVar(&allCandidates, "all-candidates", false, "Return every eligible ranked candidate with source counts in JSON. Does not expand the file window or short sample.")
		fs.IntVar(&sampleUtterances, "sample-utterances", 0, "Include up to N clean normalized short user utterances (1-8 words, freq >= 1; cap 600) for semantic clustering.")
		fs.BoolVar(&controlCues, "control-cues", false, "Extract recurring control-language clauses and single-word behavioral directives from live user turns.")
		fs.BoolVar(&uncovered, "uncovered", false, "Filter out terms, acronyms, phrases, utterances, control cues, and ref-backed targets already covered by the lexicon.")
		fs.StringVar(&lexiconPath, "lexicon", "", "Optional lexicon file (.json/.tsv/.csv/.md) for --uncovered and coverage_stats (defaults to active lexicon).")
		fs.BoolVar(&sinceCheckpoint, "since-checkpoint", false, "Only scan transcripts newer than scan_state.json.")
		fs.BoolVar(&saveCheckpoint, "save-checkpoint", false, "Update scan_state.json checkpoint after scanning.")
		fs.BoolVar(&saveBaseline, "save-baseline", false, "Save result as baseline.json for before/after impact.")
		fs.BoolVar(&markdown, "markdown", false, "Output GitHub-flavored Markdown report.")
		fs.StringVar(&htmlPath, "html", "", "Write standalone offline HTML report to PATH (defaults to englessias-audit.html).")
		fs.BoolVar(&redact, "redact", false, "Hash session IDs and omit prompt previews.")
		fs.BoolVar(&allTurns, "all-turns", false, "Evaluate local searches across all model steps instead of only opening steps (1-3).")
		fs.BoolVar(&verbose, "verbose", false, "Include detailed signal breakdown, discovery layers, and top sessions.")
		fs.BoolVar(&asJSON, "json", false, "Output JSON.")
	})
	if err != nil {
		return err
	}
	if comparePath == "" && strings.TrimSpace(lexiconPath) != "" {
		if _, err := lexicon.ParseFile(config.ExpandHome(lexiconPath)); err != nil {
			return fmt.Errorf("failed reading lexicon %s: %w", lexiconPath, err)
		}
	}
	if (allCandidates || inventoryPath != "") && (!asJSON || markdown || htmlPath != "") {
		return errors.New("--all-candidates and --inventory require --json without --markdown or --html")
	}
	var inventory audit.Inventory
	if inventoryPath != "" {
		inventory, err = audit.ReadInventory(inventoryPath)
		if err != nil {
			return err
		}
	}
	limitSet, topSet := false, false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			limitSet = true
		}
		if f.Name == "top" {
			topSet = true
		}
	})
	if limitSet && limit <= 0 {
		full = true
	}
	topSessions, topTerms, displayTop := top, 0, 25
	if topSet {
		if top <= 0 {
			topSessions, topTerms, displayTop = 150, 150, 150
		} else {
			clamped := min(top, 300)
			topSessions, topTerms, displayTop = clamped, clamped, clamped
		}
	}
	cfg, _ := config.Load("", false)
	var replay *audit.Replay
	if comparePath != "" {
		if strings.TrimSpace(lexiconPath) == "" || !asJSON || markdown || htmlPath != "" || saveCheckpoint || saveBaseline {
			return errors.New("--compare-lexicon requires --lexicon and --json without saving a baseline or checkpoint, Markdown or HTML")
		}
		replay, err = audit.NewReplay(lexiconPath, comparePath, cfg)
		if err != nil {
			return err
		}
	}
	rep := audit.RunAudit(audit.AuditOptions{
		Replay: replay,
		Limit:  limit, Full: full, AllCandidates: allCandidates, Inventory: inventory, ControlCues: controlCues, SaveBaseline: saveBaseline,
		SinceCheckpoint: sinceCheckpoint, SaveCheckpoint: saveCheckpoint,
		Sources: toSourceSpecs(sources), Days: days,
		TopSessions: topSessions, TopTerms: topTerms,
		SampleUtterances: sampleUtterances,
		Redact:           redact, AllTurns: allTurns,
		Uncovered: uncovered, LexiconPath: lexiconPath,
	})
	switch {
	case htmlPath != "":
		outPath := config.ExpandHome(strings.TrimSpace(htmlPath))
		if err := config.AtomicWriteFile(outPath, []byte(audit.FormatAuditHTML(rep, redact)), 0o600); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "HTML report written to %s\n", outPath)
	case asJSON:
		return writeJSON(stdout, rep)
	case markdown:
		fmt.Fprint(stdout, audit.FormatAuditMarkdown(rep, redact))
	default:
		fmt.Fprintln(stdout, formatAuditHuman(rep, redact, verbose, len(sources) > 0 || len(cfg.HistorySources) > 0, displayTop))
	}
	return nil
}

func cmdScan(args []string, stdout io.Writer) error {
	var sources multiFlag
	var limit, days, top, sampleUtterances int
	var htmlPath, lexiconPath, inventoryPath string
	var full, allCandidates, advance, saveCheckpoint, markdown, redact, allTurns, uncovered, controlCues, verbose, asJSON bool
	fs, err := parseFlags("scan", normalizeOptionalHTMLFlag(args, "englessias-scan.html"), stdout, 0, "", func(fs *flag.FlagSet) {
		fs.Var(&sources, "source", "Transcript glob pattern (repeatable; defaults to config history_sources).")
		fs.IntVar(&limit, "limit", 0, "Max recent new transcripts to scan (0 = all new live sessions).")
		fs.BoolVar(&full, "full", false, "Scan across new transcripts with higher reading limits. Inspect source_coverage for omissions.")
		fs.IntVar(&days, "days", 0, "Fallback window in days when no prior scan_state.json exists.")
		fs.IntVar(&top, "top", 25, "Max top items per discovery section (up to 300; 0 = up to 150).")
		registerInventory(fs, &inventoryPath)
		fs.BoolVar(&allCandidates, "all-candidates", false, "Return every eligible ranked candidate with source counts in JSON. Does not expand the file window or short sample.")
		fs.IntVar(&sampleUtterances, "sample-utterances", 0, "Include up to N clean normalized short user utterances (1-8 words, freq >= 1; cap 600) for semantic clustering.")
		fs.BoolVar(&controlCues, "control-cues", false, "Extract recurring control-language clauses and single-word behavioral directives from live user turns.")
		fs.BoolVar(&uncovered, "uncovered", false, "Filter out terms, acronyms, phrases, utterances, control cues, and ref-backed targets already covered by the lexicon.")
		fs.StringVar(&lexiconPath, "lexicon", "", "Optional lexicon file (.json/.tsv/.csv/.md) for --uncovered and coverage_stats (defaults to active lexicon).")
		fs.BoolVar(&advance, "advance", false, "Save updated checkpoint to scan_state.json (read-only by default).")
		fs.BoolVar(&saveCheckpoint, "save-checkpoint", false, "Alias for --advance: save updated checkpoint to scan_state.json.")
		fs.BoolVar(&markdown, "markdown", false, "Output GitHub-flavored Markdown report.")
		fs.StringVar(&htmlPath, "html", "", "Write standalone offline HTML report to PATH.")
		fs.BoolVar(&redact, "redact", false, "Hash session IDs and omit prompt previews/snippets.")
		fs.BoolVar(&allTurns, "all-turns", true, "Evaluate local searches across all model steps.")
		fs.BoolVar(&verbose, "verbose", false, "Include detailed examples and variants.")
		fs.BoolVar(&asJSON, "json", false, "Output JSON.")
	})
	if err != nil {
		return err
	}
	if strings.TrimSpace(lexiconPath) != "" {
		if _, err := lexicon.ParseFile(config.ExpandHome(lexiconPath)); err != nil {
			return fmt.Errorf("failed reading lexicon %s: %w", lexiconPath, err)
		}
	}
	if (allCandidates || inventoryPath != "") && (!asJSON || markdown || htmlPath != "") {
		return errors.New("--all-candidates and --inventory require --json without --markdown or --html")
	}
	var inventory audit.Inventory
	if inventoryPath != "" {
		inventory, err = audit.ReadInventory(inventoryPath)
		if err != nil {
			return err
		}
	}
	limitSet, topSet := false, false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "limit" {
			limitSet = true
		}
		if f.Name == "top" {
			topSet = true
		}
	})
	if !limitSet || limit <= 0 {
		full = true
	}
	topItems, topTerms := 25, 0
	if topSet {
		if top <= 0 {
			topItems, topTerms = 150, 150
		} else {
			clamped := min(top, 300)
			topItems, topTerms = clamped, clamped
		}
	}
	cfg, _ := config.Load("", false)
	rep := audit.RunAudit(audit.AuditOptions{
		Limit: limit, Full: full, AllCandidates: allCandidates, Inventory: inventory, ControlCues: controlCues,
		SinceCheckpoint: true, SaveCheckpoint: advance || saveCheckpoint,
		Sources: toSourceSpecs(sources), Days: days,
		TopSessions: topItems, TopTerms: topTerms,
		SampleUtterances: sampleUtterances,
		Redact:           redact, AllTurns: allTurns,
		Uncovered: uncovered, LexiconPath: lexiconPath,
	})
	switch {
	case htmlPath != "":
		outPath := config.ExpandHome(strings.TrimSpace(htmlPath))
		if err := config.AtomicWriteFile(outPath, []byte(audit.FormatAuditHTML(rep, redact)), 0o600); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "HTML report written to %s\n", outPath)
	case asJSON:
		return writeJSON(stdout, rep)
	case markdown:
		fmt.Fprint(stdout, audit.FormatAuditMarkdown(rep, redact))
	default:
		fmt.Fprintln(stdout, formatScanHuman(rep, redact, verbose, len(sources) > 0 || len(cfg.HistorySources) > 0, topItems))
	}
	return nil
}

func cmdImpact(args []string, stdout io.Writer) error {
	var sources multiFlag
	var days, limit int
	var htmlPath string
	var metricsOnly, markdown, verbose, asJSON bool
	if _, err := parseFlags("impact", normalizeOptionalHTMLFlag(args, "englessias-impact.html"), stdout, 0, "", func(fs *flag.FlagSet) {
		fs.IntVar(&days, "days", 7, "Lookback window in days for observed metrics.")
		fs.IntVar(&limit, "limit", 0, "Max recent post-baseline transcripts to scan (0 = auto).")
		fs.Var(&sources, "source", "Transcript glob pattern (.jsonl/.jsonl.gz/.jsonl.zst/.json/.md; repeatable) for post-baseline comparison.")
		fs.BoolVar(&metricsOnly, "metrics-only", false, "Show observed hook telemetry and hygiene only without scanning transcripts.")
		fs.BoolVar(&markdown, "markdown", false, "Output GitHub-flavored Markdown report.")
		fs.StringVar(&htmlPath, "html", "", "Write standalone offline HTML report to PATH (defaults to englessias-impact.html).")
		fs.BoolVar(&verbose, "verbose", false, "Include match-type breakdown and new candidate words.")
		fs.BoolVar(&asJSON, "json", false, "Output JSON.")
	}); err != nil {
		return err
	}
	rep := audit.ComputeImpact(audit.ImpactOptions{Days: days, Limit: limit, MetricsOnly: metricsOnly, Sources: toSourceSpecs(sources)})
	switch {
	case htmlPath != "":
		outPath := config.ExpandHome(strings.TrimSpace(htmlPath))
		if err := config.AtomicWriteFile(outPath, []byte(audit.FormatImpactHTML(rep)), 0o600); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "HTML report written to %s\n", outPath)
	case asJSON:
		return writeJSON(stdout, rep)
	case markdown:
		fmt.Fprint(stdout, audit.FormatImpactMarkdown(rep))
	default:
		fmt.Fprintln(stdout, formatImpactHuman(rep, verbose))
	}
	return nil
}

func plural(n int, word string) string {
	return fmt.Sprintf("%d %s%s", n, word, condStr(n == 1, "", "s"))
}

func recurringTermTable(items []audit.RecurringTermRecord, limit int, verbose, redact bool) []string {
	slice := items[:min(limit, len(items))]
	showVariants := verbose && slices.ContainsFunc(slice, func(it audit.RecurringTermRecord) bool { return len(it.Variants) > 0 })
	showExamples := verbose && !redact && slices.ContainsFunc(slice, func(it audit.RecurringTermRecord) bool { return len(it.Examples) > 0 })

	headers := []string{"Word", "Chats", "Stumbles", "Extra time"}
	align := []string{"l", "r", "r", "r"}
	minW := []int{18, 6, 8, 10}
	if showVariants {
		headers = append(headers, "Variants")
		align = append(align, "l")
		minW = append(minW, 12)
	}
	if showExamples {
		headers = append(headers, "Example")
		align = append(align, "l")
		minW = append(minW, 16)
	}
	var rows [][]string
	for _, it := range slice {
		row := []string{
			audit.TruncateRunes(it.Term, 24), fmt.Sprintf("%d", it.Sessions),
			fmt.Sprintf("%d", it.PainSessions), condStr(it.FrictionSec > 0, fmt.Sprintf("%.0fs", it.FrictionSec), "—"),
		}
		if showVariants {
			row = append(row, condStr(len(it.Variants) > 0, strings.Join(it.Variants, ", "), "—"))
		}
		if showExamples {
			ex := "—"
			if len(it.Examples) > 0 {
				ex = audit.TruncateRunes(it.Examples[0], 72)
			}
			row = append(row, ex)
		}
		rows = append(rows, row)
	}
	return audit.RenderTable(headers, rows, align, minW, true)
}

func formatReasonLabels(reasons []string) string {
	out := make([]string, len(reasons))
	for i, r := range reasons {
		switch r {
		case "memory_lookup":
			out[i] = "memory"
		case "cross_script_search":
			out[i] = "cross-script"
		case "targeted_search":
			out[i] = "search"
		case "clarification":
			out[i] = "clarify"
		case "agent_confusion":
			out[i] = "confusion"
		default:
			out[i] = r
		}
	}
	return strings.Join(out, ", ")
}

func formatAuditHuman(rep audit.AuditReport, redact, verbose, hasSources bool, top int) string {
	lines := []string{"englessias audit"}
	rows := [][]string{
		{"Chats checked", fmt.Sprintf("%d", rep.SessionsScanned)},
		{"Chats with word stumbles", fmt.Sprintf("%d / %d (%.0f%%)", rep.ChatsWithTermFriction, rep.SessionsScanned, rep.ChatsWithTermFrictionPct)},
		{"Extra time spent", condStr(rep.FrictionWallTimeSec >= 60.0, fmt.Sprintf("%.1f min", rep.FrictionWallTimeMin), fmt.Sprintf("%.0fs", rep.FrictionWallTimeSec))},
		{"Extra tokens spent", audit.FormatIntCommas(rep.FrictionTokens)},
	}
	if len(rep.Sources) > 1 || (verbose && len(rep.Sources) > 0) {
		rows = append(rows, []string{"Sources", audit.FormatAgentCounts(rep.Sources)})
	}
	if verbose {
		if rep.SkippedAutomatedSessions > 0 {
			rows = append(rows, []string{"  Skipped automated", plural(rep.SkippedAutomatedSessions, "chat")})
		}
		rows = append(rows,
			[]string{"  Memory lookups", plural(rep.MemoryLookupSessions, "chat")},
			[]string{"  Cross-script search", plural(rep.CrossScriptSearchSessions, "chat")},
			[]string{"  Targeted searches", fmt.Sprintf("%s (%d/%d calls)", plural(rep.TargetedSearchSessions, "chat"), rep.TargetedSearchCalls, rep.TotalSearchToolCalls)},
			[]string{"  User clarifications", plural(rep.ClarificationSessions, "chat")},
			[]string{"  Agent confusion", plural(rep.AgentConfusionSessions, "chat")},
		)
		if rep.HookAssistedSessions > 0 {
			rows = append(rows, []string{"  Hook-assisted", plural(rep.HookAssistedSessions, "chat")})
		}
	}
	if rep.CoverageStats != nil {
		cs := rep.CoverageStats
		rows = append(rows, []string{"Lexicon coverage", fmt.Sprintf("%d/%d terms (%d entries)", cs.TermsCovered, cs.TermsCovered+cs.TermsUncovered, cs.LexiconEntries)})
	}
	lines = append(lines, audit.RenderTable([]string{"Metric", "Value"}, rows, []string{"l", "r"}, []int{24, 16}, true)...)
	lines = append(lines, rep.CoverageNotes()...)
	if len(rep.TopRecurringTerms) > 0 {
		termLimit := 8
		if verbose {
			termLimit = 12
		}
		if top > termLimit {
			termLimit = top
		}
		lines = append(lines, "", "Top words")
		lines = append(lines, recurringTermTable(rep.TopRecurringTerms, termLimit, verbose, redact)...)
	}
	if verbose && len(rep.TopRecurringAcronyms) > 0 {
		lines = append(lines, "", "Top recurring acronyms")
		lines = append(lines, recurringTermTable(rep.TopRecurringAcronyms, min(top, 12), verbose, redact)...)
	}
	if verbose && len(rep.TopRecurringPhrases) > 0 {
		lines = append(lines, "", "Top recurring phrases")
		lines = append(lines, recurringPhraseTable(rep.TopRecurringPhrases, min(top, 12), verbose, redact)...)
	}
	if verbose && len(rep.TopShortUtterances) > 0 {
		lines = append(lines, "", "Top short utterances")
		lines = append(lines, recurringPhraseTable(rep.TopShortUtterances, min(top, 12), verbose, redact)...)
	}
	if !redact && len(rep.ShortUtteranceSample) > 0 {
		lines = append(lines, "", fmt.Sprintf("Short utterance sample (%d)", len(rep.ShortUtteranceSample)))
		lines = append(lines, recurringPhraseTable(rep.ShortUtteranceSample, min(len(rep.ShortUtteranceSample), 20), false, redact)...)
	}
	if !redact && len(rep.ControlLanguageCues) > 0 {
		lines = append(lines, "", fmt.Sprintf("Control language cues (%d)", len(rep.ControlLanguageCues)))
		lines = append(lines, recurringPhraseTable(rep.ControlLanguageCues, min(len(rep.ControlLanguageCues), 25), verbose, redact)...)
	}
	if verbose && len(rep.DetectedCorrections) > 0 {
		lines = append(lines, "", "Detected user corrections")
		lines = append(lines, correctionTable(rep.DetectedCorrections, 10, redact)...)
	}
	if verbose && len(rep.RecurringSearchTargets) > 0 {
		lines = append(lines, "", "Recurring search targets")
		lines = append(lines, searchTargetTable(rep.RecurringSearchTargets, min(top, 12))...)
	}
	if verbose && len(rep.TopFrictionSessions) > 0 {
		var sessRows [][]string
		for _, s := range rep.TopFrictionSessions {
			sid := audit.FormatSessionDisplayID(s.SessionID, redact)
			sig := formatReasonLabels(s.Reasons) + condStr(len(s.HuntedTerms) > 0, " ["+strings.Join(s.HuntedTerms, ", ")+"]", "")
			sessRows = append(sessRows, []string{s.Date, s.Source, sid, fmt.Sprintf("%.0fs", s.FrictionSec), audit.FormatIntCommas(s.FrictionTokens), sig})
		}
		lines = append(lines, "", "Top sessions")
		lines = append(lines, audit.RenderTable([]string{"Date", "Source", "Session", "Time", "Tokens", "Reason"}, sessRows, []string{"l", "l", "l", "r", "r", "l"}, nil, true)...)
	}
	if rep.SessionsScanned == 0 {
		hint := "Hint: 0 transcripts matched. Check source_coverage in --json or run englessias doctor."
		for _, source := range rep.SourceCoverage {
			if source.Matched > 0 {
				hint = "No eligible sessions. Check source_coverage in --json or run englessias doctor."
				break
			}
		}
		if !hasSources {
			hint = `Hint: no history_sources configured. Pass --source "<glob>" or run: englessias init --source "<glob>"`
		}
		lines = append(lines, "", hint)
	}
	if rep.BaselineSavedTo != "" {
		lines = append(lines, "", "Baseline saved: "+rep.BaselineSavedTo)
	} else if rep.BaselineWarning != "" {
		lines = append(lines, "", "Warning: "+rep.BaselineWarning)
	}
	if rep.CheckpointSavedTo != "" {
		lines = append(lines, "", "Checkpoint saved: "+rep.CheckpointSavedTo)
	}
	return strings.Join(lines, "\n")
}

func recurringPhraseTable(items []audit.RecurringPhraseRecord, limit int, verbose, redact bool) []string {
	slice := items[:min(limit, len(items))]
	showExamples := verbose && !redact && slices.ContainsFunc(slice, func(it audit.RecurringPhraseRecord) bool { return len(it.Examples) > 0 })
	headers, align, minW := []string{"Phrase", "Chats"}, []string{"l", "r"}, []int{22, 6}
	if showExamples {
		headers, align, minW = append(headers, "Example"), append(align, "l"), append(minW, 16)
	}
	var rows [][]string
	for _, it := range slice {
		row := []string{audit.TruncateRunes(it.Phrase, 36), fmt.Sprintf("%d", it.Sessions)}
		if showExamples {
			ex := "—"
			if len(it.Examples) > 0 {
				ex = audit.TruncateRunes(it.Examples[0], 70)
			}
			row = append(row, ex)
		}
		rows = append(rows, row)
	}
	return audit.RenderTable(headers, rows, align, minW, true)
}

func correctionTable(items []audit.CorrectionRecord, limit int, redact bool) []string {
	slice := items[:min(limit, len(items))]
	headers, align := []string{"Date", "Source", "Pattern"}, []string{"l", "l", "l"}
	if !redact {
		headers, align = append(headers, "Snippet"), append(align, "l")
	}
	var rows [][]string
	for _, it := range slice {
		row := []string{it.Date, it.Source, it.Pattern}
		if !redact {
			row = append(row, audit.TruncateRunes(it.Snippet, 72))
		}
		rows = append(rows, row)
	}
	return audit.RenderTable(headers, rows, align, nil, true)
}

func searchTargetTable(items []audit.SearchTargetRecord, limit int) []string {
	slice := items[:min(limit, len(items))]
	var rows [][]string
	for _, it := range slice {
		tgt := audit.TruncateRunes(it.Target, 32)
		if it.NeedsRef {
			tgt += " [needs --ref]"
		}
		rows = append(rows, []string{
			tgt,
			fmt.Sprintf("%d", it.Sessions),
			fmt.Sprintf("%d", it.SearchCalls),
			it.ToolKind,
		})
	}
	return audit.RenderTable([]string{"Target", "Chats", "Calls", "Tool"}, rows, []string{"l", "r", "r", "l"}, []int{20, 6, 6, 12}, true)
}

func formatScanHuman(rep audit.AuditReport, redact, verbose, hasSources bool, top int) string {
	windowDesc := "initial scan (no prior checkpoint)"
	if rep.CheckpointSinceTS > 0 {
		windowDesc = "since " + time.Unix(int64(rep.CheckpointSinceTS), 0).UTC().Format("2006-01-02 15:04 UTC")
	}
	lines := []string{fmt.Sprintf("englessias scan (%s)", windowDesc)}
	rows := [][]string{
		{"New chats scanned", fmt.Sprintf("%d", rep.SessionsScanned)},
		{"Recurring terms", fmt.Sprintf("%d", len(rep.TopRecurringTerms))},
		{"Recurring acronyms", fmt.Sprintf("%d", len(rep.TopRecurringAcronyms))},
		{"Recurring phrases", fmt.Sprintf("%d", len(rep.TopRecurringPhrases))},
		{"Short utterances", fmt.Sprintf("%d", len(rep.TopShortUtterances))},
		{"Detected corrections", fmt.Sprintf("%d", len(rep.DetectedCorrections))},
		{"Recurring search targets", fmt.Sprintf("%d", len(rep.RecurringSearchTargets))},
	}
	if len(rep.ControlLanguageCues) > 0 {
		rows = append(rows, []string{"Control language cues", fmt.Sprintf("%d", len(rep.ControlLanguageCues))})
	}
	if rep.CoverageStats != nil {
		cs := rep.CoverageStats
		rows = append(rows, []string{"Lexicon coverage", fmt.Sprintf("%d/%d terms (%d entries)", cs.TermsCovered, cs.TermsCovered+cs.TermsUncovered, cs.LexiconEntries)})
	}
	if len(rep.Sources) > 0 {
		rows = append(rows, []string{"Sources", audit.FormatAgentCounts(rep.Sources)})
	}
	lines = append(lines, audit.RenderTable([]string{"Metric", "Value"}, rows, []string{"l", "r"}, []int{24, 16}, true)...)
	lines = append(lines, rep.CoverageNotes()...)

	if len(rep.TopRecurringTerms) > 0 {
		lines = append(lines, "", "New recurring terms")
		lines = append(lines, recurringTermTable(rep.TopRecurringTerms, min(top, 12), verbose, redact)...)
	}
	if len(rep.TopRecurringAcronyms) > 0 {
		lines = append(lines, "", "New recurring acronyms")
		lines = append(lines, recurringTermTable(rep.TopRecurringAcronyms, min(top, 12), verbose, redact)...)
	}
	if len(rep.TopRecurringPhrases) > 0 {
		lines = append(lines, "", "New recurring phrases")
		lines = append(lines, recurringPhraseTable(rep.TopRecurringPhrases, min(top, 12), verbose, redact)...)
	}
	if len(rep.TopShortUtterances) > 0 {
		lines = append(lines, "", "New short utterances")
		lines = append(lines, recurringPhraseTable(rep.TopShortUtterances, min(top, 12), verbose, redact)...)
	}
	if !redact && len(rep.ShortUtteranceSample) > 0 {
		lines = append(lines, "", fmt.Sprintf("Short utterance sample (%d)", len(rep.ShortUtteranceSample)))
		lines = append(lines, recurringPhraseTable(rep.ShortUtteranceSample, min(len(rep.ShortUtteranceSample), 20), false, redact)...)
	}
	if !redact && len(rep.ControlLanguageCues) > 0 {
		lines = append(lines, "", fmt.Sprintf("Control language cues (%d)", len(rep.ControlLanguageCues)))
		lines = append(lines, recurringPhraseTable(rep.ControlLanguageCues, min(len(rep.ControlLanguageCues), 25), verbose, redact)...)
	}
	if len(rep.DetectedCorrections) > 0 {
		lines = append(lines, "", "Detected user corrections")
		lines = append(lines, correctionTable(rep.DetectedCorrections, 10, redact)...)
	}
	if len(rep.RecurringSearchTargets) > 0 {
		lines = append(lines, "", "Recurring search targets")
		lines = append(lines, searchTargetTable(rep.RecurringSearchTargets, min(top, 12))...)
	}
	if rep.SessionsScanned == 0 {
		lines = append(lines, "", condStr(!hasSources,
			`Hint: no history_sources configured. Pass --source "<glob>" or run: englessias init --source "<glob>"`,
			"No eligible sessions in this scan. Check the time window and source_coverage in --json."))
	}
	if rep.CheckpointSavedTo != "" {
		lines = append(lines, "", "Checkpoint saved: "+rep.CheckpointSavedTo)
	} else if rep.CheckpointWarning == "" {
		lines = append(lines, "", "Read-only scan (pass --advance or --save-checkpoint to update scan_state.json).")
	}
	return strings.Join(lines, "\n")
}

func formatImpactHuman(rep audit.ImpactReport, verbose bool) string {
	obs, ba := rep.Observed, rep.BeforeAfter
	lines := []string{fmt.Sprintf("englessias impact (last %d days)", obs.WindowDays)}
	obsRows := [][]string{
		{"Prompt checks", audit.FormatIntCommas(obs.UserPromptChecks)},
		{"Hints fired", fmt.Sprintf("%s (%.0f%%)", audit.FormatIntCommas(obs.HintsFired), obs.FireRatePct)},
		{"Median latency", fmt.Sprintf("%.1f ms", obs.LatencyMS.P50All)},
		{"Avg hint size", fmt.Sprintf("~%.0f tok", obs.AvgTokensPerHint)},
	}
	if len(obs.Agents) > 0 {
		obsRows = append(obsRows, []string{"Agents", audit.FormatAgentCounts(obs.Agents)})
	}
	if verbose {
		obsRows = append(obsRows, []string{"Hook token tax", audit.FormatIntCommas(obs.HookTaxTokens) + " tok"})
		if len(obs.MatchTypes) > 0 {
			type kv struct {
				k string
				v int
			}
			var kvs []kv
			for k, v := range obs.MatchTypes {
				kvs = append(kvs, kv{k, v})
			}
			slices.SortFunc(kvs, func(a, b kv) int { return cmp.Or(cmp.Compare(b.v, a.v), cmp.Compare(a.k, b.k)) })
			parts := make([]string, len(kvs))
			for i, p := range kvs {
				parts[i] = fmt.Sprintf("%s=%d", p.k, p.v)
			}
			obsRows = append(obsRows, []string{"Match types", strings.Join(parts, ", ")})
		}
		if obs.Stages["dedup_skip"] > 0 {
			obsRows = append(obsRows, []string{"Stage notices", fmt.Sprintf("dedup_skip=%d", obs.Stages["dedup_skip"])})
		}
	}
	lines = append(lines, audit.RenderTable([]string{"Metric", "Value"}, obsRows, []string{"l", "r"}, []int{20, 16}, true)...)
	if ba.Status == "ready" {
		lines = append(lines, "", fmt.Sprintf("Before / After (before: %s chats · after: %s chats)", audit.FormatIntCommas(ba.BaselineSessions), audit.FormatIntCommas(ba.PostSessions)))
		baRows := [][]string{
			{"Chats with word stumbles", fmt.Sprintf("%.0f%%", ba.BaselineFrictionPct), fmt.Sprintf("%.0f%%", ba.PostFrictionPct), fmt.Sprintf("%+.0f pp", ba.DeltaFrictionPct)},
			{"Targeted searches", fmt.Sprintf("%.0f%%", ba.BaselineTargetedPct), fmt.Sprintf("%.0f%%", ba.PostTargetedPct), fmt.Sprintf("%+.0f pp", ba.DeltaTargetedPct)},
			{"Median wait / chat", fmt.Sprintf("%.1fs", ba.BaselineFrictionSecMedian), fmt.Sprintf("%.1fs", ba.PostFrictionSecMedian), fmt.Sprintf("%+.1fs", ba.DeltaFrictionSecMedian)},
			{"Avg wait / chat", fmt.Sprintf("%.1fs", ba.BaselineFrictionSecPerChat), fmt.Sprintf("%.1fs", ba.PostFrictionSecPerChat), fmt.Sprintf("%+.1fs", ba.DeltaFrictionSecPerChat)},
		}
		if ba.BaselineTokensPerChat > 0 || ba.PostTokensPerChat > 0 {
			baRows = append(baRows, []string{
				"Friction tokens / chat",
				audit.FormatIntCommas(ba.BaselineTokensPerChat),
				audit.FormatIntCommas(ba.PostTokensPerChat),
				audit.FormatSignedIntCommas(ba.DeltaTokensPerChat),
			})
		}
		lines = append(lines, audit.RenderTable([]string{"Metric", "Before", "After", "Change"}, baRows, []string{"l", "r", "r", "r"}, []int{24, 9, 9, 9}, true)...)
		if len(ba.BaselineSources) > 0 || len(ba.PostSources) > 0 {
			lines = append(lines, fmt.Sprintf("Sources: before=[%s] · after=[%s]", audit.FormatAgentCounts(ba.BaselineSources), audit.FormatAgentCounts(ba.PostSources)))
		}
		if ba.ComparabilityWarning != "" {
			lines = append(lines, "Warning: "+ba.ComparabilityWarning)
		}
	} else {
		lines = append(lines, "", "Before / After", "Status: "+cmp.Or(ba.Message, ba.Status))
	}
	if ba.SourcesHint != "" {
		lines = append(lines, "Hint: "+ba.SourcesHint)
	}
	if len(obs.TopHelpedTerms) > 0 {
		slice := obs.TopHelpedTerms[:min(map[bool]int{false: 6, true: 10}[verbose], len(obs.TopHelpedTerms))]
		hasTriggers := slices.ContainsFunc(slice, func(it audit.TermHitCount) bool { return len(it.Triggers) > 0 })
		var hRows [][]string
		for _, it := range slice {
			row := []string{audit.TruncateRunes(it.Term, 24), fmt.Sprintf("%d", it.Count)}
			if hasTriggers {
				row = append(row, condStr(len(it.Triggers) > 0, audit.FormatTermTriggers(it.Triggers, 3), "—"))
			}
			hRows = append(hRows, row)
		}
		lines = append(lines, "", "Top helped words")
		if hasTriggers {
			lines = append(lines, audit.RenderTable([]string{"Word", "Hits", "Triggers"}, hRows, []string{"l", "r", "l"}, []int{18, 6, 18}, true)...)
		} else {
			lines = append(lines, audit.RenderTable([]string{"Word", "Hits"}, hRows, []string{"l", "r"}, []int{18, 6}, true)...)
		}
	}
	if len(rep.NoisyTerms) > 0 || rep.StaleTermsCount > 0 {
		lines = append(lines, "", "Lexicon hygiene")
		if len(rep.NoisyTerms) > 0 {
			var nRows [][]string
			for _, nt := range rep.NoisyTerms[:min(8, len(rep.NoisyTerms))] {
				nRows = append(nRows, []string{
					audit.TruncateRunes(nt.Term, 24),
					fmt.Sprintf("%d", nt.Hits),
					fmt.Sprintf("%.1f%%", nt.SharePct),
					condStr(nt.Guarded, "yes", "no"),
					nt.Reason,
				})
			}
			lines = append(lines, audit.RenderTable([]string{"Noisy word", "Hits", "Share", "Guarded", "Reason"}, nRows, []string{"l", "r", "r", "l", "l"}, []int{16, 5, 6, 7, 18}, true)...)
		}
		if rep.StaleTermsCount > 0 {
			staleLine := fmt.Sprintf("Stale terms (0 hits in last %d days): %d", obs.WindowDays, rep.StaleTermsCount)
			if len(rep.StaleTermsSample) > 0 {
				shown := rep.StaleTermsSample[:min(8, len(rep.StaleTermsSample))]
				staleLine += " [" + strings.Join(shown, ", ") + condStr(rep.StaleTermsCount > len(shown), ", ...", "") + "]"
			}
			lines = append(lines, staleLine)
		}
	}
	if verbose && len(ba.NewCandidateTerms) > 0 {
		lines = append(lines, "", "New candidate words (not in lexicon)")
		lines = append(lines, recurringTermTable(ba.NewCandidateTerms, 8, false, false)...)
	}
	return strings.Join(lines, "\n")
}
