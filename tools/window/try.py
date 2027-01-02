#!/usr/bin/env python3
"""The real window with the real client against the fake server, on screens that nobody sees. Every story links by a photo of the
screen and then something happens. Never the real WhatsApp. About a minute.

    python3 -I tools/window/try.py PROGRAM FAKESERVER FOLDER [STORY...]

PROGRAM is from tools/window/build.sh, FAKESERVER from `go build` in tools/fakeserver. Pictures and logs go to FOLDER, which has to be
new; a person has to look at the pictures. Needs Xvfb and ffmpeg.
"""
import json
import os
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

program, server, folder = (Path(a).resolve() for a in sys.argv[1:4])
# So many at a time. Each is a window that draws without a graphics card.
TOGETHER = 4
say_lock = threading.Lock()


class Story:
    def __init__(self, name):
        self.name, self.dir, self.running, self.bad = name, folder / name, [], []
        self.dir.mkdir(parents=True)
        screen = self.start("screen", "Xvfb", "-displayfd", "1", "-screen", "0", "1280x800x24", stdout=subprocess.PIPE)
        self.display = ":" + screen.stdout.readline().decode().strip()
        self.serve()

    def say(self, *words):
        with say_lock:
            print(f"{self.name}:", *words, flush=True)

    def start(self, name, *args, **more):
        p = subprocess.Popen([str(a) for a in args], stderr=open(self.dir / f"{name}.err", "ab"), **more)
        self.running.append(p)
        return p

    def serve(self):
        self.fake = self.start("server", server, stdout=subprocess.PIPE)
        self.ready = json.loads(self.fake.stdout.readline())

    def control(self, path, body=b""):
        try:
            return urllib.request.urlopen(self.ready["control"] + path, data=body, timeout=60).read().decode().strip()
        except urllib.error.HTTPError as e:
            return f"{e.code} {e.read().decode().strip()}"

    def must(self, path, body=b""):
        got = self.control(path, body)
        if got != "ok":
            self.wrong(f"{path}: {got}")

    def state(self):
        return json.load(urllib.request.urlopen(self.ready["control"] + "/state", timeout=10))

    def wrong(self, what):
        self.say("WRONG,", what)
        self.bad.append(f"{self.name}: {what}")

    def picture(self, name):
        path = self.dir / f"{name}.png"
        subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "x11grab", "-video_size", "1280x800", "-i", self.display, "-frames:v", "1", str(path)], check=True)
        return path

    def until(self, what, test, seconds=20):
        begin = time.monotonic()
        while time.monotonic() - begin < seconds:
            if test():
                self.say(f"{what} after {time.monotonic() - begin:.1f} s")
                return
            time.sleep(0.2)
        self.wrong(f"not within {seconds} s: {what}")

    def window(self, *more):
        env = {**os.environ, "DISPLAY": self.display}
        for what in ("CONFIG", "CACHE", "DATA"):
            env[f"XDG_{what}_HOME"] = str(self.dir / what.lower())
        self.w = self.start("window", program, "--url", self.ready["ws"], "--root", self.ready["root_key"], *more, env=env)

    def close(self):
        self.w.terminate()
        self.w.wait(timeout=20)
        self.until("the server sees that nobody is there", lambda: self.state()["phase"] == "closed")

    def link(self, away=True):
        self.window("--agreed")
        self.until("the phone has read the code from the screen", lambda: self.control("/scan-image", self.picture("code").read_bytes()) == "ok")
        self.until("linked", lambda: self.state()["phase"] == "ready")
        self.must("/send", b"The moon is up")
        self.until("the message has arrived", lambda: self.state()["delivered"])
        if away:
            self.close()

    def log(self):
        found = list((self.dir / "data").rglob("log"))
        return found[0].read_text() if found else ""

    def hears(self, what, seconds=20):
        """Something that stands in the log of the client."""
        self.until(f"the log says {what!r}", lambda: what in self.log(), seconds)
        time.sleep(1)

    def rest(self, what):
        """The time of the processor that the window takes when nothing happens, over 4 seconds."""
        def used():
            return sum(int(x) for x in Path(f"/proc/{self.w.pid}/stat").read_text().rsplit(") ", 1)[1].split()[11:13])
        before = used()
        time.sleep(4)
        ms = (used() - before) * 1000 // os.sysconf("SC_CLK_TCK")
        self.say(f"{what}, at rest for 4 s: {ms} ms of work")
        if ms > 100:
            self.wrong(f"{what} does not rest")

    def memory(self):
        """In MB: all, and of that what the program has for itself."""
        kb = {line.split(":")[0]: int(line.split()[1]) for line in Path(f"/proc/{self.w.pid}/smaps_rollup").read_text().splitlines()[1:]}
        return f"{kb['Pss'] // 1024} MB, its own {kb['Pss_Anon'] // 1024}"

    def end(self):
        for p in reversed(self.running):
            if p.poll() is None:
                p.kill()
                p.wait()


def nobody_asked(s):
    s.window()
    time.sleep(3)
    s.picture("before")
    if s.state()["dials"] != 0:
        s.wrong("a connection without a yes")


def reads(s):
    s.link(away=False)
    s.picture("linked")
    s.close()
    s.window()
    s.until("there again", lambda: s.state()["phase"] == "ready")
    s.picture("again")
    s.rest("linked")
    s.say(f"memory {s.memory()}")
    s.must("/unlink")
    time.sleep(3)
    s.picture("logged-out")
    s.rest("logged out")


def refused(reason, **more):
    def story(s):
        s.link()
        s.must("/refuse-login", json.dumps([{"reason": reason, **more}]).encode())
        s.window()
        time.sleep(4)
        s.picture("card")
        dials = s.state()["dials"]
        s.rest("stopped")
        if s.state()["dials"] != dials:
            s.wrong("it has tried again by itself")
    return story


def five_times(s):
    s.link()
    s.must("/refuse-login", json.dumps([{}] * 9).encode())
    before = s.state()["dials"]
    s.window()
    last, same = before, 0
    for _ in range(90):
        time.sleep(1)
        now = s.state()["dials"]
        same = same + 1 if now == last and now > before else 0
        last = now
        if same == 20:
            break
    s.picture("card")
    if last - before != 5:
        s.wrong(f"it came {last - before} times, and not 5")


def clock(s):
    s.link()
    s.must("/clock", str(72 * 3600).encode())
    s.window()
    time.sleep(4)
    s.picture("no-connection")
    s.must("/clock", str(1800).encode())
    s.until("there again by itself", lambda: s.state()["phase"] == "ready", 70)
    time.sleep(1)
    s.picture("connected")


def missed(s):
    s.link()
    s.must("/pile-up", b'{"count": 3000, "chats": 40}')
    s.window()
    for k in range(4):
        time.sleep(0.7)
        s.picture(f"coming-{k}")
    s.until("all delivered", lambda: len(s.state()["delivered"] or []) >= 3000, 60)
    time.sleep(1)
    s.picture("all")
    s.say(f"memory {s.memory()}")


def past(s):
    s.link(away=False)
    s.must("/past", b'{"count": 20000, "chats": 60, "parts": 8}')
    for k in range(5):
        time.sleep(1)
        s.picture(f"coming-{k}")
    time.sleep(5)
    s.picture("all")
    s.rest("after the old chats")
    s.say(f"memory {s.memory()}")


def load(s):
    """A big history comes in while a chat is open."""
    s.link()
    s.window("--frames")
    s.until("there again", lambda: s.state()["phase"] == "ready")
    time.sleep(2)
    s.say(f"before memory {s.memory()}")
    begin = time.monotonic()
    s.must("/past", b'{"count": 200000, "chats": 300, "parts": 40}')
    s.say(f"the phone has given it all after {time.monotonic() - begin:.0f} s")
    size, same = 0, 0
    while same < 4 and time.monotonic() - begin < 150:
        time.sleep(1)
        now = sum(p.stat().st_size for p in (s.dir / "data").rglob("chats.db*") if p.is_file())
        same = same + 1 if now == size else 0
        size = now
    s.say(f"saved after {time.monotonic() - begin - 4:.0f} s, {size // 1_000_000} MB, memory {s.memory()}")
    s.picture("all")
    slow = [int(x.split(": ")[1].split()[0]) for x in (s.dir / "window.err").read_text().splitlines() if x.startswith("picture ")]
    s.say(f"pictures with 8 ms of work or more: {len(slow)}, the worst {max(slow, default=0)} ms")
    if max(slow, default=0) > 16:
        s.wrong("a picture took more than 16 ms")
    s.rest("after the big history")
    time.sleep(15)
    s.say(f"a while later memory {s.memory()}")
    s.close()
    s.window()
    s.until("there again", lambda: s.state()["phase"] == "ready")
    time.sleep(3)
    s.say(f"after a new start memory {s.memory()}")


def no_server(s):
    s.link(away=False)
    s.fake.kill()
    time.sleep(3)
    s.picture("gone")
    s.say(s.log().splitlines()[-1] if s.log() else "no log")


def lost_key(s):
    s.link()
    for key in (s.dir / "data").rglob("key-*"):
        key.unlink()
    s.window()
    time.sleep(3)
    s.picture("card")


def damaged(s):
    s.link()
    dials = s.state()["dials"]
    for p in (s.dir / "data").rglob("chats.db"):
        with open(p, "r+b") as f:
            f.write(b"no database any more")
    s.window()
    time.sleep(3)
    s.picture("card")
    if s.state()["dials"] != dials:
        s.wrong("a connection over a damaged file")


STORIES = {
    "nobody-asked": nobody_asked, "reads": reads, "locked": refused("402", expire="7200"), "too-old": refused("405"), "refused": refused("418"),
    "logged-out": refused("403"), "five-times": five_times, "clock": clock, "missed": missed, "past": past, "load": load, "no-server": no_server,
    "lost-key": lost_key, "damaged": damaged,
}


def run(name):
    begin = time.monotonic()
    s = Story(name)
    try:
        STORIES[name](s)
        if s.w.poll() is not None:
            s.wrong(f"the window has ended with {s.w.returncode}")
    except Exception as e:  # a story that breaks is a wrong one, and the others go on
        s.wrong(repr(e))
    finally:
        s.end()
    said = (s.dir / "window.err").read_text()
    if said:
        s.say("the window wrote:", said[:400])
    s.say(f"done after {time.monotonic() - begin:.0f} s")
    return s.bad


# The long ones first, so that nothing waits for them at the end.
names = sys.argv[4:] or sorted(STORIES, key=lambda n: n not in ("load", "five-times", "clock", "past", "missed"))
with ThreadPoolExecutor(TOGETHER) as pool:
    bad = [b for found in pool.map(run, names) for b in found]
print(f"NOT OK: {'; '.join(bad)}, fix: read the logs in {folder}" if bad else f"OK: {len(names)} stories, next: look at the pictures in {folder}")
sys.exit(1 if bad else 0)
