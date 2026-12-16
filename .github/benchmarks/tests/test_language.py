"""Language checks for the entry points shared by the CLI and skill directories."""

from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[3]


class LanguageTests(unittest.TestCase):
    def test_public_skill_descriptions_are_english(self):
        for name in ("englessias", "englessias-project-glossary"):
            with self.subTest(name=name):
                text = (ROOT / "skills" / name / "SKILL.md").read_text(encoding="utf-8")
                header = text.split("---", 2)[1]
                self.assertRegex(header, r"(?m)^description:\s+\S")
                self.assertNotRegex(header, "[А-Яа-яЁё]")

    def test_discovery_links_open_the_selected_language(self):
        root = ROOT / "skills" / "englessias"
        text = (root / "SKILL.md").read_text(encoding="utf-8")
        for task in ("discover", "choose"):
            with self.subTest(task=task):
                links = re.findall(r"\((references/" + task + r"(?:\.[a-z]+)?\.md)\)", text)
                self.assertEqual(links[0], f"references/{task}.en.md")
                self.assertIn(f"references/{task}.md", links)
                for link in links:
                    self.assertTrue((root / link).is_file(), link)
