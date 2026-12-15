package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rfc1180/englessias/internal/audit"
)

func TestAllCandidatesNeedsExplicitJSON(t *testing.T) {
	t.Setenv("ENGLESSIAS_HOME", t.TempDir())
	dir := t.TempDir()
	for _, name := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(`{"role":"user","content":"Bluefin notes, Sparrowpeak, Copperlane and mountain news."}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{"audit", "scan"} {
		var out, stderr bytes.Buffer
		args := []string{cmd, "--all-candidates", "--source", filepath.Join(dir, "*.jsonl"), "--top", "1"}
		if run(args, strings.NewReader(""), &out, &stderr) == 0 || !strings.Contains(stderr.String(), "--json") {
			t.Fatalf("expected JSON guard: %s", stderr.String())
		}
		out.Reset()
		stderr.Reset()
		if run(append(args, "--json"), strings.NewReader(""), &out, &stderr) != 0 {
			t.Fatal(stderr.String())
		}
		var rep audit.AuditReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		if rep.SessionsScanned != 2 || len(rep.TopRecurringTerms) < 2 || rep.CandidateCounts["top_recurring_terms"].Returned != len(rep.TopRecurringTerms) {
			t.Fatalf("incomplete JSON: %s", out.String())
		}
	}
}

func TestInventoryBeforePreviewWithoutChangingTheRanking(t *testing.T) {
	t.Setenv("ENGLESSIAS_HOME", t.TempDir())
	dir := t.TempDir()
	for _, name := range []string{"one", "two"} {
		if err := os.WriteFile(filepath.Join(dir, name+".jsonl"), []byte(`{"role":"user","content":"Bluefin notes and Sparrowpeak."}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	names := filepath.Join(dir, "names.txt")
	write := func(s string) {
		if err := os.WriteFile(names, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{"audit", "scan"} {
		var out, stderr bytes.Buffer
		args := []string{cmd, "--source", filepath.Join(dir, "*.jsonl"), "--top", "1", "--uncovered", "--inventory", names}
		if run([]string{cmd, "--inventory=", "--json", "--source", filepath.Join(dir, "*.jsonl"), "--save-checkpoint"}, strings.NewReader(""), &out, &stderr) == 0 {
			t.Fatal("empty inventory flag accepted")
		}
		if _, err := os.Stat(audit.ScanStatePath("")); !os.IsNotExist(err) {
			t.Fatal("empty inventory advanced checkpoint")
		}
		out.Reset()
		stderr.Reset()
		write("\ufeffSPARROWPEAK\nbluefin\r\nBluefin\nAbsentName\n")
		if run(args, strings.NewReader(""), &out, &stderr) == 0 || !strings.Contains(stderr.String(), "--json") {
			t.Fatal("missing JSON guard")
		}
		out.Reset()
		stderr.Reset()
		args = append(args, "--json")
		if run(args, strings.NewReader(""), &out, &stderr) != 0 {
			t.Fatal(stderr.String())
		}
		var rep audit.AuditReport
		if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
			t.Fatal(err)
		}
		if rep.InventoryChecked != 3 || len(rep.InventoryMatches) != 2 || len(rep.TopRecurringTerms) != 1 || rep.InventoryMatches[1].Rank <= 1 || rep.InventoryMatches[1].Sessions != 2 || rep.InventoryMatches[1].SourceSessions["source1"] != 2 || strings.Contains(out.String(), "AbsentName") {
			t.Fatalf("bad inventory %+v", rep)
		}
		for _, bad := range []string{"\n\n", "a\xff", "column\tcolumn", "user@example.org", strings.Repeat("x", 257)} {
			write(bad)
			out.Reset()
			stderr.Reset()
			if run(args, strings.NewReader(""), &out, &stderr) == 0 || out.Len() != 0 || strings.Contains(stderr.String(), bad) {
				t.Fatal("bad inventory accepted or echoed")
			}
		}
	}
}

func TestAuditCompareReadOnly(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	t.Setenv("ENGLESSIAS_HOME", home)
	put := func(name, txt string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte(txt), 0600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	old := put("before.tsv", "term\taliases\tmeaning\nBluefin\t\tfish\nMeadowtown\t\ttown\n")
	next := put("after.tsv", "term\taliases\tmeaning\nCopperhill\t\thill\nMeadowtown\t\tcity\n")
	put("live.jsonl", `{"role":"user","content":"compare Bluefin and Copperhill"}
{"role":"user","content":"check Meadowtown"}
{"role":"user","content":"later please"}`)
	put("bot.jsonl", `{"type":"session_meta","payload":{"source":"exec"}}
{"role":"user","content":"look for Copperhill"}`)
	args := []string{"audit", "--source", filepath.Join(dir, "*.jsonl"), "--full", "--json", "--lexicon", old, "--compare-lexicon", next}
	for _, redact := range []bool{false, true} {
		if redact {
			args = append(args, "--redact")
		}
		var out, stderr bytes.Buffer
		if run(args, strings.NewReader(""), &out, &stderr) != 0 {
			t.Fatal(stderr.String())
		}
		var report audit.AuditReport
		if err := json.Unmarshal(out.Bytes(), &report); err != nil {
			t.Fatal(err)
		}
		r := report.Replay
		if r == nil || r.Prompts != 3 || r.Changed != 2 || r.Added != 1 || r.Removed != 1 || r.AddedTerms["Copperhill"] != 1 || r.RemovedTerms["Bluefin"] != 1 {
			t.Fatalf("wrong replay: %+v", r)
		}
		if redact && len(r.Examples) != 0 || !redact && (len(r.Examples) != 2 || r.Examples[1].Turn != 2) {
			t.Fatal("wrong replay examples")
		}
		payload, _ := json.Marshal(r)
		if strings.Contains(string(payload), "compare Bluefin") || strings.Contains(string(payload), "city") {
			t.Fatal("unexpected prompt or definition in replay")
		}
	}
	for _, bad := range [][]string{{"audit", "--compare-lexicon", next, "--json"}, append(args, "--save-checkpoint"), append(args, "--compare-lexicon="), append(args, "--compare-lexicon", put("empty.tsv", ""))} {
		var out, stderr bytes.Buffer
		if run(bad, strings.NewReader(""), &out, &stderr) == 0 {
			t.Fatal("accepted invalid comparison")
		}
	}
	if files, err := os.ReadDir(home); err != nil || len(files) > 0 {
		t.Fatal("replay changed user state")
	}
}
