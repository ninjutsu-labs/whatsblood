#!/usr/bin/env python3
"""Writes pkg/wb_app/licenses.blood from the licence files, because Blood has no way to take a file into the program.

Usage: tools/release/licenses.py    RUNTIME: under a second
A new dependency: put its licence into assets/licenses, add a line to TEXTS, run this. Tests in pkg/wb_app notice when it was forgotten.
"""
import pathlib
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
TARGET = ROOT / "pkg/wb_app/licenses.blood"
# Name in the app, what it is for, file.
TEXTS = [
    ("Whatsblood", "The app itself: AGPL-3.0", "LICENSE"),
    ("WhatsApp protocol", "libs/wb_protocol: MPL-2.0", "libs/wb_protocol/LICENSE"),
    ("Our other libraries", "libs/wb_signal, libs/wb_qr, libs/wb_desktop, libs/wb_windows: MIT", "libs/wb_desktop/LICENSE"),
    ("Opus", "libs/wb_opus writes voice messages: MIT, with parts of libopus: BSD", "libs/wb_opus/LICENSE"),
    ("Blood", "The language, its window library and its database: MIT", "assets/licenses/blood.txt"),
    ("Parts of Blood", "What Blood contains of others", "assets/licenses/blood-parts.md"),
    ("Unicode", "Tables about letters in Blood, and the names of the emoji: Unicode License", "assets/licenses/unicode.txt"),
    ("wgpu-native", "The graphics library on Linux: MIT", "assets/licenses/wgpu-native.txt"),
    ("Parts of wgpu-native", "What that library contains of others, on Linux", "assets/licenses/wgpu-native-parts.txt"),
]


def main() -> int:
    out = [
        "/// The licences of everything in the program. Made by tools/release/licenses.py, do not change it here.",
        "namespace wb_app",
        "",
        "pub struct License {",
        "    pub name: str",
        "    pub about: str",
        "    /// The file the text was taken from.",
        "    pub file: str",
        "    pub text: str",
        "}",
        "",
        f"pub const LICENSES: [License; {len(TEXTS)}] = [",
    ]
    for name, about, file in TEXTS:
        text = (ROOT / file).read_text(encoding="utf-8")
        if '"##' in text or "\r" in text:
            print(f"NOT OK: {file} holds signs this tool cannot quote, fix: teach it", file=sys.stderr)
            return 1
        out.append(f'    License {{ name: "{name}", about: "{about}", file: "{file}", text: r##"{text}"## }}')
    out.append("]")
    TARGET.write_text("\n".join(out) + "\n", encoding="utf-8")
    print(f"OK: {TARGET.relative_to(ROOT)} holds {len(TEXTS)} texts, next: make check")
    return 0


if __name__ == "__main__":
    sys.exit(main())
