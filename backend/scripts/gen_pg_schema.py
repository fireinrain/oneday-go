#!/usr/bin/env python3
"""从 SQLite 基线生成 PostgreSQL 迁移集。

类型映射：REAL / FLOAT → DOUBLE PRECISION；其余（TEXT / INTEGER / VARCHAR(n)）原样保留。
生成后应由 CI 在真实 PostgreSQL 上建库校验。
"""

import pathlib
import re

ROOT = pathlib.Path(__file__).resolve().parents[1]
SRC = ROOT / "migrations"
DST = SRC / "postgres"


TABLE_RE = re.compile(r"CREATE TABLE (\w+) \((.*?)\);", re.S)


def fix_serial(m: re.Match) -> str:
    """单列整数主键在 SQLite 中隐含 rowid 自增，PostgreSQL 需要显式序列。"""
    name, body = m.group(1), m.group(2)
    pk = re.search(r"PRIMARY KEY \(([^)]*)\)", body)
    if pk:
        cols = [c.strip() for c in pk.group(1).split(",") if c.strip()]
        if len(cols) == 1:
            col = cols[0]
            body = re.sub(rf"^(\s+){re.escape(col)}(\s+)INTEGER\b", rf"\1{col}\2SERIAL", body, flags=re.M)
    return f"CREATE TABLE {name} ({body});"


def convert(sql: str) -> str:
    sql = re.sub(r"\bREAL\b", "DOUBLE PRECISION", sql)
    sql = re.sub(r"\bFLOAT\b", "DOUBLE PRECISION", sql)
    # SQLite 自增主键 → PostgreSQL 序列
    sql = re.sub(r"INTEGER PRIMARY KEY AUTOINCREMENT", "SERIAL PRIMARY KEY", sql, flags=re.I)
    sql = TABLE_RE.sub(fix_serial, sql)
    return sql


def main() -> None:
    DST.mkdir(exist_ok=True)
    for path in sorted(SRC.glob("*.sql")):
        out = DST / path.name
        text = convert(path.read_text(encoding="utf-8"))
        header = f"-- 由 scripts/gen_pg_schema.py 从 {path.name} 生成，请勿手工修改。\n"
        out.write_text(header + text, encoding="utf-8")
        print("generated", out)


if __name__ == "__main__":
    main()
