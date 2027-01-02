#!/usr/bin/env python3
"""Counts the ticks in docs/features.md and writes how far we are into it, README.md and the web page.
Usage: tools/features.py [--check]     RUNTIME: under a second. --check changes nothing and fails when a number is old.

Windows, Linux, macOS: a tick counts 1, a yellow dot (opens in another program) a half. WhatsApp: what works with our test server counts 1,
what only reads a half. What is not planned, or has nothing to do with a column, does not count at all."""
import html
import re
import sys
from pathlib import Path

root = Path(__file__).resolve().parent.parent
worth = {"✅": 1, "🟡": 0.5, "🧪": 1, "🧪 reads": 0.5, "⬜": 0}
names = ["Windows", "Linux", "macOS", "Real WhatsApp"]

whole = (root / "docs/features.md").read_text(encoding="utf-8").split("<!-- /percent -->")[-1]
rows = [[c.strip() for c in line.strip().strip("|").split("|")] for line in whole.splitlines() if line.startswith("| ")]
rows = [r for r in rows if r[0]]
for r in rows:
    if len(r) != 5 or any(c not in worth and c not in ("❌", "–") for c in r[1:]):
        sys.exit(f"NOT OK: cannot read the line '{r[0]}', fix: four signs as in the legend of docs/features.md")

lines = ["| | | |", "|---|---|---:|"]
percent = []
for k, name in enumerate(names, 1):
    seen = [worth[r[k]] for r in rows if r[k] in worth]
    done = int(100 * sum(seen) / len(seen))
    percent.append(done)
    drops = done // 10
    more = " with our test server, **0 %** switched on" if k == 4 else ""
    lines.append(f"| **{name}** | {'🩸' * drops}{'▫️' * (10 - drops)} | **{done} %**{more} |")
text = "\n".join(lines)

# The web page: a bag for each column, and each feature with a letter for each column.
letter = {"✅": "f", "🟡": "h", "🧪": "f", "🧪 reads": "h", "⬜": "n", "❌": "x", "–": "o"}
page = ['<div class="rail" role="group" aria-label="Show the list for">']
for k, (name, p) in enumerate(zip(names, percent)):
    page.append(f'<button class="sack{"" if p else " dry"}" type="button" aria-pressed="{str(k == 0).lower()}" style="--p:{p}"><span class="glass"><span class="fill"></span><span class="tag"><b>{p}%</b>{name}</span></span></button>')
page += ["</div>", '<div class="panel">', '<p class="say" aria-live="polite">Works in the demo on Windows, with made-up chats.</p>', '<div class="groups">']
for part in re.split(r"^## ", whole, flags=re.M)[1:]:
    title = part.split("\n", 1)[0]
    page.append(f"<section><h3>{html.escape(title)} <span></span></h3><ul>")
    for line in part.splitlines():
        cells = [c.strip() for c in line.strip().strip("|").split("|")]
        if line.startswith("| ") and cells[0]:
            what = re.sub(r"_(.+?)_", r"<em>\1</em>", re.sub(r"\*\*(.+?)\*\*", r"<strong>\1</strong>", html.escape(cells[0], quote=False)))
            code = "".join(letter[c] for c in cells[1:])
            page.append(f'<li class="{code[0]}" data-s="{code}">{what}<span class="sr"></span></li>')
    page.append("</ul></section>")
page += ["</div>", "</div>"]

old = []
for name, text in (("README.md", text), ("docs/features.md", text), ("docs/index.html", "\n".join(page))):
    p = root / name
    was = p.read_text(encoding="utf-8")
    now, n = re.subn(r"(<!-- percent -->\n).*?(\n *<!-- /percent -->)", lambda m: m[1] + text + m[2], was, flags=re.S)
    if n != 1:
        sys.exit(f"NOT OK: {name} has {n} places for the numbers, fix: one pair of <!-- percent --> and <!-- /percent -->")
    if now != was:
        old.append(name)
        if "--check" not in sys.argv:
            p.write_text(now, encoding="utf-8")
if old and "--check" in sys.argv:
    sys.exit(f"NOT OK: old numbers in {', '.join(old)}, fix: tools/features.py")
print(f"OK: {len(rows)} features counted, next: commit" if old else f"OK: {len(rows)} features, the numbers are right, next: nothing")
