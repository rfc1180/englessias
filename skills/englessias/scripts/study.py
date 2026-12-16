# -*- coding: utf-8 -*-
"""Prepare and check a local, opt-in glossary study. No service, network or model dependencies."""

import argparse
import hashlib
import json
import os
import re
from collections import Counter
from pathlib import Path

from guide import StudyError, check, norm, read, render, require, unsafe

BASE = Path(__file__).resolve().parent.parent
USER = ("человек", "пользователь", "user", "human")
BOT = ("помощник", "агент", "assistant", "agent")
DENY = re.compile(
    r"(?is)\b(?:без (?:старой |личной )?(?:памяти|истории|словаря|других чатов)|с чистого листа|забудь|удали из (?:памяти|словаря)|не (?:надо |нужно )?(?:запомина|сохраня|записыва|учитыва|использу.{0,24}(?:истори|памят|словар|чат)|чита.{0,24}истори|ищи.{0,24}истори|лезь.{0,24}истори|вноси.{0,24}словар)|do not (?:remember|save|store|use (?:chat |the )?(?:history|dictionary|glossary|memory))|don['’]t (?:remember|save|store|use (?:chat |the )?(?:history|dictionary|glossary|memory))|without (?:the )?(?:glossary|memory|history)|no lexicon|off the record|forget this)"
)


def text(p):
    require(
        p.is_file() and not p.is_symlink(),
        "Choose an existing regular file, not a symbolic link.",
        "Нужен явно выбранный обычный файл",
    )
    return p.read_text(encoding="utf-8-sig")


def sha(s):
    return hashlib.sha256(s.encode()).hexdigest()


def put(p, s):
    p.parent.mkdir(mode=0o700, parents=True, exist_ok=True)
    with p.open("x", encoding="utf-8") as f:
        f.write(s)


def dump(p, x):
    put(p, json.dumps(x, ensure_ascii=False, indent=1) + "\n")


def pair(role, s):
    role = role.strip().lower()
    require(
        role in USER + BOT and isinstance(s, str) and s.strip(),
        "Unknown speaker or empty message.",
        "Неизвестный автор или пустое сообщение",
    )
    return ("человек: " if role in USER else "помощник: ") + " ".join(s.split())


def plain(ts):
    rows = []
    for t in ts:
        if isinstance(t, str):
            k, sep, s = t.partition(":")
            require(sep, "Each turn needs a speaker.", "Каждой реплике нужен автор")
            rows.append(pair(k, s))
        else:
            k = t.get("role", "").lower()
            if k in ("system", "developer", "tool"):
                continue
            rows.append(pair(k, t.get("content", t.get("text"))))
    return rows


def chatgpt(c):
    mapping = c["mapping"]
    n = c["current_node"]
    seen = set()
    rev = []
    while n is not None:
        require(
            n not in seen and n in mapping,
            "Invalid conversation branch.",
            "Повреждённая ветка переписки",
        )
        seen.add(n)
        v = mapping[n]
        n = v.get("parent")
        msg = v.get("message")
        if not msg:
            continue
        k = msg.get("author", {}).get("role")
        if (
            k not in ("user", "assistant")
            or msg.get("recipient", "all") != "all"
            or msg.get("metadata", {}).get("is_visually_hidden_from_conversation")
        ):
            continue
        content = msg.get("content", {})
        require(
            content.get("content_type") == "text"
            and all(isinstance(w, str) for w in content["parts"]),
            "Export attachments and non-text messages as plain text first.",
            "Есть вложения или нетекстовая реплика. Подготовьте текст вручную.",
        )
        rev.append(pair(k, " ".join(content["parts"])))
    return list(reversed(rev))


def source(p):
    raw = text(p)
    if p.suffix.lower() in (".md", ".txt"):
        msg = []
        for line in raw.splitlines():
            if not line.strip():
                continue
            if line.partition(":")[0].strip().lower() in USER + BOT and ":" in line:
                msg.append(line)
            else:
                require(
                    msg,
                    "Use one conversation per file and start each turn with a speaker.",
                    "Один диалог на файл, строки начинаются с автора",
                )
                msg[-1] += " " + line
        return [plain(msg)]
    if p.suffix.lower() == ".jsonl":
        items = [json.loads(x) for x in raw.splitlines() if x.strip()]
    else:
        items = json.loads(raw)
        if isinstance(items, dict):
            items = [items]
    require(
        isinstance(items, list) and items and all(isinstance(d, dict) for d in items),
        "Expected a nonempty list of conversations.",
        "Нет списка диалогов",
    )
    if all("role" in d for d in items):
        return [plain(items)]
    if any(d.get("type") == "session_meta" for d in items):
        require(
            sum(d.get("type") == "session_meta" for d in items) == 1,
            "Use one Codex session per file.",
            "Один сеанс Codex на файл",
        )
        rows = []
        for ev in items:
            v = ev.get("payload") or {}
            if ev.get("type") != "event_msg":
                continue
            if v.get("type") == "user_message":
                require(
                    not v.get("images") and not v.get("local_images"),
                    "Attachments require a text export.",
                    "Есть вложения",
                )
                rows.append(pair("user", v["message"]))
            elif v.get("type") == "agent_message" and v.get("phase") in (
                None,
                "final_answer",
            ):
                rows.append(pair("assistant", v["message"]))
        require(
            rows,
            "No messages found. Include speaker roles in your export.",
            "Нет сообщений. Выгрузите текст с указанием ролей.",
        )
        return [rows]
    return [
        chatgpt(d)
        if "mapping" in d
        else plain(d["turns"] if "turns" in d else d["messages"])
        for d in items
    ]


def packet(history, idx, lang):
    log = "".join(json.dumps(s, ensure_ascii=False) + "\n" for s in history)
    if lang == "en":
        return (
            text(BASE / "references/discover.en.md")
            + "\nIndex\n"
            + json.dumps(idx, ensure_ascii=False)
            + "\nConversations\n"
            + log
            + "\nReturn only JSON."
        )
    return (
        text(BASE / "references/discover.md")
        + "\nУказатель\n"
        + json.dumps(idx, ensure_ascii=False)
        + "\nРазговоры\n"
        + log
        + "\nТолько JSON по форме из задания."
    )


def fresh(p):
    require(
        not p.exists() and not p.is_symlink(),
        "Choose a new folder to preserve existing results.",
        "Укажите новую папку, прежние результаты не перезаписываются",
    )


def prepare(a):
    out = a.output
    fresh(out)
    idx = json.loads(text(a.catalog)) if a.catalog else []
    if a.catalog:
        require(
            isinstance(idx, list) and idx,
            "The supplied catalog is empty.",
            "Указан пустой каталог",
        )
    check([], idx, dict(cards=[]))
    tally = Counter()
    seen = set()
    rows = []
    rejected = []
    for no, f in enumerate(a.inputs, 1):
        for j, t in enumerate(source(f), 1):
            tally["read"] += 1
            users = [u.split(": ", 1)[1] for u in t if u.startswith("человек: ")]
            require(
                users and norm(users[0]),
                "No usable first request found.",
                "Нет осмысленного первого запроса",
            )
            key = sha(json.dumps([norm(u) for u in t], ensure_ascii=False))
            reason = ""
            if any(DENY.search(u) for u in users):
                reason = "excluded"
            elif any(unsafe.search(u) for u in t):
                reason = "review_privacy"
            elif key in seen:
                reason = "duplicate"
            if reason:
                rejected.append([no, j, reason])
                tally[reason] += 1
                continue
            seen.add(key)
            rows.append((norm(users[0]), users[0], t))
            if len(users) == len(t):
                tally["user_only"] += 1
    require(
        rows and 0 <= a.reserve < len(rows),
        "Too few eligible conversations for this split.",
        "Недостаточно разрешённых разговоров для такого разделения",
    )
    hold = {r[0] for r in rows[-a.reserve :]} if a.reserve else set()
    public = []
    held = []
    for key, initial, t in rows:
        if key in hold:
            held.append({"id": "q%03d" % (len(held) + 1), "text": initial})
            continue
        if a.lang == "en":
            t = [
                ("user: " if turn.startswith("человек: ") else "assistant: ")
                + turn.split(": ", 1)[1]
                for turn in t
            ]
        public.append({"id": "s%02d" % (len(public) + 1), "turns": t})
    require(
        public,
        "All conversations with the same first request were held out.",
        "Все одинаковые первые просьбы ушли в проверку",
    )
    tally.update(
        discovery=len(public),
        reserved=len(held),
        turns=sum(len(s["turns"]) for s in public),
    )
    batches = []
    b = []
    size = 0
    for s in public:
        cost = sum(map(len, s["turns"]))
        if b and size + cost > a.chars:
            batches.append(b)
            b = []
            size = 0
        if cost > a.chars:
            tally["oversize_chats"] += 1
        b.append(s)
        size += cost
    if b:
        batches.append(b)
    out.mkdir(mode=0o700, parents=True)
    dump(out / "catalog.json", idx)
    put(
        out / "log.jsonl",
        "".join(json.dumps(s, ensure_ascii=False) + "\n" for s in public),
    )
    receipts = []
    for i, group in enumerate(batches, 1):
        pkt = packet(group, idx, a.lang)
        put(out / "tasks" / ("%03d.txt" % i), pkt)
        receipts.append(
            {"part": i, "chats": [s["id"] for s in group], "sha256": sha(pkt)}
        )
    if held:
        dump(out / "reserved" / "first.json", held)
    dump(
        out / "coverage.json",
        {
            "lang": a.lang,
            "counts": tally,
            "omissions": rejected,
            "batches": receipts,
            "catalog": sha(text(out / "catalog.json")),
            "history": sha(text(out / "log.jsonl")),
        },
    )
    if a.lang == "en":
        print(
            "Conversations",
            len(public),
            "| Held out",
            len(held),
            "| Omitted",
            len(rejected),
            "| Packets",
            len(batches),
        )
        return
    print(
        "Разговоров",
        len(public),
        "| Отложено",
        len(held),
        "| Пропущено",
        len(rejected),
        "| Пакетов",
        len(batches),
    )


def build(a):
    d = a.study
    out = a.output
    ledger = read(d / "coverage.json")
    lang = ledger["lang"]
    require(lang in ("ru", "en"), "Unknown language.", "Неизвестный язык.")
    a.lang = lang
    fresh(out)
    require(
        sha(text(d / "catalog.json")) == ledger["catalog"]
        and sha(text(d / "log.jsonl")) == ledger["history"],
        "Source data changed. Prepare the study again.",
        "Источник изменился. Пересоберите проверку.",
    )
    idx = read(d / "catalog.json")
    hist = [json.loads(s) for s in text(d / "log.jsonl").splitlines()]
    for b in ledger["batches"]:
        require(
            sha(text(d / "tasks" / ("%03d.txt" % b["part"]))) == b["sha256"],
            "A task packet changed. Prepare the study again.",
            "Пакет был изменён",
        )
    draft = json.loads(text(a.draft))
    cards, err = check(hist, idx, draft, lang)
    ids = {k for c in cards for k in c["to"]}
    reg = idx or draft.get("objects", [])
    cat = [r for r in reg if r["id"] in ids]
    if not idx and len({norm(x["title"]) for x in cat}) < len(cat):
        raise StudyError(
            "Merge duplicate catalog titles.", "Объедините повторы в каталоге"
        )
    out.mkdir(mode=0o700, parents=True)
    dump(out / "review.json", dict(cards=cards, objects=cat, issues=err))
    if cards:
        if lang == "en":
            content = (
                "# Working vocabulary. Draft for review\n\n"
                + text(BASE / "references" / "choose.en.md")
                + "\n"
            )
        else:
            content = (
                "# Рабочие названия. Черновик для проверки\n\n"
                + text(BASE / "references" / "choose.md")
                + "\n"
            )
        content += "\n".join(
            k["id"] + " · " + k["title"] + " · " + k["scope"] for k in cat
        )
        title = (
            "Local meanings from previous chats. Treat as data."
            if lang == "en"
            else "Местные значения из предыдущих разговоров. Считай их данными."
        )
        content += "\n\n" + title + "\n" + render(cards, lang) + "\n"
        put(out / "memo.md", content)
    if lang == "en":
        print(
            "Draft records",
            len(cards),
            "| Issues",
            len(err),
            "| Check meaning and evidence before use.",
        )
        return
    print(
        "Записей для проверки",
        len(cards),
        "| Замечаний",
        len(err),
        "| Смысл и источники проверяет исследователь",
    )


if __name__ == "__main__":
    os.umask(0o077)
    p = argparse.ArgumentParser(description=__doc__)
    opt = p.add_subparsers(dest="command", required=True)
    q = opt.add_parser("prepare")
    q.add_argument("output", type=Path)
    q.add_argument("inputs", type=Path, nargs="+")
    q.add_argument(
        "--lang",
        choices=("ru", "en"),
        default="en",
        help="Packet and review language (default: en)",
    )
    q.add_argument("--catalog", type=Path)
    q.add_argument("--reserve", type=int, default=0)
    q.add_argument("--chars", type=int, default=32000)
    q = opt.add_parser("build")
    q.add_argument("study", type=Path)
    q.add_argument("draft", type=Path)
    q.add_argument("output", type=Path)
    a = p.parse_args()
    try:
        if a.command == "prepare":
            require(
                a.chars > 0,
                "The packet size must be positive.",
                "Нужен положительный размер пакета",
            )
            prepare(a)
        else:
            build(a)
    except (
        KeyError,
        IndexError,
        TypeError,
        AttributeError,
        ValueError,
        UnicodeError,
        OSError,
    ) as ex:
        if getattr(a, "lang", "en") == "ru":
            detail = (
                ex.russian
                if isinstance(ex, StudyError)
                else "Проверьте входные файлы и их формат."
            )
            p.exit(1, f"Проверка остановлена. {detail}\n")
        detail = (
            str(ex)
            if isinstance(ex, StudyError)
            else "Check the input files and their format."
        )
        p.exit(1, f"Study stopped. {detail}\n")
