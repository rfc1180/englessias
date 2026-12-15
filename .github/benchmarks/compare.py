#!/usr/bin/env python3
"""Compare three ways of selecting a reference for a first prompt. Python 3.9+."""
import argparse
import csv
import hashlib
import io
import json
import math
import os
from pathlib import Path
import platform
import re
import shutil
import statistics
import subprocess
import tempfile
import time
import unicodedata

HERE = Path(__file__).resolve().parent
PACKS = HERE.parents[1] / "docs" / "ru" / "slovar"
GROUPS = ("literal", "spoken", "negative")


def check(ok, message):
    if not ok:
        raise ValueError(message)


def digest(text):
    return hashlib.sha256(text.encode("utf-8")).hexdigest()


def load_inputs():
    packs = []
    for name in ("data", "infra", "web", "agents"):
        lines = (PACKS / (name + ".tsv")).read_text(encoding="utf-8").splitlines()
        check(len(lines) == 11 and (not packs or lines[0] == packs[0]), name)
        packs.extend(lines[1:] if packs else lines)
    lexicon = "\n".join(packs) + "\n"
    terms = list(csv.DictReader(io.StringIO(lexicon), delimiter="\t"))
    check(len({r["term"] for r in terms}) == 40, "Need 40 unique terms")
    check(len({r["ref"] for r in terms}) == 40, "Need 40 distinct references")
    check(all(r["ref"].startswith("https://") for r in terms), "Expected HTTPS links")
    corpus = (HERE / "holdout.tsv").read_text(encoding="utf-8")
    cases = list(csv.DictReader(io.StringIO(corpus), delimiter="\t"))
    check(len(cases) == 120 and len({r["prompt"] for r in cases}) == 120, "Check prompts")
    for group in GROUPS:
        targets = [r["expected"] for r in cases if r["group"] == group]
        want = ["-"] * 40 if group == "negative" else [r["term"] for r in terms]
        check(sorted(targets) == sorted(want), "Bad labels in " + group)
    return terms, cases, lexicon, corpus


def normalize(s):
    return unicodedata.normalize("NFC", s).casefold()


def pattern(s):
    return re.compile(r"(?<!\w)" + re.escape(normalize(s.strip())) + r"(?!\w)")


def make_index(terms, aliases):
    index = []
    for row in terms:
        names = [row["term"]]
        blockers = []
        if aliases:
            names += row["aliases"].split(",")
            rule = row["context"]
            if rule:
                check(rule.startswith("not:"), "Unsupported guard " + rule)
                blockers = [pattern(word) for word in rule[4:].split(",")]
        for name in names:
            if name.strip():
                index.append((pattern(name), row["ref"], blockers))
    return index


def lookup(prompt, index):
    """Resolve overlapping names longest first, e.g. GitHub Copilot before GitHub."""
    text = normalize(prompt)
    spans = []
    for regex, ref, blockers in index:
        if not any(word.search(text) for word in blockers):
            spans.extend((m.start(), m.end(), ref) for m in regex.finditer(text))
    used = set()
    found = set()
    for start, end, ref in sorted(spans, key=lambda x: (x[0] - x[1], x[0])):
        if used.isdisjoint(range(start, end)):
            found.add(ref)
            used.update(range(start, end))
    return found


def score(method, predictions, rows, refs):
    counts = {key: {"correct": 0, "total": 0} for key in GROUPS}
    errors = []
    for line, (row, actual) in enumerate(zip(rows, predictions), 2):
        name = row["expected"]
        expected = set() if name == "-" else {refs[name]}
        group = counts[row["group"]]
        group["total"] += 1
        if actual == expected:
            group["correct"] += 1
        else:
            errors.append({"line": line, "expected": name,
                           "received": sorted(k for k, url in refs.items() if url in actual)})
    check(len(rows) == len(predictions), "Missing predictions")
    return {"method": method, "by_group": counts, "correct": len(rows) - len(errors),
            "irrelevant_prompts_with_hints": counts["negative"]["total"] - counts["negative"]["correct"],
            "mismatches": errors}


def benchmark(binary, timings):
    terms, rows, dictionary, corpus = load_inputs()
    refs = {r["term"]: r["ref"] for r in terms}
    methods = []
    for label, aliases in (("names", False), ("names_aliases_guards", True)):
        index = make_index(terms, aliases)
        predicted = [lookup(r["prompt"], index) for r in rows]
        methods.append(score(label, predicted, rows, refs))

    with tempfile.TemporaryDirectory() as tmp:
        # No real chat history, agent configuration, secrets or personal glossary needed.
        env = {k: os.environ[k] for k in ("PATH", "SYSTEMROOT", "WINDIR") if k in os.environ}
        env.update(HOME=tmp, USERPROFILE=tmp, ENGLESSIAS_HOME=str(Path(tmp) / "profile"))
        def run(*args, data=""):
            return subprocess.run([binary, *args], input=data, stdout=subprocess.PIPE,
                                  check=True, timeout=30, cwd=tmp, env=env,
                                  encoding="utf-8").stdout
        version = run("--version").strip()
        Path(tmp, "terms.tsv").write_bytes(dictionary.encode("utf-8"))
        run("init")
        run("import", "terms.tsv")
        lines = {"- {term}{tag} — {meaning} [{ref}]".format(tag=tag, **entry): entry["ref"]
                 for tag in ("", " (check context)") for entry in terms}
        cautious = []
        predicted = []
        elapsed = []
        for i, row in enumerate(rows):
            data = json.dumps({"session_id": f"first-{i}", "hook_event_name": "UserPromptSubmit",
                               "prompt": row["prompt"]}, ensure_ascii=False)
            start = time.perf_counter_ns()
            out = run("hook", "--format", "wrapped", data=data)
            elapsed.append((time.perf_counter_ns() - start) / 1e6)
            reply = json.loads(out)
            links = []
            if reply != {}:
                hint = reply["hookSpecificOutput"]["additionalContext"]
                parts = hint.splitlines()
                check(len(parts) >= 2 and parts[0].startswith("englessias lexicon"), "Bad header")
                links = [lines[line] for line in parts[1:]]
                if " (check context)" in hint:
                    cautious.append(i + 2)
                check(len(set(links)) == len(links), "Duplicate hints")
            predicted.append(set(links))
        methods.append(score("englessias", predicted, rows, refs))
        methods[-1]["check_context_lines"] = cautious
    mismatches = {m["method"]: m.pop("mismatches") for m in methods}
    report = {"version": version, "cases": len(rows), "terms": len(terms),
              "cases_sha256_lf": digest(corpus), "dictionary_sha256_lf": digest(dictionary),
              "methods": methods, "mismatches": mismatches}
    if timings:
        report["local_ms"] = {"os": platform.system(), "arch": platform.machine(),
                              "first_process": round(elapsed[0], 2),
                              "all_processes": len(elapsed),
                              "median": round(statistics.median(elapsed), 2),
                              "p95": round(sorted(elapsed)[math.ceil(len(elapsed) * .95) - 1], 2)}
    return report


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", help="path to englessias or name on PATH")
    parser.add_argument("--timings", action="store_true", help="include machine-dependent wall time")
    parser.add_argument("--check", action="store_true", help="compare with the published results")
    options = parser.parse_args()
    match = shutil.which(options.binary)
    if not match:
        parser.error("englessias binary not found")
    result = benchmark(str(Path(match).resolve()), options.timings)
    print(json.dumps(result, indent=2, ensure_ascii=False))
    if options.check:
        expected = json.loads((HERE / "results.json").read_text(encoding="utf-8"))
        # Version bumps alone should not invalidate unchanged measurements.
        expected.pop("version")
        check({k: v for k, v in result.items() if k not in ("local_ms", "version")} == expected,
              "Results differ. Review the per-row outcomes before updating the published table.")


if __name__ == "__main__":
    main()
