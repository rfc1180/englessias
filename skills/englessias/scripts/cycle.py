"""Local comparison with an explicitly selected previous review. No scheduler."""

import hashlib
import json
from collections import defaultdict

from guide import norm, require


def digest(value):
    data = json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))
    return hashlib.sha256(data.encode("utf-8")).hexdigest()


def initial():
    return dict(version=1, reviewed=[], reserved=[], catalog={}, forms={}, groups=[])


def sealed(state):
    return {"state": state, "digest": digest(state)}


def unpack(value):
    state = value["state"]
    require(
        state.get("version") == 1
        and set(state) in (set(initial()), set(initial()) - {"groups"})
        and value.get("digest") == digest(state),
        "The previous review changed. Use a verified copy.",
        "Предыдущая проверка изменилась. Используйте проверенную копию.",
    )
    return {**initial(), **state}


def inventory(idx, previous):
    current = {o["id"]: digest(o) for o in idx}
    before = previous["catalog"]
    touched = [o for o in idx if before.get(o["id"]) != current[o["id"]]]
    missing = sorted(set(before) - set(current)) if idx else []
    return touched, missing


def cycle_summary(stats, changes, missing, ru):
    same = stats.get("unchanged", 0)
    new = stats.get("discovery", 0)
    hidden = stats.get("reserved_before", 0) + stats.get("reserved", 0)
    omitted = sum(
        stats.get(key, 0) for key in ("excluded", "review_privacy", "duplicate")
    )
    if ru:
        intro = (
            "# Проверка изменений\n\n"
            f"Новых или изменённых разговоров — {new}. Уже проверено — {same}. "
            f"Оставлено для контрольных задач — {hidden}. Исключено и удалено повторов — {omitted}. "
            f"Новых или изменённых материалов — {len(changes)}."
        )
        absent = "Нет в текущем указателе. Проверьте вручную, старые связи сохранены."
    else:
        intro = (
            "# Review changes\n\n"
            f"New or changed conversations — {new}. Already reviewed — {same}. "
            f"Withheld — {hidden}. Exclusions and duplicates — {omitted}. "
            f"New or changed resources — {len(changes)}."
        )
        absent = "Absent from this index. Review manually. Earlier links are preserved."
    return (
        intro + ("\n\n" + absent + " " + ", ".join(missing) if missing else "") + "\n"
    )


def advance(state, idx, cards, objects):
    """Carry forward coverage, never activate vocabulary. Compare each literal separately."""
    updated = {
        **state,
        "catalog": dict(state["catalog"]),
        "forms": dict(state["forms"]),
    }
    updated["catalog"].update({o["id"]: digest(o) for o in idx})
    titles = {o["id"]: o["title"] for o in objects}
    groups = {tuple(g) for g in state["groups"]}
    found = defaultdict(set)
    for c in cards:
        destinations = sorted((r, titles[r]) if idx else titles[r] for r in c["to"])
        signature = digest(
            [destinations, c["cue"], c.get("ask", ""), c.get("boundary", "")]
        )
        group = tuple(sorted({digest(norm(s)) for s in c["names"]}))
        if len(group) > 1:
            groups.add(group)
        for name in c["names"]:
            found[norm(name)].add(signature)
    changes = dict(new=[], compare=[], same=[])
    for form, values in sorted(found.items()):
        key = digest(form)
        earlier = state["forms"].get(key)
        current = sorted(values)
        status = (
            "new" if earlier is None else "same" if current == earlier else "compare"
        )
        changes[status].append(form)
        updated["forms"][key] = current
    # Surface related spellings without copying names from any earlier transcript.
    updated["groups"] = sorted(map(list, groups))
    now = {digest(x) for x in found}
    check = {digest(x): x for x in changes["compare"]}
    related = defaultdict(set)
    for group in state["groups"]:
        missing = set(group) - now
        if missing:
            for key in group:
                if key in check:
                    related[check[key]].update(missing)
    changes["related"] = {x: len(others) for x, others in sorted(related.items())}
    return sealed(updated), changes


def update_note(changes, ru):
    labels = (
        ("Новые формы", "Сверить с предыдущим значением", "Без изменений")
        if ru
        else ("New forms", "Compare with the earlier meaning", "Unchanged")
    )
    note = (
        "# Изменения для проверки\n\nНичего не установлено. Сравните основания, период и ближайшее исключение. "
        "Даже другая формулировка пояснения может потребовать сверки. Сохраните прежние условия для старых задач."
        if ru
        else "# Changes to review\n\nNothing was installed. Check evidence, dates and the nearest exception. "
        "Even rephrasing an explanation can trigger comparison. Preserve earlier rules for historical tasks."
    )
    for k, label in zip(("new", "compare", "same"), labels):
        forms = changes[k]
        note += f"\n\n## {label} ({len(forms)})"
        if forms and k != "same":
            note += "\n\n" + "\n".join("- " + v for v in forms)
    if changes["related"]:
        note += (
            "\n\n## Какие ещё варианты сверить\n\nРядом с этими словами в прежних записях были другие написания. В новом разборе они не встретились. Посмотрите их в общей памятке и проверьте старые и новые значения. Числа по строкам могут пересекаться.\n"
            if ru
            else "\n\n## Related spellings to check\n\nEarlier entries included other forms missing from this batch. Check all of them in the full reference and test both old and new uses. Counts can overlap.\n"
        )
        note += "".join(
            f"\n- {word} — {count}" for word, count in changes["related"].items()
        )
    return note + "\n"


def area_note(report, hist, gaps, cards, ledger, ru):
    """A review queue, not an estimate of recall or a list of required entries."""
    labels = defaultdict(set)
    for reader in report["readers"]:
        for packet in reader["packets"]:
            for sid, row in packet.get("examined", {}).items():
                labels[sid].add(
                    row[0].replace("|", " ").replace("[", "(").replace("]", ")")
                )
    named, actions = set(), set()
    linked = set()
    for card in cards:
        (named if card["to"] else actions).update(card["basis"])
        linked.update(card["to"])
    corrections = set(gaps["corrections"])
    assigned = {rid for part in ledger["batches"] for rid in part.get("resources", [])}
    empty = assigned - linked
    if ru:
        lines = [
            "# Какие направления стоит перепроверить",
            "Только этот разбор. Проверьте сначала поправки и темы без примеров в черновике. Названия тем предложили читатели. Сверьте их со своим списком работ и добавьте пропущенные направления. Пустая строка может быть обоснованной.",
            "Материалы из задания без связи в черновике — ",
            "| Беседа | Направления | Возможная поправка | Куда смотреть | Что делать |",
        ]
    else:
        lines = [
            "# Areas to revisit",
            "This batch only. Start with possible corrections and areas without draft examples. Readers supplied the labels. Check them against your actual work and add missing areas. An empty row may be justified.",
            "Assigned resources without a draft link — ",
            "| Conversation | Areas | Possible correction | Where to look | What to do |",
        ]
    lines[2] += ", ".join(sorted(empty)) or "0"
    table = [lines.pop(), "|---|---|---|---|---|"]
    ids = [s["id"] for s in hist]
    for sid in sorted(
        ids, key=lambda s: (s in named or s in actions, s not in corrections)
    ):
        row = [sid, " / ".join(sorted(labels[sid])) or "—"]
        row.extend(
            "✓" if sid in bucket else "—" for bucket in (corrections, named, actions)
        )
        table.append("| " + " | ".join(row) + " |")
    note = (
        "Галочка в последних двух столбцах означает, что на беседу ссылается хотя бы одна запись о материале или способе работы. Она не подтверждает полноту."
        if ru
        else "A check in the last two columns means a draft lookup or action cites this conversation. It does not establish completeness."
    )
    return "\n\n".join(lines + ["\n".join(table), note]) + "\n"
