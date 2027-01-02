#!/usr/bin/env python3
"""Makes pkg/wb_app/flag_list.blood: one small picture with every flag, for computers whose emoji have none (Windows).

usage: tools/release/flags.py FOLDER     (an empty folder for the downloads; they stay there for the next time)
RUNTIME: about 40 s the first time. Needs ffmpeg. The flags are from google/region-flags, which are in the public domain.
"""
import base64
import concurrent.futures
import pathlib
import re
import subprocess
import sys
import urllib.error
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
TARGET = ROOT / "pkg/wb_app/flag_list.blood"
LIST = ROOT / "pkg/wb_app/emoji_list.blood"
COMMIT = "0e84c211b1aa531d829867aab35bed35822796ff"
FROM = f"https://raw.githubusercontent.com/google/region-flags/{COMMIT}/png"
WIDE, HIGH, ACROSS = 64, 48, 18


def code_of(flag: str) -> str:
    """AT for the flag of Austria, GB-SCT for the one of Scotland."""
    points = [ord(c) for c in flag]
    if 0x1F1E6 <= points[0] <= 0x1F1FF:
        return "".join(chr(p - 0x1F1E6 + 65) for p in points)
    letters = "".join(chr(p - 0xE0000) for p in points if 0xE0020 < p < 0xE007F).upper()
    return f"{letters[:2]}-{letters[2:]}" if letters else ""


def fetch(code: str, folder: pathlib.Path) -> str:
    """Gives back the code when the collection has no such flag."""
    file = folder / f"{code}.png"
    if file.exists():
        return ""
    request = urllib.request.Request(f"{FROM}/{code}.png", headers={"User-Agent": "generic-client"})
    try:
        with urllib.request.urlopen(request, timeout=30) as r:
            part = folder / f"{code}.part"
            part.write_bytes(r.read())
            part.replace(file)
    except urllib.error.HTTPError as e:
        if e.code != 404:
            raise
        return code
    return ""


def main() -> int:
    folder = pathlib.Path(sys.argv[1]).resolve()
    text = LIST.read_text(encoding="utf-8")
    flags = re.findall(r"^(\S+) 0 flag: ", text[text.index('("Flags"'):], re.M)
    flags = [f for f in flags if code_of(f)]
    codes = [code_of(f) for f in flags]
    print(f"{len(codes)} flags, fetching what is not there yet")
    with concurrent.futures.ThreadPoolExecutor(8) as pool:
        missing = [c for c in pool.map(lambda c: fetch(c, folder), codes) if c]
    if missing:
        raise ValueError(f"no flag for {' '.join(missing)}")
    print("putting them into one picture")
    rows = -(-len(codes) // ACROSS)
    args = ["ffmpeg", "-v", "error", "-y"]
    for c in codes:
        args += ["-i", str(folder / f"{c}.png")]
    parts = [
        f"[{i}]format=rgba,scale={WIDE - 2}:{HIGH - 2}:force_original_aspect_ratio=decrease:flags=area,"
        f"pad={WIDE}:{HIGH}:-1:-1:color=black@0[f{i}]"
        for i in range(len(codes))
    ]
    places = "|".join(f"{i % ACROSS * WIDE}_{i // ACROSS * HIGH}" for i in range(len(codes)))
    chain = "".join(f"[f{i}]" for i in range(len(codes)))
    graph = ";".join(parts) + f";{chain}xstack=inputs={len(codes)}:layout={places}:fill=black@0,format=rgba,split[a][b];"
    graph += "[a]palettegen=max_colors=255:reserve_transparent=1[p];[b][p]paletteuse=dither=none:alpha_threshold=128[all]"
    script = folder / "graph.txt"
    script.write_text(graph)
    new = folder / "flags-new.png"
    subprocess.run([*args, "-filter_complex_script", str(script), "-map", "[all]", "-frames:v", "1", str(new)], check=True)
    lines = [
        "/// Every flag in one picture, and which one is where. Made by tools/release/flags.py from google/region-flags, whose",
        "/// flags are in the public domain.",
        "namespace wb_app", "",
        f"pub const FLAG_WIDE: u32 = {WIDE}", f"pub const FLAG_HIGH: u32 = {HIGH}", f"pub const FLAGS_ACROSS: u32 = {ACROSS}",
        f'pub const FLAG_ORDER: str = "{" ".join(flags)}"', "/// A PNG in Base64.",
        f'pub const FLAG_PICTURE: str = "{base64.b64encode(new.read_bytes()).decode()}"',
    ]
    part = TARGET.with_suffix(".tmp")
    part.write_text("\n".join(lines) + "\n", encoding="utf-8")
    part.replace(TARGET)
    print(f"OK: {TARGET.relative_to(ROOT)} holds {len(codes)} flags in {rows} rows, {TARGET.stat().st_size // 1000} kB, next: make check")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, IndexError, subprocess.CalledProcessError) as e:
        print(f"NOT OK: {e}, fix: give a folder; check the network and ffmpeg")
        sys.exit(1)
