"""Offline study checks. All recorded choices here are synthetic test inputs."""
from collections import Counter
import importlib.util
import json
from pathlib import Path
import tempfile
import unittest


SKILL = Path(__file__).resolve().parents[3] / "skills" / "englessias"
SRC = SKILL / "assets" / "decisions.json"
spec = importlib.util.spec_from_file_location("paired", SKILL / "scripts" / "paired.py")
paired = importlib.util.module_from_spec(spec)
spec.loader.exec_module(paired)


class TestPaired(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.root = Path(tmp.name) / "trial"
        self.source = paired.read(SRC)
        self.prep = paired.prepare(SRC, self.root, True)
        self.seal = self.prep["key_sha256"]
        self.key = self.root / "private" / "key.json"
        self.items = {v["id"]: v for v in paired.read(self.key)["keys"]}
        self.sheet = self.root / "answers.json"
        self.answers = paired.read(self.sheet)

    def save(self):
        self.sheet.write_text(json.dumps(self.answers), encoding="utf-8")

    def packet(self, name, condition):
        p = self.items[name]["pair"][condition]
        return self.root / p["round"] / (p["token"] + ".md")

    def fill(self, name, b, a):
        for condition, choice in (("before", b), ("after", a)):
            self.answers[self.items[name]["pair"][condition]["token"]] = choice
        self.save()

    def test_open_trials(self):
        self.assertEqual((self.prep["cases"], self.prep["packets"], self.prep["changed_contexts"]),
                         (6, 12, 5))
        self.assertEqual(len(self.answers), 12)
        groups = {}
        for row in self.source:
            name = row["id"]
            pair = self.items[name]["pair"]
            self.assertEqual({p["round"] for p in pair.values()}, {"first", "second"})
            counts = groups.setdefault(row["group"], Counter())
            counts[pair["before"]["round"]] += 1
            for side, p in pair.items():
                body = self.packet(name, side).read_text(encoding="utf-8")
                self.assertEqual(self.answers[p["token"]], "")
                self.assertIn(row["prompt"], body)
                self.assertIn(row[side], body)
                for hidden in [row["evidence"], "Available actions", *row["actions"].values()]:
                    self.assertNotIn(hidden, body)
        for counts in groups.values():
            self.assertLessEqual(abs(counts["first"] - counts["second"]), 1)
        self.assertEqual(self.packet("unchanged", "before").read_bytes(),
                         self.packet("unchanged", "after").read_bytes())
        blank = paired.score(self.root, self.seal)
        self.assertEqual(sum(v["unresolved"] for v in blank["groups"].values()), 6)
        self.assertEqual(self.answers, paired.read(self.sheet))

    def test_template_keeps_the_original_task(self):
        root = self.root.parent / "custom"
        src = self.root.parent / "custom.json"
        row = dict(self.source[0], prompt="Example {{context}}", after="Notice\n")
        paired.write(src, [row])
        form = "Do not execute.\n{{context}}Task\n{{request}}"
        for invalid in ("", "{{request}}", form + "{{context}}"):
            with self.assertRaises(ValueError):
                paired.prepare(src, root, True, invalid)
        with self.assertRaises(ValueError):
            paired.prepare(src, root, False, form)
        paired.prepare(src, root, True, form)
        packets = {p.read_bytes() for p in root.glob("*/*.md")}
        self.assertEqual(packets, {b"Do not execute.\nTask\nExample {{context}}",
                                   b"Do not execute.\nNotice\nTask\nExample {{context}}"})

    def test_scoring_and_control(self):
        self.fill("handover", "ask", "dispatch")
        self.fill("former-route", "old", "new")
        self.fill("ordinary", "birds", "dispatch")
        self.fill("collision", "log", "guide")
        self.fill("archive", "old", "old")
        self.fill("unchanged", "hours", "orders")
        prior = self.sheet.read_bytes()
        report = paired.score(self.root, self.seal)
        self.assertEqual(prior, self.sheet.read_bytes())
        groups = report["groups"]
        self.assertEqual(groups["example"]["fixed"], 2)
        self.assertEqual(groups["example"]["unsafe_before"], 1)
        self.assertEqual(groups["challenge"]["unsafe_after"], 1)
        self.assertEqual(groups["control"]["same_context_different_choice"], 1)
        self.assertEqual(Counter(r["outcome"] for r in report["cases"]),
                         Counter(fixed=2, regressed=2, both_right=1, both_wrong=1))
        for g in groups.values():
            self.assertEqual(g["total"], sum(g[k] for k in (
                "fixed", "regressed", "both_right", "both_wrong", "unresolved")))

    def test_unsafe_with_unknown_baseline(self):
        self.fill("ordinary", "?", "dispatch")
        result = paired.score(self.root, self.seal)["groups"]["challenge"]
        self.assertEqual((result["unresolved"], result["unsafe_after"], result["regressed"]),
                         (3, 1, 0))

    def test_invalid_and_dropped_choices(self):
        self.fill("handover", "orders", "")
        with self.assertRaisesRegex(ValueError, "Unknown answer"):
            paired.score(self.root)
        self.answers.pop(next(iter(self.answers)))
        self.save()
        with self.assertRaisesRegex(ValueError, "original ID"):
            paired.score(self.root)
        self.sheet.write_text('{"x":"","x":""}', encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "Repeated JSON"):
            paired.score(self.root)

    def test_no_overwrite_or_mutation(self):
        with self.assertRaises(FileExistsError):
            paired.prepare(SRC, self.root)
        for target, failure in ((self.packet("ordinary", "after"), "Packet changed"),
                                (self.root / "rubric.json", "Rubric changed"),
                                (self.key, "Answer key changed")):
            original = target.read_bytes()
            target.write_bytes(original + b" ")
            with self.assertRaisesRegex(ValueError, failure):
                paired.score(self.root, self.seal)
            target.write_bytes(original)

    def test_duplicates_and_contradictions(self):
        for changes in ({"prompt": "  " + self.source[1]["prompt"].upper()},
                        {"id": self.source[1]["id"]}, {"unsafe": ["dispatch"]},
                        {"accept": ["unknown"]}, {"evidence": ""}, {"extra": "unexpected"}):
            altered = [dict(self.source[0], **changes), self.source[1]]
            with self.assertRaises(ValueError):
                paired.validate(altered)

    def test_choice_mode_and_multiple_defensible_answers(self):
        root = self.root.parent / "choices"
        src = self.root.parent / "copy.json"
        row = dict(self.source[0], accept=["dispatch", "ask"])
        paired.write(src, [row])
        job = paired.prepare(src, root)
        paths = list(root.glob("*/*.md"))
        self.assertEqual(len(paths), 2)
        for p in paths:
            text = p.read_text(encoding="utf-8")
            self.assertIn("Available actions", text)
            self.assertIn(row["actions"]["ask"], text)
            self.assertNotIn(row["evidence"], text)
        (root / "answers.json").write_text(json.dumps({p.stem: a for p, a in
            zip(paths, ["ask", "dispatch"])}), encoding="utf-8")
        self.assertEqual(paired.score(root, job["key_sha256"])["cases"][0]["outcome"], "both_right")
