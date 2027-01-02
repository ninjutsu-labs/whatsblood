#!/usr/bin/env python3
"""The real window with the real client against the fake server, on a screen that nobody sees: links by a photo of the screen,
gets messages, breaks and ends the link. Never the real WhatsApp. About a minute.

    python3 -I tools/window/try.py PROGRAM FAKESERVER FOLDER

PROGRAM is from tools/window/build.sh, FAKESERVER from `go build` in tools/fakeserver. Pictures and logs go to FOLDER, which has to be
new. Needs Xvfb and ffmpeg.
"""
import json
import os
import subprocess
import sys
import time
import urllib.error
import urllib.request
from pathlib import Path

program, server, folder = (Path(a).resolve() for a in sys.argv[1:4])
folder.mkdir(parents=True)
running = []
bad = []


def start(name, *args, **more):
    p = subprocess.Popen([str(a) for a in args], stderr=open(folder / f"{name}.err", "ab"), **more)
    running.append(p)
    return p


def control(path, body=b""):
    try:
        return urllib.request.urlopen(ready["control"] + path, data=body, timeout=10).read().decode()
    except urllib.error.HTTPError as e:
        return f"{e.code} {e.read().decode().strip()}"


def state():
    return json.load(urllib.request.urlopen(ready["control"] + "/state", timeout=10))


def picture(name):
    path = folder / f"{name}.png"
    subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "x11grab", "-video_size", "1280x800", "-i", display, "-frames:v", "1", str(path)], check=True)
    return path


def until(what, test, seconds=20):
    begin = time.monotonic()
    while time.monotonic() - begin < seconds:
        if test():
            print(f"{what}: after {time.monotonic() - begin:.1f} s", flush=True)
            return True
        time.sleep(0.2)
    print(f"{what}: NOT within {seconds} s", flush=True)
    bad.append(what)
    return False


def window(name, *more):
    env = {**os.environ, "DISPLAY": display, "XDG_CONFIG_HOME": str(folder / "config"), "XDG_CACHE_HOME": str(folder / "cache"), "XDG_DATA_HOME": str(folder / "data")}
    return start(name, program, "--url", ready["ws"], "--root", ready["root_key"], *more, env=env)


def rest(what, p):
    """The time of the processor that an open window takes when nothing happens, over 4 seconds."""
    used = lambda: sum(int(x) for x in Path(f"/proc/{p.pid}/stat").read_text().rsplit(") ", 1)[1].split()[11:13])
    before = used()
    time.sleep(4)
    ms = (used() - before) * 1000 // os.sysconf("SC_CLK_TCK")
    print(f"{what}, at rest for 4 s: {ms} ms of work", flush=True)
    if ms > 100:
        bad.append(f"{what} does not rest")


def close(p):
    p.terminate()
    p.wait(timeout=20)


try:
    screen = start("screen", "Xvfb", "-displayfd", "1", "-screen", "0", "1280x800x24", stdout=subprocess.PIPE)
    display = ":" + screen.stdout.readline().decode().strip()
    fake = start("server", server, "-v", stdout=subprocess.PIPE)
    ready = json.loads(fake.stdout.readline())
    print("the server says at the start:", state(), flush=True)

    # Nobody has said yes, so nobody may come.
    w = window("unasked")
    time.sleep(3)
    picture("1-before")
    if state()["dials"] != 0:
        bad.append("a connection without a yes")
    close(w)

    w = window("window", "--agreed")
    until("the phone reads the code from the screen", lambda: control("/scan-image", picture("2-code").read_bytes()).startswith("ok"))
    time.sleep(3)
    picture("3-linked")
    for k in range(3):
        print("send:", control("/send", f"Bat number {k}".encode()).strip(), flush=True)
    time.sleep(2)
    picture("4-messages")
    rest("linked, no chat open", w)
    print("the server says:", state(), flush=True)
    data = folder / "data"
    for p in sorted(data.rglob("*")):
        print(oct(p.stat().st_mode & 0o777), p.relative_to(data), flush=True)
    close(w)

    w = window("again")
    time.sleep(3)
    picture("5-again")
    rest("linked, a chat open", w)
    print("unlink:", control("/unlink").strip(), flush=True)
    time.sleep(3)
    picture("6-logged-out")
    rest("logged out", w)
    close(w)
finally:
    for p in reversed(running):
        if p.poll() is None:
            p.kill()
            p.wait()
for name in ("unasked", "window", "again"):
    text = (folder / f"{name}.err").read_text() if (folder / f"{name}.err").exists() else ""
    if text:
        print(f"{name} wrote: {text[:500]}")
print(f"NOT OK: {', '.join(bad)}, fix: read the logs in {folder}" if bad else f"OK: linked and read, next: look at the pictures in {folder}")
sys.exit(1 if bad else 0)
