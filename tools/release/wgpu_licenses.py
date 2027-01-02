#!/usr/bin/env python3
"""Writes assets/licenses/wgpu-native-parts.txt: the licences of everything inside the Linux library of wgpu-native.

Usage: tools/release/wgpu_licenses.py    RUNTIME: about 20 seconds, downloads about 100 small packages
Run it when the version in tools/linux-ui-setup.sh changes, then tools/release/licenses.py.

The packages come from the Cargo.lock of our version and, for the standard library, of the Rust that built it. Each
download is compared with the checksum there. A package counts when it can be in a library for Linux; what only helps
to build is left out. Optional parts count too, so the list rather has one too many.
"""
import concurrent.futures
import hashlib
import io
import pathlib
import re
import sys
import tarfile
import tomllib
import urllib.request

ROOT = pathlib.Path(__file__).resolve().parents[2]
TARGET = ROOT / "assets/licenses/wgpu-native-parts.txt"
SETUP = ROOT / "tools/linux-ui-setup.sh"
# It stands in the library: strings libwgpu_native.so | grep rustc/
RUST = "01f6ddf7588f42ae2d7eb0a2f21d44e8e96674cf"
RAW = "https://raw.githubusercontent.com"
# What is true on Linux with an ordinary processor. Everything else is false.
TRUE = {"unix", 'target_os="linux"', 'target_family="unix"', 'target_arch="x86_64"', 'target_env="gnu"', 'target_pointer_width="64"',
        'target_endian="little"', 'panic="unwind"', 'target_has_atomic="64"', 'target_has_atomic="ptr"', 'target_has_atomic', 'target_vendor="unknown"'}
MIT = "Permission is hereby granted, free of charge"


def get(url: str) -> bytes:
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "generic-client"}), timeout=60) as r:
        return r.read()


def holds(condition: str) -> bool:
    """Whether cfg(...) or a name of a system fits Linux."""
    text = re.sub(r"\s+", "", condition)
    if not text.startswith("cfg("):
        return text == "x86_64-unknown-linux-gnu"

    def value(s: str) -> bool:
        m = re.fullmatch(r"(all|any|not|cfg)\((.*)\)", s)
        if not m:
            return s in TRUE
        parts, depth, now = [], 0, ""
        for c in m.group(2):
            depth += (c == "(") - (c == ")")
            if c == "," and depth == 0:
                parts.append(now)
                now = ""
            else:
                now += c
        values = [value(p) for p in [*parts, now] if p]
        return {"all": all(values), "any": any(values), "not": not values[0] if values else False, "cfg": all(values)}[m.group(1)]

    return value(text)


def needs(manifest: dict) -> set[str]:
    tables = [manifest.get("dependencies", {})]
    tables += [t.get("dependencies", {}) for c, t in manifest.get("target", {}).items() if holds(c)]
    return {(v.get("package", k) if isinstance(v, dict) else k).replace("_", "-") for t in tables for k, v in t.items()}


def fetch(p: dict) -> tuple[str, dict, dict[str, str]]:
    """Name, Cargo.toml and licence files of a package."""
    data = get(f"https://static.crates.io/crates/{p['name']}/{p['name']}-{p['version']}.crate")
    if hashlib.sha256(data).hexdigest() != p["checksum"]:
        raise ValueError(f"{p['name']} {p['version']} has a wrong checksum")
    files, manifest = {}, {}
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as t:
        for m in t.getmembers():
            part = m.name.split("/")
            if not m.isfile() or len(part) != 2:
                continue
            if part[1] == "Cargo.toml":
                manifest = tomllib.loads(t.extractfile(m).read().decode())
            elif re.match(r"(?i)(licen[cs]e|copying|copyright|notice|unlicense)", part[1]):
                files[part[1]] = t.extractfile(m).read().decode("utf-8", "replace").replace("\r", "").strip()
    return f"{p['name']} {p['version']}", manifest, files


def chosen(name: str, manifest: dict, files: dict[str, str]) -> list[str]:
    """The texts to show. Where one may choose, MIT, which is the shortest."""
    package = manifest["package"]
    terms = package.get("license", "")
    mit = [t for t in files.values() if MIT in t and "Apache License" not in t]
    if "MIT" in terms:
        if mit:
            return mit[:1] + [t for n, t in files.items() if n.lower().startswith("notice")]
        if not files or " OR " in terms or "/" in terms or terms == "MIT":
            who = ", ".join(re.sub(r"\s*<[^>]*>", "", a) for a in package.get("authors", [])) or f"the authors of {name.split()[0]}"
            return [f"(The package has no text of its own. It says: {terms}.)\n\nCopyright (c) {who}\n\n{MIT_TEXT}"]
    if not files and terms == "CC0-1.0":
        return ["(The package has no text of its own. It says: CC0-1.0. Its author gave up all rights to it:\nhttps://creativecommons.org/publicdomain/zero/1.0/)"]
    if not files and terms == "Apache-2.0":
        return [APACHE_TEXT]
    if not files:
        raise ValueError(f"{name} says {terms!r} and brings no text")
    return list(files.values())


def main() -> int:
    global MIT_TEXT, APACHE_TEXT
    WGPU = re.search(r'wgpu_version="([^"]+)"', SETUP.read_text(encoding="utf-8")).group(1)
    wgpu_mit = get(f"{RAW}/gfx-rs/wgpu-native/{WGPU}/LICENSE.MIT").decode().replace("\r", "")
    APACHE_TEXT = get(f"{RAW}/gfx-rs/wgpu-native/{WGPU}/LICENSE.APACHE").decode().replace("\r", "").strip()
    MIT_TEXT = wgpu_mit[wgpu_mit.index(MIT):].strip()
    rust = f"{RAW}/rust-lang/rust/{RUST}"
    roots = [
        (get(f"{RAW}/gfx-rs/wgpu-native/{WGPU}/Cargo.lock"), [tomllib.loads(get(f"{RAW}/gfx-rs/wgpu-native/{WGPU}/Cargo.toml").decode())]),
        (get(f"{rust}/library/Cargo.lock"), [tomllib.loads(get(f"{rust}/library/{d}/Cargo.toml").decode()) for d in ("std", "alloc", "core", "panic_unwind", "unwind")]),
    ]
    found: dict[str, tuple[dict, dict[str, str]]] = {}
    with concurrent.futures.ThreadPoolExecutor(12) as pool:
        for lock, manifests in roots:
            packages = [p for p in tomllib.loads(lock.decode())["package"] if "checksum" in p]
            unchecked = [p["name"] for p in tomllib.loads(lock.decode())["package"] if "source" in p and "checksum" not in p]
            if unchecked:
                raise ValueError(f"these come from elsewhere, so this tool cannot fetch them: {' '.join(unchecked)}")
            by_name: dict[str, list[dict]] = {}
            for p in packages:
                by_name.setdefault(p["name"].replace("_", "-"), []).append(p)
            manifests = [dict(m, dependencies={**m.get("dependencies", {}), **m.get("workspace", {}).get("dependencies", {})}) for m in manifests]
            wanted = set().union(*(needs(m) for m in manifests))
            seen: set[str] = set()
            while wanted - seen:
                new = sorted(wanted - seen)
                seen |= wanted
                print(f"{len(new)} packages: {' '.join(n for n in new if n in by_name)}"[:200])
                for name, manifest, files in pool.map(fetch, [p for n in new for p in by_name.get(n, [])]):
                    # A macro runs while building and is not in the library.
                    if manifest.get("lib", {}).get("proc-macro") or manifest.get("lib", {}).get("proc_macro"):
                        continue
                    found[name] = (manifest, files)
                    wanted |= needs(manifest)
    groups: dict[str, list[str]] = {}
    # The same text with other line breaks is the same text.
    first: dict[str, str] = {}
    for name, (manifest, files) in sorted(found.items()):
        for text in chosen(name, manifest, files):
            groups.setdefault(first.setdefault(" ".join(text.split()), text), []).append(name)
    groups.setdefault(get(f"{rust}/LICENSE-MIT").decode().strip(), []).insert(0, "the standard library of Rust")
    line = "=" * 78
    out = [f"What the library wgpu-native {WGPU} for Linux contains, made by tools/release/wgpu_licenses.py.",
           "Where a package lets one choose between licences, this is the MIT License."]
    for text, names in sorted(groups.items(), key=lambda g: g[1][0]):
        out += ["", line, *re.findall(r".{1,76}(?:, |$)", ", ".join(names)), line, "", text]
    result = "\n".join(s.rstrip() for s in "\n".join(out).split("\n")) + "\n"
    new = TARGET.with_suffix(".tmp")
    new.write_text(result, encoding="utf-8")
    new.replace(TARGET)
    print(f"OK: {TARGET.relative_to(ROOT)} holds {len(found)} packages in {len(groups)} texts, {len(result) // 1000} kB, next: tools/release/licenses.py")
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, KeyError, AttributeError) as e:
        print(f"NOT OK: {e}, fix: the old file is unchanged; check the network, or teach this tool")
        sys.exit(1)
