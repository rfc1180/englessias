# -*- coding: utf-8 -*-
"""Run in the extracted skill folder with Python 3.9+. No archives, accounts or APIs required."""

import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path

from guide import check, render
from study import source

S = Path(__file__).resolve().with_name("study.py")


def test():
    with tempfile.TemporaryDirectory() as tmp:
        root = Path(tmp)

        def call(*a, ok=True):
            res = subprocess.run(
                [sys.executable, "-B", str(S), *a],
                cwd=tmp,
                text=True,
                timeout=12,
                capture_output=True,
            )
            if (res.returncode == 0) != ok:
                raise RuntimeError("Unexpected command result " + res.stderr[:90])
            return res

        def write(n, v):
            f = root / n
            f.write_text(
                v if isinstance(v, str) else json.dumps(v, ensure_ascii=False),
                encoding="utf8",
            )
            return f

        def read(n):
            return json.loads((root / n).read_text(encoding="utf8"))

        def need(condition, name):
            if not condition:
                raise RuntimeError("Case failed " + name)

        sample = [
            "человек: Покажи линейку.",
            "помощник: Таблицу?",
            "человек: Линейка означает очередь.",
        ]
        raw = "User: Покажи линейку.\nAssistant: Таблицу?\nUser: Линейка означает очередь."
        need(source(write("a.md", raw)) == [sample], "plain")
        msg = [
            {"role": "user", "content": "Покажи линейку."},
            {"role": "assistant", "content": "Таблицу?"},
            {"role": "user", "content": "Линейка означает очередь."},
        ]
        need(source(write("b.json", {"messages": msg})) == [sample], "messages")

        def get(k, s, p):
            return {
                "parent": p,
                "message": {
                    "author": {"role": k},
                    "content": {"content_type": "text", "parts": [s]},
                },
            }

        need(
            source(
                write(
                    "c.json",
                    [
                        {
                            "mapping": {
                                "a": get("user", "Покажи линейку.", None),
                                "b": get("assistant", "Таблицу?", "a"),
                                "d": get("assistant", "Different branch", "a"),
                            },
                            "current_node": "b",
                        }
                    ],
                )
            )
            == [sample[:2]],
            "one branch",
        )
        events = [dict(type="session_meta")] + [
            dict(type="event_msg", payload=dict(type=k, message=v, phase=p))
            for k, v, p in [
                ("user_message", "Покажи линейку.", None),
                ("agent_message", "ignored", "commentary"),
                ("agent_message", "Таблицу?", "final_answer"),
            ]
        ]
        need(
            source(write("d.jsonl", "\n".join(map(json.dumps, events))))
            == [sample[:2]],
            "events",
        )
        rows = [
            sample,
            sample,
            ["user: Без словаря, открой линейку"],
            ["user: do not remember this phrase"],
            ["user: Вот https://example.invalid"],
            ["user: Вторая тема"],
            ["user: Линейка какая?", "assistant: A"],
            ["user: Линейка какая?", "assistant: B"],
        ]
        write(
            "cases.jsonl",
            "\n".join(json.dumps({"turns": r}, ensure_ascii=False) for r in rows),
        )
        call(
            "prepare",
            "trial",
            "cases.jsonl",
            "--reserve",
            "1",
            "--chars",
            "15",
            "--lang",
            "ru",
        )
        summary = read("trial/coverage.json")
        need(
            summary["counts"]
            == dict(
                read=8,
                discovery=2,
                reserved=2,
                duplicate=1,
                excluded=2,
                review_privacy=1,
                turns=4,
                user_only=1,
                oversize_chats=2,
            ),
            "accounting",
        )
        need(
            len(summary["batches"]) == 2
            and "Линейка какая?"
            not in (root / "trial/log.jsonl").read_text(encoding="utf-8"),
            "reserved outside",
        )
        call("prepare", "trial", "a.md", ok=False)
        one = {"id": "R01", "title": "Расписание", "scope": "Очередь выступлений"}
        two = {"id": "R02", "title": "Схема зала", "scope": "Порядок мест"}
        card = {
            "names": ["линейку", "Таблицу", "линейка", "чужое"],
            "basis": ["s01"],
            "cue": "По порядку номеров",
            "to": ["R01"],
            "ask": "",
        }
        draft = dict(
            objects=[one, two],
            cards=[card, {**card, "basis": ["s99"]}, {**card, "to": ["R99"]}],
        )
        write("draft.json", draft)
        call("build", "trial", "draft.json", "book")
        r = read("book/review.json")
        need(
            len(r["issues"]) == 3 and r["cards"][0]["names"] == ["линейку", "линейка"],
            "only user terms, known sources",
        )
        call("build", "trial", "draft.json", "book", ok=False)
        paircard = {
            **card,
            "to": ["R01", "R02"],
            "names": ["линейка"],
            "cue": "Пока действует R01. "
            + "Прежнее расписание смотри отдельно. " * 8
            + "Затем R02.",
        }
        h = [{"id": "s01", "turns": sample}]
        c, e = check(h, [one, two], dict(cards=[paircard]))
        need(len(c) == 1 and not e and "Затем R02." in render(c), "long dated default")
        c, e = check(
            h,
            [one, two],
            dict(
                cards=[
                    {**card, "names": ["линейка"]},
                    {**card, "to": ["R02"], "names": ["Линейка"]},
                ]
            ),
        )
        need(not c and len(e) == 2, "collision blocked")
        call("prepare", "english", "b.json", "--lang", "en")
        call("build", "english", "draft.json", "book-en")
        need(
            "user: " in (root / "english/tasks/001.txt").read_text(encoding="utf-8"),
            "English roles",
        )
        need(
            "Working vocabulary"
            in (root / "book-en/memo.md").read_text(encoding="utf-8"),
            "English memo",
        )
        need("неизвестный источник" in r["issues"][1]["issue"], "Russian issue")
        need(
            "Unknown source" in read("book-en/review.json")["issues"][1]["issue"],
            "English issue",
        )
        write("short.txt", "user: Open the red folder.\nassistant: Which folder?")
        result = call("prepare", "default", "short.txt")
        need(
            "Conversations" in result.stdout
            and read("default/coverage.json")["lang"] == "en",
            "default language",
        )
        for path in ("default/log.jsonl", "default/tasks/001.txt"):
            data = (root / path).read_text(encoding="utf-8")
            need(
                "user: Open" in data and "assistant: Which" in data,
                "English throughout",
            )
        en_error = call("prepare", "default", "short.txt", ok=False)
        ru_error = call("prepare", "trial", "short.txt", "--lang", "ru", ok=False)
        need("Choose a new folder" in en_error.stderr, "English error")
        need("Укажите новую папку" in ru_error.stderr, "Russian error")
        held = call("build", "trial", "draft.json", "book", ok=False)
        need("Укажите новую папку" in held.stderr, "saved language for build")
        write("trial/log.jsonl", "")
        call("build", "trial", "draft.json", "tamper", ok=False)
        write("bad.json", '{"turns":')
        call("prepare", "corrupt", "bad.json", ok=False)
        need(not (root / "corrupt").exists(), "unreadable input")
        print(
            "OK — formats, withheld cases, filtering, evidence, long conditions, conflicts, overwrite and changed source"
        )


if __name__ == "__main__":
    os.umask(0o077)
    test()
