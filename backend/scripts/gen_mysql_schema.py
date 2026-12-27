#!/usr/bin/env python3
"""从 SQLite 基线生成 MySQL 迁移集。

差异处理：
- 标识符加反引号（`rank`/`status`/`date` 等是 MySQL 保留字或易冲突）；
- REAL / FLOAT → DOUBLE；无长度 VARCHAR → VARCHAR(191)；
- TEXT 若属于主键/唯一键/索引或带 DEFAULT → VARCHAR(191)（MySQL 不能索引 TEXT）；
- 单列整数主键 → AUTO_INCREMENT；行内 `INTEGER PRIMARY KEY AUTOINCREMENT` 同样处理。
"""

import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[1]
SRC = ROOT / "migrations"
DST = SRC / "mysql"


def q(name: str) -> str:
    return "`" + name.replace("`", "``") + "`"


def split_items(body: str) -> list[str]:
    """按顶层逗号拆分（忽略括号与单引号内的逗号）。"""
    items, buf, depth, in_str = [], [], 0, False
    for ch in body:
        if in_str:
            buf.append(ch)
            if ch == "'":
                in_str = False
            continue
        if ch == "'":
            in_str = True
        elif ch == "(":
            depth += 1
        elif ch == ")":
            depth -= 1
        if ch == "," and depth == 0:
            items.append("".join(buf))
            buf = []
        else:
            buf.append(ch)
    if "".join(buf).strip():
        items.append("".join(buf))
    return items


COL_RE = re.compile(r"^([A-Za-z_]\w*)\s+([A-Z]+(?:\(\d+\))?)(.*)$", re.S)


def table_items(body: str) -> list[str]:
    return [it.strip() for it in split_items(body) if it.strip()]


def key_columns(sql: str) -> dict[str, set[str]]:
    keys: dict[str, set[str]] = {}
    for name, body in re.findall(r"CREATE TABLE (?:IF NOT EXISTS )?(\w+) \((.*?)\);", sql, re.S):
        ks = keys.setdefault(name, set())
        for item in table_items(body):
            for m in re.finditer(r"(?:PRIMARY KEY|UNIQUE)\s*\(([^)]*)\)", item):
                for c in m.group(1).split(","):
                    if c.strip():
                        ks.add(c.strip().strip('"'))
            cm = COL_RE.match(item)
            if cm and re.search(r"\b(PRIMARY KEY|UNIQUE)\b", cm.group(3), re.I):
                ks.add(cm.group(1))
    for m in re.finditer(r"CREATE (?:UNIQUE )?INDEX \w+ ON (\w+) \(([^)]*)\)", sql):
        ks = keys.setdefault(m.group(1), set())
        for c in m.group(2).split(","):
            if c.strip():
                ks.add(c.strip().strip('"'))
    return keys


def single_int_pk(items: list[str]) -> str | None:
    for item in items:
        m = re.match(r"PRIMARY KEY \(([^)]*)\)", item, re.I)
        if not m:
            continue
        cols = [c.strip().strip('"') for c in m.group(1).split(",") if c.strip()]
        if len(cols) != 1:
            return None
        col = cols[0]
        for it in items:
            cm = COL_RE.match(it)
            if cm and cm.group(1) == col and cm.group(2).startswith("INTEGER"):
                return col
        return None
    return None


def quote_constraint(item: str) -> str:
    def quote_cols(m):
        cols = [c.strip().strip('"') for c in m.group(1).split(",") if c.strip()]
        return "(" + ", ".join(q(c) for c in cols) + ")"
    item = re.sub(r"\(([^)]*)\)", quote_cols, item)
    return re.sub(r"\b(CONSTRAINT|INDEX)\s+([A-Za-z_]\w*)",
                  lambda m: m.group(1) + " " + q(m.group(2)), item, flags=re.I)


def strip_comments(item: str) -> tuple[str, list[str]]:
    keep, comments = [], []
    for line in item.splitlines():
        if line.strip().startswith("--"):
            comments.append(line.strip())
        else:
            keep.append(line)
    return "\n".join(keep).strip(), comments


def convert_table(name: str, body: str, keys: set[str], if_not_exists: str = "") -> str:
    items = table_items(body)
    auto_col = single_int_pk(items)
    out: list[str] = []
    pending: list[str] = []

    def push(entry: str) -> None:
        if pending:
            entry = " ".join(pending) + " " + entry
            pending.clear()
        out.append(entry)

    def add_comments(comments: list[str]) -> None:
        # 注释不写入生成 SQL：逗号与行注释的位置很容易互相吞掉。
        _ = comments

    for raw_item in items:
        item, comments = strip_comments(raw_item)
        if not item:
            add_comments(comments)
            continue

        if re.match(r"^(PRIMARY KEY|UNIQUE|CONSTRAINT|FOREIGN KEY)\b", item, re.I):
            push("    " + quote_constraint(item))
            add_comments(comments)
            continue

        if re.match(r"^\w+\s+INTEGER PRIMARY KEY AUTOINCREMENT$", item, re.I):
            col = item.split()[0]
            push(f"    {q(col)} INT AUTO_INCREMENT PRIMARY KEY")
            add_comments(comments)
            continue

        m = COL_RE.match(item)
        if not m:
            push("    " + item)
            add_comments(comments)
            continue

        col, typ, rest = m.group(1), m.group(2), m.group(3)
        base = typ.split("(")[0]
        if base in ("REAL", "FLOAT"):
            typ = "DOUBLE"
        elif base == "VARCHAR" and "(" not in typ:
            typ = "VARCHAR(191)"
        elif base == "TEXT" and (col in keys or "DEFAULT" in rest.upper()):
            typ = "VARCHAR(191)"
        if base == "INTEGER" and col == auto_col and "AUTO_INCREMENT" not in rest.upper():
            typ = "INT"
            rest = " NOT NULL AUTO_INCREMENT" + rest.replace(" NOT NULL", "", 1)
        push(f"    {q(col)} {typ}{rest}".rstrip())
        add_comments(comments)

    return f"CREATE TABLE {if_not_exists}{q(name)} (\n" + ",\n".join(out) + "\n);"


def convert(sql: str) -> str:
    keys = key_columns(sql)
    result, pos = [], 0
    for m in re.finditer(r"CREATE TABLE (IF NOT EXISTS )?(\w+) \((.*?)\);", sql, re.S):
        result.append(sql[pos:m.start()])
        name = m.group(2)
        result.append(convert_table(name, m.group(3), keys.get(name, set()), m.group(1) or ""))
        pos = m.end()
    result.append(sql[pos:])
    text = "".join(result)

    text = re.sub(r'"([A-Za-z_]\w*)"', lambda m: q(m.group(1)), text)

    def idx(m):
        kind, name, table, cols = m.group(1) or "", m.group(2), m.group(3), m.group(4)
        cols = ", ".join(q(c.strip().strip('"')) for c in cols.split(",") if c.strip())
        return f"CREATE {kind}INDEX {q(name)} ON {q(table)} ({cols})"
    return re.sub(r"CREATE (UNIQUE )?INDEX (\w+) ON (\w+) \(([^)]*)\)", idx, text)


def main() -> None:
    DST.mkdir(exist_ok=True)
    for path in sorted(SRC.glob("*.sql")):
        text = convert(path.read_text(encoding="utf-8"))
        header = f"-- 由 scripts/gen_mysql_schema.py 从 {path.name} 生成，请勿手工修改。\n"
        (DST / path.name).write_text(header + text, encoding="utf-8")
        print("generated", DST / path.name)


if __name__ == "__main__":
    main()
