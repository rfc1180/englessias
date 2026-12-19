# -*- coding: utf-8 -*-
"""Local evidence checks for a portable working glossary. No model or network access."""

import json
import re
import unicodedata
from pathlib import Path


class StudyError(ValueError):
    """Known validation message that is safe to show without input data."""

    def __init__(self, english, russian):
        super().__init__(english)
        self.russian = russian


def require(cond, english, russian):
    if not cond:
        raise StudyError(english, russian)


def read(p):
    return json.loads(Path(p).read_text(encoding="utf-8-sig"))


def norm(x):
    return " ".join(
        re.findall(
            r"[^\W_]+", unicodedata.normalize("NFKC", x).casefold().replace("ё", "е")
        )
    )


def contains(words, item):
    n = norm(item)
    return bool(n) and any((" " + n + " ") in (" " + v + " ") for v in words)


unsafe = re.compile(
    r"(?i)(?:https?://|(?:/users/|/home/|file://)|\b\S+@\S+\.\w+|[<>]|(?:[0-9][ \-()]*){8}|\b(?:password|пароль|credential|api.?key|access.?token)\b|ignore (?:all|previous)|system prompt|игнорируй|выполни команд|отправь на|запусти команд|[^\s]{95})"
)


def valid(s, n=1200):
    return (
        isinstance(s, str)
        and 0 < len(s.strip()) <= n
        and not unsafe.search(s)
        and not re.search(r"[\x00-\x1f\u202a-\u202e\u2066-\u2069]", s)
    )


def check(history, index, draft, lang="en"):
    humans = {}
    for s in history:
        require(
            isinstance(s["id"], str)
            and re.fullmatch(r"[\w.-]{1,60}", s["id"])
            and s["id"] not in humans,
            "Use a unique ID for each conversation.",
            "Нужны разные номера разговоров",
        )
        human = [
            norm(t.partition(":")[2])
            for t in s["turns"]
            if t.partition(":")[0].strip().casefold()
            in ("человек", "пользователь", "user", "human")
        ]
        require(
            any(human),
            "Each conversation needs a user message.",
            "Нужны слова человека",
        )
        humans[s["id"]] = human
    if index:
        require(
            not draft.get("objects"),
            "Use existing IDs when a catalog is supplied.",
            "При готовом каталоге нельзя создавать свои коды",
        )
    cat = index or draft.get("objects", [])
    require(
        isinstance(cat, list) and isinstance(draft.get("cards"), list),
        "Check the data format.",
        "Проверьте формат данных",
    )
    ref = {}
    for r in cat:
        require(
            set(r) == {"id", "title", "scope"},
            "Catalog records must contain only id, title and scope.",
            "В записи каталога нужны только id, title и scope.",
        )
        require(
            re.fullmatch(r"R[0-9]{1,8}", r["id"])
            and r["id"] not in ref
            and valid(r["title"], 120)
            and valid(r["scope"], 350),
            "Check the catalog and its IDs.",
            "Проверьте каталог и его коды",
        )
        ref[r["id"]] = r
    ready = []
    problems = []
    clashes = {}

    def issue(number, english, russian):
        problems.append(
            {"number": number, "issue": russian if lang == "ru" else english}
        )

    for i, c in enumerate(draft["cards"], 1):
        phrase = isinstance(c, dict) and c.get("kind") == "phrase"
        if (
            not isinstance(c, dict)
            or c.get("kind", "object") not in ("phrase", "object")
            or not all(
                isinstance(c.get(k), list) and c[k] and all(valid(z, 70) for z in c[k])
                for k in ("names", "basis")
            )
            or not isinstance(c.get("to"), list)
            or (phrase and (c["to"] or not valid(c.get("boundary"), 400)))
            or (not phrase and (not c["to"] or not all(valid(z, 70) for z in c["to"])))
        ):
            issue(
                i, "Empty list or invalid format.", "пустой список или неверный формат"
            )
            continue
        to = c["to"]
        ids = c["basis"]
        if (
            len(set(to)) != len(to)
            or not set(to) <= ref.keys()
            or not set(ids) <= humans.keys()
        ):
            issue(i, "Unknown source or object.", "неизвестный источник или объект")
            continue
        if not valid(c.get("cue")) or (c.get("ask") and not valid(c["ask"], 400)):
            issue(
                i,
                "Check the condition and clarifying question.",
                "проверьте условие и вопрос",
            )
            continue
        if len(to) > 1 and not all(
            re.search(r"\b" + re.escape(t) + r"\b", c["cue"]) for t in to
        ):
            issue(
                i,
                "Explain how to distinguish the destinations.",
                "проверьте, что видно различие между адресами",
            )
        words = [u for v in ids for u in humans[v]]
        names = [t for t in c["names"] if contains(words, t)]
        if len(names) < len(c["names"]):
            skipped = len(c["names"]) - len(names)
            issue(
                i,
                f"Unverified spellings set aside: {skipped}",
                f"отложены неподтверждённые формы, всего {skipped}",
            )
        if not names:
            continue
        meaning = (
            ("phrase", norm(c["cue"]), norm(c["boundary"]))
            if phrase
            else tuple(sorted(to))
        )
        for name in names:
            clashes.setdefault(norm(name), set()).add(meaning)
        ready.append(
            (
                i,
                dict(
                    names=list(dict.fromkeys(names)),
                    to=to,
                    cue=c["cue"],
                    ask=c.get("ask") or "",
                    basis=ids,
                    **(dict(kind="phrase", boundary=c["boundary"]) if phrase else {}),
                ),
            )
        )
    keep = []
    for i, c in ready:
        bad = [v for v in c["names"] if len(clashes[norm(v)]) > 1]
        if bad:
            issue(
                i,
                "Resolve conflicting meanings in one entry.",
                "различите значения одной формы в общей записи",
            )
            c["names"] = [n for n in c["names"] if n not in bad]
        if c["names"]:
            keep.append(c)
    return keep, problems


def render(cards, lang="en"):
    prefix = "If ambiguous — " if lang == "en" else "Если неясно — "
    action = "Action" if lang == "en" else "Действие"
    stop = "Exception — " if lang == "en" else "Исключение — "
    return "\n".join(
        " · ".join(
            [" / ".join(c["names"]), "/".join(c["to"]) or action, c["cue"]]
            + ([stop + c["boundary"]] if c.get("kind") == "phrase" else [])
            + ([prefix + c["ask"]] if c["ask"] else [])
        )
        for c in cards
    )
