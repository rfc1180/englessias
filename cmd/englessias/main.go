// Command englessias is a zero-dependency multilingual & voice-dictation term layer for AI coding agents.
package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/rfc1180/englessias/internal/audit"
	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
)

var version = "0.4.1"

func main() { os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }

var commands = map[string]func([]string, io.Writer) error{
	"init": cmdInit, "resolve": cmdResolve, "remember": cmdRemember, "forget": cmdForget,
	"list": cmdList, "lexicon": cmdList, "status": cmdStatus,
	"doctor": cmdDoctor, "audit": cmdAudit, "impact": cmdImpact, "export": cmdExport,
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
	} else if fn := commands[args[0]]; fn != nil {
		err = fn(args[1:], stdout)
	} else {
		fmt.Fprintf(stderr, "error: unknown command %q (run `englessias --help`)\n", args[0])
		return 2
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
  resolve    Test how englessias resolves a prompt (--explain, --json, --no-metrics)
  hook       Run as a fail-open stdin/stdout pre-prompt JSON hook (--format standard|wrapped|antigravity|auto)
  remember   Add or update a term in the local lexicon
  forget     Remove a term or alias from the local lexicon
  lexicon    List all entries in your local lexicon (alias: list)
  export     Export lexicon as json, tsv, vocab-txt, or rules-md
  import     Import terms from JSON, CSV, TSV, Markdown table, or stdin ('-')
  audit      Audit local transcripts (.jsonl/.zst/.json/.md) for term-lookup friction (--html)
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
	var aliases, when, notWhen, ref string
	fs, err := parseFlags("remember", args, stdout, 2, "englessias remember <term> <meaning> [--aliases ...] [--when ...] [--not-when ...] [--ref <path>]", func(fs *flag.FlagSet) {
		fs.StringVar(&aliases, "aliases", "", "Comma-separated aliases.")
		fs.StringVar(&when, "when", "", "Comma-separated context words required for homonyms.")
		fs.StringVar(&notWhen, "not-when", "", "Comma-separated context words that suppress match.")
		fs.StringVar(&ref, "ref", "", "Optional canonical source-of-truth pointer (local file/dir, Git/GitHub/GitLab URL, or docs/tracker link).")
	})
	if err != nil {
		return err
	}
	entry, err := lexicon.RememberWithOptions(fs.Arg(0), strings.Join(fs.Args()[1:], " "), lexicon.RememberOptions{
		Aliases: splitCSV(aliases),
		When:    splitCSV(when),
		NotWhen: splitCSV(notWhen),
		Ref:     ref,
		Source:  "manual",
	}, "")
	if err != nil {
		return err
	}
	refMsg := condStr(entry.Ref != "", " [ref: "+entry.Ref+"]", "")
	fmt.Fprintf(stdout, "Saved: %s (%d aliases) — %s%s\n", entry.Term, len(entry.Aliases), entry.Meaning, refMsg)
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
		ctx := condStr(len(e.When) > 0, " [when: "+strings.Join(e.When, ", ")+"]", "") +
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
	var asJSON bool
	if _, err := parseFlags("doctor", args, stdout, 0, "", func(fs *flag.FlagSet) { fs.BoolVar(&asJSON, "json", false, "Output JSON.") }); err != nil {
		return err
	}
	info := audit.RunDoctor("")
	if asJSON {
		return writeJSON(stdout, info)
	}
	cfgState := condStr(info.ConfigExists, condStr(info.ConfigValid, "yes, valid", "yes, CORRUPT"), "no")
	fmt.Fprintf(stdout, "Runtime:         %s (englessias %s)\nData dir:        %s (config=%s)\nLexicon:         %d terms, %d aliases%s\nHistory sources: %d configured (%d matched files)\nzstd CLI:        %s\nInline memory:   %s\n",
		info.GoVersion, version, info.DataDir, cfgState, info.Lexicon.Terms, info.Lexicon.Aliases,
		condStr(info.Lexicon.Valid, "", " [CORRUPT]"), info.HistorySources.Configured, info.HistorySources.TotalMatchedFiles,
		condStr(info.ZstdAvailable, "available", "not installed (.jsonl.zst skipped)"),
		condStr(info.AllowInlineMemory, "enabled", "disabled (opt-in)"))
	if len(info.Warnings) > 0 {
		fmt.Fprintln(stdout, "\nWarnings:")
		for _, w := range info.Warnings {
			fmt.Fprintf(stdout, "  - %s\n", w)
		}
	}
	return nil
}

func cmdExport(args []string, stdout io.Writer) error {
	var format, outPath string
	if _, err := parseFlags("export", args, stdout, 0, "", func(fs *flag.FlagSet) {
		fs.StringVar(&format, "format", "", "Export format: json, tsv, vocab-txt, or rules-md.")
		fs.StringVar(&outPath, "out", "", "Optional output file path (prints to stdout if omitted).")
	}); err != nil {
		return err
	}
	if strings.TrimSpace(format) == "" {
		return errors.New("usage: englessias export --format json|tsv|vocab-txt|rules-md [--out PATH]")
	}
	txt, err := lexicon.Export(format, outPath, "")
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

func cmdAudit(args []string, stdout io.Writer) error {
	var sources multiFlag
	var limit, days, top int
	var htmlPath string
	var saveBaseline, markdown, redact, allTurns, verbose, asJSON bool
	if _, err := parseFlags("audit", normalizeOptionalHTMLFlag(args, "englessias-audit.html"), stdout, 0, "", func(fs *flag.FlagSet) {
		fs.Var(&sources, "source", "Transcript glob pattern (.jsonl/.jsonl.gz/.jsonl.zst/.json/.md; repeatable; defaults to config history_sources).")
		fs.IntVar(&limit, "limit", 80, "Max recent transcripts to scan.")
		fs.IntVar(&days, "days", 0, "Only scan transcripts modified within the last N days.")
		fs.IntVar(&top, "top", 10, "Max top friction sessions to display.")
		fs.BoolVar(&saveBaseline, "save-baseline", false, "Save result as baseline.json for before/after impact.")
		fs.BoolVar(&markdown, "markdown", false, "Output GitHub-flavored Markdown report.")
		fs.StringVar(&htmlPath, "html", "", "Write standalone offline HTML report to PATH (defaults to englessias-audit.html).")
		fs.BoolVar(&redact, "redact", false, "Hash session IDs and omit prompt previews.")
		fs.BoolVar(&allTurns, "all-turns", false, "Evaluate local searches across all model steps instead of only opening steps (1-3).")
		fs.BoolVar(&verbose, "verbose", false, "Include detailed signal breakdown and top sessions.")
		fs.BoolVar(&asJSON, "json", false, "Output JSON.")
	}); err != nil {
		return err
	}
	cfg, _ := config.Load("", false)
	rep := audit.RunAudit(audit.AuditOptions{
		Limit: limit, SaveBaseline: saveBaseline, Sources: toSourceSpecs(sources),
		Days: days, TopSessions: top, Redact: redact, AllTurns: allTurns,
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
		fmt.Fprintln(stdout, formatAuditHuman(rep, redact, verbose, len(sources) > 0 || len(cfg.HistorySources) > 0))
	}
	return nil
}

func cmdImpact(args []string, stdout io.Writer) error {
	var sources multiFlag
	var days, limit int
	var htmlPath string
	var markdown, verbose, asJSON bool
	if _, err := parseFlags("impact", normalizeOptionalHTMLFlag(args, "englessias-impact.html"), stdout, 0, "", func(fs *flag.FlagSet) {
		fs.IntVar(&days, "days", 7, "Lookback window in days for observed metrics.")
		fs.IntVar(&limit, "limit", 0, "Max recent post-baseline transcripts to scan (0 = auto).")
		fs.Var(&sources, "source", "Transcript glob pattern (.jsonl/.jsonl.gz/.jsonl.zst/.json/.md; repeatable) for post-baseline comparison.")
		fs.BoolVar(&markdown, "markdown", false, "Output GitHub-flavored Markdown report.")
		fs.StringVar(&htmlPath, "html", "", "Write standalone offline HTML report to PATH (defaults to englessias-impact.html).")
		fs.BoolVar(&verbose, "verbose", false, "Include match-type breakdown and new candidate words.")
		fs.BoolVar(&asJSON, "json", false, "Output JSON.")
	}); err != nil {
		return err
	}
	rep := audit.ComputeImpact(audit.ImpactOptions{Days: days, Limit: limit, Sources: toSourceSpecs(sources)})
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

func recurringTermTable(items []audit.RecurringTermRecord, limit int) []string {
	var rows [][]string
	for _, it := range items[:min(limit, len(items))] {
		rows = append(rows, []string{
			audit.TruncateRunes(it.Term, 24), fmt.Sprintf("%d", it.Sessions),
			fmt.Sprintf("%d", it.PainSessions), condStr(it.FrictionSec > 0, fmt.Sprintf("%.0fs", it.FrictionSec), "—"),
		})
	}
	return audit.RenderTable([]string{"Word", "Chats", "Stumbles", "Extra time"}, rows, []string{"l", "r", "r", "r"}, []int{18, 6, 8, 10}, true)
}

func formatAuditHuman(rep audit.AuditReport, redact, verbose, hasSources bool) string {
	lines := []string{"englessias audit"}
	rows := [][]string{
		{"Chats checked", fmt.Sprintf("%d", rep.SessionsScanned)},
		{"Chats with word stumbles", fmt.Sprintf("%d / %d (%.0f%%)", rep.ChatsWithTermFriction, rep.SessionsScanned, rep.ChatsWithTermFrictionPct)},
		{"Extra time spent", condStr(rep.FrictionWallTimeSec >= 60.0, fmt.Sprintf("%.1f min", rep.FrictionWallTimeMin), fmt.Sprintf("%.0fs", rep.FrictionWallTimeSec))},
		{"Extra tokens spent", audit.FormatIntCommas(rep.FrictionTokens)},
	}
	if verbose {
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
	lines = append(lines, audit.RenderTable([]string{"Metric", "Value"}, rows, []string{"l", "r"}, []int{24, 16}, true)...)
	if len(rep.TopRecurringTerms) > 0 {
		lines = append(lines, "", "Top words")
		lines = append(lines, recurringTermTable(rep.TopRecurringTerms, map[bool]int{false: 8, true: 12}[verbose])...)
	}
	if verbose && len(rep.TopFrictionSessions) > 0 {
		var sessRows [][]string
		for _, s := range rep.TopFrictionSessions {
			sid := s.SessionID
			if len(sid) > 14 && !redact {
				sid = sid[:12]
			}
			sig := strings.Join(s.Reasons, ", ") + condStr(len(s.HuntedTerms) > 0, " ["+strings.Join(s.HuntedTerms, ", ")+"]", "")
			sessRows = append(sessRows, []string{s.Date, audit.TruncateRunes(sid, 14), fmt.Sprintf("%.0fs", s.FrictionSec), audit.FormatIntCommas(s.FrictionTokens), audit.TruncateRunes(sig, 36)})
		}
		lines = append(lines, "", "Top sessions")
		lines = append(lines, audit.RenderTable([]string{"Date", "Session", "Time", "Tokens", "Reason"}, sessRows, []string{"l", "l", "r", "r", "l"}, nil, true)...)
	}
	if rep.SessionsScanned == 0 {
		lines = append(lines, "", condStr(!hasSources,
			`Hint: no history_sources configured. Pass --source "<glob>" or run: englessias init --source "<glob>"`,
			"Hint: 0 transcripts matched the configured source globs (check paths, --days window, or run `englessias doctor`)."))
	}
	if rep.BaselineSavedTo != "" {
		lines = append(lines, "", "Baseline saved: "+rep.BaselineSavedTo)
	} else if rep.BaselineWarning != "" {
		lines = append(lines, "", "Warning: "+rep.BaselineWarning)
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
	} else {
		lines = append(lines, "", "Before / After", "Status: "+cmp.Or(ba.Message, ba.Status))
	}
	if ba.SourcesHint != "" {
		lines = append(lines, "Hint: "+ba.SourcesHint)
	}
	if len(obs.TopHelpedTerms) > 0 {
		var hRows [][]string
		for _, it := range obs.TopHelpedTerms[:min(map[bool]int{false: 6, true: 10}[verbose], len(obs.TopHelpedTerms))] {
			hRows = append(hRows, []string{audit.TruncateRunes(it.Term, 24), fmt.Sprintf("%d", it.Count)})
		}
		lines = append(lines, "", "Top helped words")
		lines = append(lines, audit.RenderTable([]string{"Word", "Hits"}, hRows, []string{"l", "r"}, []int{18, 6}, true)...)
	}
	if verbose && len(ba.NewCandidateTerms) > 0 {
		lines = append(lines, "", "New candidate words (not in lexicon)")
		lines = append(lines, recurringTermTable(ba.NewCandidateTerms, 8)...)
	}
	return strings.Join(lines, "\n")
}
