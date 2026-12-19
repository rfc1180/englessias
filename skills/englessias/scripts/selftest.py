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
        phrase = dict(
            kind="phrase",
            names=["Покажи"],
            basis=["s01"],
            to=[],
            cue="Показать результат",
            boundary="Кроме цитаты",
        )
        for language, label in (("en", "Exception"), ("ru", "Исключение")):
            valid, issues = check(h, [], {"cards": [phrase]}, language)
            need(len(valid) == 1 and not issues, "phrase without invented destination")
            memo = render(valid, language)
            need(label in memo and phrase["boundary"] in memo, "explicit exception")
        for change in [
            dict(kind="object"),
            dict(kind="other"),
            dict(to=["R01"]),
            dict(to=None),
            dict(names=["Таблицу"]),
            dict(boundary=""),
            dict(boundary="https://example.invalid"),
            dict(basis=["s404"]),
        ]:
            valid, issues = check(h, [one], {"cards": [{**phrase, **change}]})
            need(not valid and issues, "invalid phrase")
        for other in [{**phrase, "cue": "Остановиться"}, {**card, "names": ["Покажи"]}]:
            valid, issues = check(h, [one], {"cards": [phrase, other]})
            need(not valid and len(issues) == 2, "conflicting actions")
        fresh_rows = [
            {
                "turns": [
                    "user: Meet Redseed tomorrow, narrow frame.",
                    "assistant: OnlyBot Hint",
                    "user: Actually use green.",
                ]
            },
            {
                "turns": [
                    "user: Try Redseed again, narrow frame.",
                    "user: Try Redseed again, narrow frame.",
                ]
            },
            {"turns": ["user: Off the record, Omitted"]},
            {"turns": ["user: Keep HiddenSeed private"]},
        ]
        write("split.json", fresh_rows)
        write(
            "catalog.json",
            [
                one,
                two,
                dict(id="R03", title="Схема сцены", scope="Сцена"),
                dict(id="R04", title="Redseed", scope="A sample"),
            ],
        )
        call(
            "prepare",
            "multi",
            "split.json",
            "--chars",
            "12",
            "--reserve",
            "1",
            "--catalog",
            "catalog.json",
        )
        scan = read("multi/survey.json")
        need(
            scan["chats"] == 2
            and read("multi/coverage.json")["counts"]["user_only"] == 1,
            "held-out turns excluded from discovery counts",
        )
        need(
            scan["corrections"] == ["s01"]
            and any(
                r["form"] == "narrow frame" and r["chats"] == 2 for r in scan["edges"]
            ),
            "distinct repeated clauses across packets",
        )
        need(
            any(r["form"] == "redseed" and r["chats"] == 2 for r in scan["terms"])
            and scan["unlinked"][0]["exact"] == 2,
            "title and internal term",
        )
        newcard = dict(
            names=["Redseed"], basis=["s02"], cue="Use the project", to=["R04"]
        )
        write("new.json", dict(cards=[newcard]))
        call("build", "multi", "new.json", "after")
        gaps = read("after/gaps.json")
        need(
            len(gaps["unlinked"]) == 3
            and not any(
                x["form"] == "redseed"
                for key in ("terms", "edges", "names")
                for x in gaps[key]
            ),
            "known forms and linked targets removed",
        )
        queue = (root / "after/revisit.txt").read_text(encoding="utf-8")
        all_signals = (queue + str(scan) + str(gaps)).lower()
        need(
            "remaining" in queue
            and not any(
                word in all_signals for word in ("omitted", "hiddenseed", "onlybot")
            ),
            "no held-out or assistant evidence",
        )
        need(
            json.loads(call("find", "multi", "СХЕМА").stdout)["count"] == 2,
            "two matching titles",
        )
        need(
            json.loads(call("find", "multi", "схема зала").stdout)["matches"][0]["id"]
            == "R02",
            "one matching title",
        )
        need(
            json.loads(call("find", "multi", "схем").stdout)["count"] == 0,
            "whole words",
        )
        call("find", "multi", "на", ok=False)
        write("multi/catalog.json", [])
        call("find", "multi", "Redseed", ok=False)

        # The same archive goes to each reader. One packet lacks a glossary entry.
        write(
            "part.json",
            [
                dict(
                    turns=[
                        "user: Open copper.",
                        "assistant: Ready.",
                        "user: North rack.",
                    ]
                ),
                dict(
                    turns=[
                        "user: Check lake.",
                        "assistant: Ready.",
                        "user: Still unclear.",
                    ]
                ),
                dict(turns=["user: Hidden control."]),
            ],
        )
        write("resources.json", [one, two])

        def prep(dest, mode):
            call(
                "prepare",
                dest,
                "part.json",
                "--catalog",
                "resources.json",
                "--mode",
                mode,
                "--reserve",
                "1",
                "--per-packet",
                "1",
            )

        prep("panel", "panel")
        prep("whole", "full")
        need(len(read("panel/coverage.json")["batches"]) == 2, "bounded packets")
        call("prepare", "negative", "part.json", "--per-packet", "0", ok=False)
        for d in ("left", "right"):
            (root / d).mkdir()

        def reply(d, i):
            batch = read("panel/coverage.json")["batches"][i - 1]
            sid = batch["chats"][0]
            card = dict(
                names=["copper"],
                basis=[sid],
                cue="Check the current position",
                to=["R01" if d == "left" else "R02"],
            )
            return dict(
                ticket=batch["ticket"],
                objects=[],
                cards=[card] if i == 1 else [],
                examined=[
                    [
                        sid,
                        "Inventory",
                        "North rack" if i == 1 else "Still unclear",
                        d + " review",
                    ]
                ],
                resources=[
                    [rid, "No verified local form"] for rid in batch["resources"]
                ],
            )

        for d in ("left", "right"):
            for i in (1, 2):
                write(d + "/%03d.json" % i, reply(d, i))
        first = ("--reader", "First", "high", "left")
        second = ("--reader", "Second", "high", "right")

        def collect(dest, ok, other=second):
            return call("collect", "panel", dest, *first, *other, ok=ok)

        collect("one-reader", False, ())
        collect("same", False, ("--reader", "FIRST", "high", "right"))
        collect("same-path", False, ("--reader", "Other", "high", "left"))
        collect("low", False, ("--reader", "Other", "medium", "right"))
        call("collect", "whole", "solo", *first)
        need(read("solo/audit.json")["accounted"], "one model reads everything")
        call("collect", "trial", "no-quick", *first, ok=False)
        collect("together", True)
        report = read("together/audit.json")
        need(
            report["accounted"]
            and "different_targets" in report["forms"]["copper"]["flags"],
            "all conversations and competing targets",
        )
        need(
            all(r["reviewed"] == 2 and r["resources"] == 2 for r in report["readers"]),
            "cross-packet accounting",
        )
        bundle = (root / "together/reconcile/001.txt").read_text(encoding="utf-8")
        need(
            "North rack" in bundle
            and "Still unclear" not in bundle
            and "Hidden control" not in bundle
            and "left review" in bundle
            and "right review" in bundle,
            "only the assigned conversations and both reports",
        )
        write("skip.json", {"cards": []})
        call("build", "panel", "skip.json", "pending", "--review", "together")
        need(
            read("pending/decisions.json")["pending"] == ["copper"],
            "dropped spelling visible",
        )
        write("decline.json", {"cards": [], "deferred": [["Copper", "Ambiguous."]]})
        call("build", "panel", "decline.json", "closed", "--review", "together")
        need(not read("closed/decisions.json")["pending"], "reason closes deferral")
        call(
            "build",
            "whole",
            "decline.json",
            "mismatch",
            "--review",
            "together",
            ok=False,
        )
        write("right/002.json", reply("left", 2))
        collect("copied", False)
        need(read("copied/audit.json")["same_responses"] == [2], "copied results")
        for field, bad in (
            ("ticket", "stale"),
            ("resources", []),
            ("examined", [["s02", "Inventory", "Ready", "No new finding"]]),
        ):
            write("right/002.json", {**reply("right", 2), field: bad})
            collect("bad-" + field, False)
            need(
                not (root / ("bad-" + field) / "reconcile").exists(),
                "no reconciliation for incomplete input",
            )
        (root / "right/002.json").unlink()
        collect("partial", False)
        need(
            read("partial/audit.json")["readers"][1]["packets"][1]["missing"]
            == ["s02"],
            "missing packet identified",
        )
        write("right/002.json", reply("right", 2))
        collect("resumed", True)
        need(read("resumed/audit.json") == report, "completed packets reusable")

        call(
            "prepare",
            "library",
            "part.json",
            "--mode",
            "sources",
            "--catalog",
            "resources.json",
            ok=False,
        )
        call("prepare", "library", "--mode", "sources", "--catalog", "resources.json")
        call("find", "library", "расписание")
        need(
            not (root / "library/log.jsonl").read_text(),
            "source-only mode has no history",
        )
        ticket = read("library/coverage.json")["batches"][0]["ticket"]
        answer = dict(
            ticket=ticket,
            cards=[],
            examined=[],
            resources=[["R01", "Schedules"], ["R02", "Map"]],
        )
        write("left/001.json", answer)
        call("collect", "library", "guide", *first)
        need(
            "Schedules" in (root / "guide/resources.md").read_text(encoding="utf8")
            and not (root / "guide/memo.md").exists(),
            "separate catalog notes",
        )
        call("build", "library", "draft.json", "invented", ok=False)
        write("left/001.json", dict(answer, cards=[card]))
        call("collect", "library", "bad-guide", *first, ok=False)
        # A checkpoint never advances on a partial read or an unexplained loss.
        need(
            not (root / "pending/next.json").exists(), "unresolved form cannot advance"
        )
        call("build", "panel", "decline.json", "unfinished", "--review", "one-reader")
        need(
            not (root / "unfinished/next.json").exists(),
            "partial response cannot advance",
        )
        call("prepare", "badweek", "part.json", "--since", "pending", ok=False)
        call("prepare", "unbased", "part.json", "--mode", "weekly", ok=False)
        call(
            "prepare",
            "repeated",
            "part.json",
            "--since",
            "closed",
            "--catalog",
            "resources.json",
        )
        quiet = read("repeated/coverage.json")
        need(
            quiet["counts"]["unchanged"] == 2
            and quiet["counts"]["reserved_before"] == 1
            and not (root / "repeated/tasks").exists(),
            "nothing to re-read",
        )
        call("collect", "repeated", "empty-compare", *first, ok=False)
        original = read("part.json")
        write(
            "more.json",
            [
                original[1],
                dict(turns=original[0]["turns"] + ["user: Now check silver."]),
                dict(turns=["user: Check amber."]),
                dict(turns=["user: Check amber."]),
                dict(turns=original[2]["turns"] + ["user: Later hidden correction."]),
                dict(turns=["user: Do not remember this."]),
                dict(turns=["user: Private https://example.invalid"]),
            ],
        )
        call(
            "prepare",
            "new",
            "more.json",
            "--mode",
            "weekly",
            "--since",
            "closed",
            "--catalog",
            "resources.json",
            "--lang",
            "ru",
        )
        account = read("new/coverage.json")
        need(
            all(
                account["counts"].get(k) == n
                for k, n in dict(
                    read=7,
                    discovery=2,
                    duplicate=1,
                    unchanged=1,
                    reserved_before=1,
                    excluded=1,
                    review_privacy=1,
                ).items()
            ),
            "incremental counts",
        )
        got = (root / "new/tasks/001.txt").read_text(encoding="utf-8")
        need(
            all(x in got for x in ("North rack", "silver", "amber"))
            and not any(
                x in got
                for x in (
                    "Hidden control",
                    "Still unclear",
                    "Later hidden",
                    "example.invalid",
                )
            ),
            "whole continuation, no prior holds or unchanged conversations",
        )
        need(account["batches"][0]["resources"] == [], "no second catalog audit")
        add = [
            dict(names=["silver"], to=["R02"], cue="Use a map", basis=["s01"]),
            dict(names=["amber"], to=["R01"], cue="Use the timetable", basis=["s02"]),
        ]
        response = dict(
            ticket=account["batches"][0]["ticket"],
            cards=add,
            examined=[
                ["s01", "Area", "Now check silver", "Change"],
                ["s02", "Area", "amber", "New"],
            ],
            resources=[],
        )
        write("left/001.json", response)
        call("collect", "new", "newreport", *first)
        write(
            "overlap.json",
            dict(cards=add, deferred=[["SILVER", "Only capitalization differs."]]),
        )
        call(
            "build", "new", "overlap.json", "overlap", "--review", "newreport", ok=False
        )
        need(
            not (root / "overlap/next.json").exists(),
            "deferred duplicates block progress",
        )
        write("newdraft.json", dict(cards=add))
        call("build", "new", "newdraft.json", "accepted", "--review", "newreport")
        need(read("accepted/changes.json")["new"] == ["amber", "silver"], "new items")
        checkpoint = (root / "accepted/next.json").read_text(encoding="utf-8")
        need(
            all(
                k not in checkpoint.lower()
                for k in ["copper", "silver", "amber", "hidden", "north rack"]
            ),
            "no literal forms or evidence in checkpoint",
        )
        call(
            "prepare",
            "again",
            "more.json",
            "part.json",
            "--since",
            "accepted",
            "--catalog",
            "resources.json",
        )
        need(read("again/coverage.json")["mode"] == "idle", "earlier batches retained")
        write("updated-resources.json", [one, {**two, "scope": "Revised seating plan"}])
        call(
            "prepare",
            "relocated",
            "part.json",
            "--since",
            "accepted",
            "--catalog",
            "updated-resources.json",
        )
        need(
            read("relocated/coverage.json")["mode"] == "sources"
            and read("relocated/coverage.json")["batches"][0]["resources"] == ["R02"],
            "only the changed resource when conversations are unchanged",
        )
        write(
            "left/001.json",
            dict(
                ticket=read("relocated/coverage.json")["batches"][0]["ticket"],
                examined=[],
                cards=[],
                resources=[["R02", "A different seating plan"]],
            ),
        )
        call("collect", "relocated", "mapped", *first)
        call(
            "prepare",
            "after-map",
            "more.json",
            "--since",
            "mapped",
            "--catalog",
            "updated-resources.json",
        )
        need(
            read("after-map/coverage.json")["mode"] == "idle",
            "resource check carries conversation state",
        )
        from cycle import advance

        state = read("accepted/next.json")["state"]
        _, change = advance(
            state, [one, two], [add[0], {**add[1], "to": ["R02"]}], [one, two]
        )
        need(
            change["same"] == ["silver"] and change["compare"] == ["amber"],
            "changed meaning",
        )
        areas = (root / "accepted/areas.md").read_text(encoding="utf-8")
        need(
            "s01" in areas
            and "s02" in areas
            and "Area" in areas
            and "Hidden control" not in areas,
            "area overview without controls",
        )
        prior, _ = advance(
            state,
            [one, two],
            [{**add[0], "names": ["silver", "silver map", "silver sheet"]}],
            [one, two],
        )
        nextone, changed = advance(
            prior["state"], [one, two], [{**add[0], "to": ["R01"]}], [one, two]
        )
        need(
            changed["related"] == {"silver": 2} and "silver" not in json.dumps(nextone),
            "old variants, fingerprints only",
        )
        _, changed = advance(nextone["state"], [one, two], add, [one, two])
        need(changed["related"] == {"silver": 2}, "groups survive partial mentions")
        import paired
        from cycle import digest

        def launch(dest, *args, ok=True):
            reply = subprocess.run(
                [
                    sys.executable,
                    "-B",
                    str(S.with_name("rounds.py")),
                    "new",
                    "accepted",
                    dest,
                    *args,
                ],
                cwd=tmp,
                capture_output=True,
                text=True,
                timeout=12,
            )
            need(
                (reply.returncode == 0) == ok, "round " + dest + " " + reply.stderr[:90]
            )
            if not ok:
                need(
                    not (root / dest).exists(), "rejected reply leaves no partial work"
                )

        def state(folder):
            return read(folder + "/history.json")["state"]

        def report(folder, *rows):
            return dict(ticket=digest(state(folder))[:16], reviews=list(rows))

        def advance_round(start, dest, body, ok=True):
            write("report.json", body)
            launch(dest, "--from", start, "--reply", "report.json", ok=ok)

        write("questions.json", ["Where to look?", "What was requested?"])
        launch("one", "--questions", "questions.json", "--limit", "3")
        launch("wrong-limit", "--limit", "0", ok=False)
        firstcheck = dict(
            id="1",
            basis=["s01", "Now check silver"],
            check="Check the source",
            changes=[],
            open="",
            blocked="",
        )
        secondcheck = dict(
            id="2",
            basis=["s02", "amber"],
            check="Check the action",
            changes=[["s02", "amber", "Open a map", "Verify the time"]],
            open="Which date?",
            blocked="",
        )
        advance_round("one", "missing-topic", report("one", firstcheck), False)
        advance_round(
            "one",
            "wrong-quote",
            report(
                "one", dict(firstcheck, basis=["s01", "Hidden control"]), secondcheck
            ),
            False,
        )
        wait = dict(firstcheck, basis=[], blocked="Need an example")
        advance_round("one", "stuck", report("one", wait, dict(wait, id="2")))
        need(
            not (root / "stuck/next.txt").exists(),
            "missing evidence is not a quiet pass",
        )
        launch("released", "--from", "stuck", "--resume")
        need((root / "released/next.txt").is_file(), "explicit restart")
        advance_round("one", "two", report("one", firstcheck, secondcheck))
        need(
            "Which date?" in (root / "two/next.txt").read_text(encoding="utf-8"),
            "next question retained",
        )
        advance_round(
            "two", "duplicate-ticket", report("one", firstcheck, secondcheck), False
        )
        advance_round(
            "two", "duplicate-text", report("two", firstcheck, secondcheck), False
        )
        a = dict(firstcheck, check="Challenge the edition")
        b = dict(secondcheck, changes=[], check="Challenge the date", open="")
        same_claim = dict(
            b, changes=[["s02", "amber", "Open a map", "Verify the time again"]]
        )
        advance_round("two", "near-repeat", report("two", a, same_claim), False)
        decision = dict(
            same_claim, verdicts={"1": ["repeat", "Repeats the same first action."]}
        )
        advance_round("two", "adjudicated", report("two", a, decision))
        need(
            state("adjudicated")["topics"]["2"]["quiet"] == 1
            and not state("adjudicated")["history"][-1]["reviews"][1]["changes"],
            "repeat is not a new action",
        )
        distinct = dict(
            same_claim,
            verdicts={
                "1": ["keep", "Checking again after a move requires another action."]
            },
        )
        advance_round("two", "distinct", report("two", a, distinct))
        need(
            state("distinct")["topics"]["2"]["quiet"] == 0,
            "similar wording with a real exception",
        )
        advance_round("two", "three", report("two", a, b))
        need(
            not (root / "three/next.txt").exists()
            and state("three")["topics"]["2"]["quiet"] == 1,
            "limit preserves incomplete work",
        )
        launch("continue", "--from", "three", "--resume", "--limit", "7")
        need(
            "Where to look?"
            not in (root / "continue/next.txt").read_text(encoding="utf-8"),
            "closed topic omitted",
        )
        advance_round(
            "continue",
            "four",
            report("continue", dict(b, check="Check another output")),
        )
        need(
            all(
                "What was requested?"
                not in (root / f"four/map-{k}.txt").read_text(encoding="utf-8")
                for k in "ab"
            ),
            "maps do not reveal agenda",
        )
        mapdata = dict(
            ticket=digest(state("four"))[:16],
            maps=[
                ["s01", "silver", "Which plan?", "Covered"],
                ["s02", "amber", "Which date?", "Check"],
            ],
            add=[],
            blocked="",
        )
        advance_round(
            "four", "extended", dict(mapdata, add=["Where could names change?"])
        )
        need(
            "Where could names change?"
            in (root / "extended/next.txt").read_text(encoding="utf-8"),
            "new branch",
        )
        advance_round("four", "five", mapdata)
        example = S.parent.parent / "assets/decisions.json"
        seal = paired.prepare(example, root / "pairs")["key_sha256"]

        def finish(dest):
            launch(dest, "--from", "five", "--trial", "pairs", "--seal", seal)

        finish("no-answers")
        need(not state("no-answers")["passed"], "incomplete trial is not a pass")
        answers = read("pairs/answers.json")
        for item in read("pairs/private/key.json")["keys"]:
            for side in ("before", "after"):
                answers[item["pair"][side]["token"]] = item["accept"][0]
        write("pairs/answers.json", answers)
        finish("six")
        need(
            state("six")["passed"] and not (root / "six/next.txt").exists(),
            "paired trial",
        )
        badstate = read("one/history.json")
        badstate["state"]["limit"] = 10
        write("one/history.json", badstate)
        advance_round(
            "one", "tampered-round", report("one", firstcheck, secondcheck), False
        )

        bad = read("accepted/next.json")
        bad["state"]["reviewed"] = []
        write("accepted/next.json", bad)
        call("prepare", "bad-checkpoint", "more.json", "--since", "accepted", ok=False)

        write("trial/log.jsonl", "")
        call("build", "trial", "draft.json", "tamper", ok=False)
        write("bad.json", '{"turns":')
        call("prepare", "corrupt", "bad.json", ok=False)
        need(not (root / "corrupt").exists(), "unreadable input")
        print(
            "OK — formats, privacy, evidence, actions, exceptions, cross-batch gaps, catalog, panel coverage, recovery, weekly comparisons, bounded rounds, conflicts and changed input"
        )


if __name__ == "__main__":
    os.umask(0o077)
    test()
