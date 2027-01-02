#!/usr/bin/env python3
"""Makes pkg/wb_app/emoji_list.blood: every emoji in the official order, with its name and the words to find it.

usage: tools/release/emoji_list.py
RUNTIME: about 5 s. Reads two files of Unicode from the network, which are under the Unicode License (assets/licenses/unicode.txt).
"""
import pathlib
import re
import sys
import urllib.request
import xml.etree.ElementTree

ROOT = pathlib.Path(__file__).resolve().parents[2]
TARGET = ROOT / "pkg/wb_app/emoji_list.blood"
LIST = "https://unicode.org/Public/emoji/15.1/emoji-test.txt"
WORDS = "https://raw.githubusercontent.com/unicode-org/cldr/release-44-1/common/annotations/en.xml"
# Newer ones are empty boxes on many computers.
NEWEST = 14.0
TONES = [chr(c) for c in range(0x1F3FB, 0x1F400)]
PICTURE = "\ufe0f"
NAMES = {
    "Smileys & Emotion": "Smileys", "People & Body": "People", "Animals & Nature": "Animals", "Food & Drink": "Food",
    "Travel & Places": "Places", "Activities": "Activities", "Objects": "Objects", "Symbols": "Signs", "Flags": "Flags",
}


def get(address: str) -> str:
    with urllib.request.urlopen(urllib.request.Request(address, headers={"User-Agent": "generic-client"}), timeout=30) as r:
        return r.read().decode("utf-8")


def toned(emoji: str, tone: str, places: int) -> str:
    """The same rule as in emoji_panel.blood: the tone comes after the first sign, for two people also after the last."""
    signs = [c for c in emoji]
    signs.insert(1, tone)
    if len(signs) > 2 and signs[2] == PICTURE:
        del signs[2]
    if places == 2:
        signs.append(tone)
    return "".join(signs)


def main() -> int:
    print("reading the list and the words")
    every: set[str] = set()
    groups: dict[str, list[tuple[str, str]]] = {}
    group = ""
    for line in get(LIST).splitlines():
        if line.startswith("# group: "):
            group = line[9:]
        m = re.match(r"([0-9A-F ]+?)\s*; fully-qualified\s*# \S+ E([0-9.]+) (.+)", line)
        if not m or group == "Component":
            continue
        emoji = "".join(chr(int(c, 16)) for c in m[1].split())
        every.add(emoji)
        if float(m[2]) <= NEWEST and not any(t in emoji for t in TONES):
            groups.setdefault(NAMES[group], []).append((emoji, m[3]))
    words: dict[str, str] = {}
    for a in xml.etree.ElementTree.fromstring(get(WORDS)).iter("annotation"):
        if a.get("type") != "tts" and a.text:
            words[a.get("cp", "").replace(PICTURE, "")] = a.text
    out = [
        "/// Every emoji in the official order, made by tools/release/emoji_list.py from files of Unicode, Inc., which are under",
        "/// the Unicode License (assets/licenses/unicode.txt). A line holds: the emoji, in how many places a skin tone goes in,",
        "/// and its name with more words to find it.",
        "namespace wb_app", "", f"pub const EMOJI_GROUPS: [(str, str); {len(groups)}] = [",
    ]
    count = 0
    for name, members in groups.items():
        out.append(f'    ("{name}", r##"')
        for emoji, title in members:
            places = next((p for p in (1, 2) if all(toned(emoji, t, p) in every for t in TONES)), 0)
            more = [w for w in dict.fromkeys(re.split(r"[ |]+", words.get(emoji.replace(PICTURE, ""), ""))) if w not in title.lower().split()]
            text = f"{emoji} {places} {title.lower()} {' '.join(more)}".strip()
            if '"##' in text:
                raise ValueError(f"a name ends the text: {text}")
            out.append(text)
            count += 1
        out.append('"##)')
    out.append("]")
    print(f"{count} emoji")
    new = TARGET.with_suffix(".tmp")
    new.write_text("\n".join(out) + "\n", encoding="utf-8")
    new.replace(TARGET)
    print(f"OK: {TARGET.relative_to(ROOT)} holds {count} emoji in {len(groups)} groups, {TARGET.stat().st_size // 1000} kB, next: make check")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError, AttributeError) as e:
        print(f"NOT OK: {e}, fix: the old file is unchanged; check the network, or teach this tool")
        sys.exit(1)
