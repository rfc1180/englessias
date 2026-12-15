"""Checks for the comparison protocol. No model, user data or network is involved."""
from pathlib import Path
import sys
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import compare


class ReferenceTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        terms, _, _, _ = compare.load_inputs()
        cls.refs = {r["term"]: r["ref"] for r in terms}
        cls.names = compare.make_index(terms, False)
        cls.aliases = compare.make_index(terms, True)

    def test_unicode_boundaries_and_overlap(self):
        self.assertEqual(compare.lookup("пакет mygithubtools", self.names), set())
        self.assertEqual(compare.lookup("в GitHub Copilot?", self.names),
                         {self.refs["GitHub Copilot"]})
        self.assertEqual(compare.lookup("git и GIT", self.names), {self.refs["Git"]})

    def test_literal_guard(self):
        self.assertEqual(compare.lookup("Кэш и редис", self.names), set())
        self.assertEqual(compare.lookup("Кэш и редис", self.aliases), {self.refs["Redis"]})
        self.assertEqual(compare.lookup("Салат и редис", self.aliases), set())

    def test_strict_score(self):
        rows = [{"expected": "Git", "group": "literal"},
                {"expected": "Git", "group": "spoken"},
                {"expected": "-", "group": "negative"}]
        first = {self.refs["Git"]}
        extra = {self.refs["Git"], self.refs["Docker"]}
        result = compare.score("check", [first, extra, first], rows, self.refs)
        self.assertEqual(result["correct"], 1)
        self.assertEqual(result["irrelevant_prompts_with_hints"], 1)
        self.assertEqual([r["line"] for r in result["mismatches"]], [3, 4])
        with self.assertRaises(ValueError):
            compare.score("check", [first], rows, self.refs)


if __name__ == "__main__":
    unittest.main()
