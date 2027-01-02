#!/usr/bin/env python3
"""The real window with the real client against the fake server, on screens that nobody sees. Every story links by a photo of the
screen and then something happens. Never the real WhatsApp. About a minute.

    python3 -I tools/window/try.py PROGRAM FAKESERVER FOLDER [STORY...]

PROGRAM is from tools/window/build.sh, FAKESERVER from `go build` in tools/fakeserver. Pictures and logs go to FOLDER, which has to be
new; a person has to look at the pictures. Needs Xvfb and ffmpeg. The story "hours" runs only by its name, for HOURS hours (3),
and so does "unclear" (12 minutes). KILLS (50) says how often the story "kills" kills.
"""
import ctypes
import hashlib
import json
import os
import random
import shutil
import socket
import sqlite3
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
# The app itself, as `blood build wb_app.main --release -o build/whatsblood` makes it.
APP = Path(__file__).resolve().parents[2] / "build" / "whatsblood"
X11, XTEST = ctypes.CDLL("libX11.so.6"), ctypes.CDLL("libXtst.so.6")
X11.XOpenDisplay.restype = ctypes.c_void_p
for f in (X11.XFlush, X11.XCloseDisplay):
    f.argtypes = [ctypes.c_void_p]
XTEST.XTestFakeMotionEvent.argtypes = [ctypes.c_void_p, ctypes.c_int, ctypes.c_int, ctypes.c_int, ctypes.c_ulong]
XTEST.XTestFakeButtonEvent.argtypes = [ctypes.c_void_p, ctypes.c_uint, ctypes.c_int, ctypes.c_ulong]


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
        self.w = self.start("window", program, "--url", self.ready["ws"], "--root", self.ready["root_key"], "--app-folder", *more, env=env)

    def file(self):
        return next((self.dir / "data").rglob("chats.db"))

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

    def click(self, x, y):
        """Like a hand with a mouse. The places are those of the pictures: when a page looks different, they have to follow."""
        d = X11.XOpenDisplay(self.display.encode())
        XTEST.XTestFakeMotionEvent(d, -1, x, y, 0)
        X11.XFlush(d)
        time.sleep(0.2)
        XTEST.XTestFakeButtonEvent(d, 1, 1, 0)
        XTEST.XTestFakeButtonEvent(d, 1, 0, 50)
        X11.XCloseDisplay(d)
        time.sleep(0.6)

    def files(self, *below):
        """Everything below these folders and what is in it."""
        return {str(p.relative_to(self.dir)): hashlib.sha256(p.read_bytes()).hexdigest() for b in below for p in sorted((self.dir / b).rglob("*")) if p.is_file()}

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
        if ms > 20:
            self.wrong(f"{what} does not rest")

    def memory(self):
        """In MB: all, and of that what the program has for itself. What the computer has moved to its disk for lack of room counts too."""
        kb = {line.split(":")[0]: int(line.split()[1]) for line in Path(f"/proc/{self.w.pid}/smaps_rollup").read_text().splitlines()[1:]}
        away = kb.get("SwapPss", 0)
        return f"{(kb['Pss'] + away) // 1024} MB, its own {(kb['Pss_Anon'] + away) // 1024}"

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


def passkey(s):
    """WhatsApp asks for a passkey. Nothing is linked, and there is no other try without a yes."""
    s.window("--agreed")
    s.must("/ask-passkey")
    s.until("the phone has read the code", lambda: s.control("/scan-image", s.picture("code").read_bytes()) == "ok")
    time.sleep(2)
    s.picture("card")
    dials = s.state()["dials"]
    s.rest("stopped")
    if s.state()["dials"] != dials or s.state()["phase"] == "ready":
        s.wrong("it has linked, or tried again by itself")
    s.click(AGAIN[0], AGAIN[1] + 18)  # the title has two lines
    s.picture("yes-again")
    if s.state()["dials"] != dials:
        s.wrong("it tries again without a yes")
    s.click(*AGREE)
    s.until("another phone has read the code", lambda: s.control("/scan-image", s.picture("code-again").read_bytes()) == "ok")
    s.until("linked", lambda: s.state()["phase"] == "ready")
    time.sleep(1)
    s.picture("linked")


def old_phone(s):
    """A phone that cannot link. The codes go on, also with a new secret, and another phone links."""
    s.window("--agreed")
    s.must("/phone-cannot-link")
    s.until("the phone has read the code", lambda: s.control("/scan-image", s.picture("code").read_bytes()) == "ok")
    time.sleep(2)
    first = s.picture("sentence").read_bytes()
    s.must("/new-codes")
    time.sleep(1)
    if s.picture("new-codes").read_bytes() == first:
        s.wrong("the code is still the old one")
    s.until("another phone has read the code", lambda: s.control("/scan-image", s.picture("code-again").read_bytes()) == "ok")
    s.until("linked", lambda: s.state()["phase"] == "ready")
    time.sleep(1)
    s.picture("linked")


def unclear(s):
    """Each line ends before the login, without a word. After ten times it stops and says that it does not know why.
    The pauses grow to minutes and a click would set the count back, so this takes about 12 minutes and is played by name only."""
    s.link()
    way = s.ready["ws"]
    port = int(way.split("//127.0.0.1:")[1].split("/")[0])
    cutter = Cutter(port, 10, early=True)
    s.ready["ws"] = way.replace(f":{port}/", f":{cutter.port}/")
    s.window()
    s.until("it came ten times", lambda: cutter.left == 0, 1500)
    time.sleep(4)
    s.picture("card")
    s.rest("stopped")
    if s.state()["phase"] == "ready" or "that counts as unclear" not in s.log():
        s.wrong("it has tried again by itself, or for another reason")
    s.click(*AGAIN)
    s.until("there again after the click", lambda: s.state()["phase"] == "ready")


def five_times(s):
    """The server says no five times. Then only a person goes on, also after a new start of the program."""
    s.link()
    s.must("/refuse-login", json.dumps([{"reason": "418"}] * 5).encode())
    before = s.state()["dials"]
    s.window()
    s.until("it came five times", lambda: s.state()["dials"] == before + 5, 60)
    # The answer to the last one and the drawing of the card.
    time.sleep(4)
    s.picture("card")
    s.rest("stopped")
    s.w.kill()
    s.w.wait()
    s.window()
    time.sleep(8)
    s.picture("card-again")
    if s.state()["dials"] != before + 5:
        s.wrong("it has tried again by itself")
    s.click(*AGAIN)
    s.until("there again after the click", lambda: s.state()["phase"] == "ready")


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


def wrong_clock(off):
    def story(s):
        """One message has a day left and one is over, by the true time. Whatever the clock of the computer says, the first is never lost."""
        s.link(away=False)
        s.must("/send", b"This one is over")
        s.until("both are here", lambda: len(s.state()["delivered"] or []) >= 2)
        time.sleep(1)
        s.close()
        db = sqlite3.connect(s.file())
        ids = [r[0] for r in db.execute("SELECT id FROM msg ORDER BY rowid")]
        now = int(time.time())
        for id, until in zip(ids, (now + 86400, now - 60)):
            db.execute("UPDATE msg SET until = ? WHERE id = ?", (until, id))
        db.commit()
        db.close()

        def here():
            db = sqlite3.connect(f"file:{s.file()}?mode=ro", uri=True, timeout=5)
            try:
                return [r[0] for r in db.execute("SELECT id FROM msg ORDER BY rowid")]
            finally:
                db.close()

        s.window("--clock", str(off))
        # Otherwise nothing was wrong, and the rest would prove nothing. The log says the one or the other.
        s.until("the client has seen the wrong clock", lambda: "the clock here is" in s.log() or "or a wrong clock" in s.log(), 30)
        time.sleep(8)
        s.picture("wrong")
        s.say(f"with the clock {off} s off: {s.state()['phase']}, {len(here())} of 2 messages in the file")
        if ids[0] not in here():
            s.wrong("a message that had a day left is gone")
        s.w.terminate()
        s.w.wait(timeout=20)
        s.window()
        s.until("connected with the right clock", lambda: s.state()["phase"] == "ready")
        s.until("only the one that is over goes", lambda: here() == ids[:1], 30)
        time.sleep(1)
        s.picture("right")
    return story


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
    if max(slow, default=0) > SLOWEST:
        s.wrong(f"a picture took more than {SLOWEST} ms")
    s.rest("after the big history")
    time.sleep(15)
    s.say(f"a while later memory {s.memory()}")
    s.close()
    s.window()
    s.until("there again", lambda: s.state()["phase"] == "ready")
    time.sleep(3)
    s.say(f"after a new start memory {s.memory()}")


OLD = 300_000
# With LONG=1 as often as the plan says, which takes five minutes.
# In ms. A computer with few cores and no graphics card, as at GitHub, needs more.
SLOWEST = int(os.environ.get("SLOWEST", "16"))
KILLS = int(os.environ.get("KILLS", "50"))
CUTS = 100 if os.environ.get("LONG") else 10
AGAIN = (131, 153)
# "Link a phone" on the page that says what can happen.
AGREE = (752, 555)
# "Try now", under two lines of words.
NOW = (131, 123)


def whole(s, count):
    """Every message once, and the file is sound. Looks at a copy, because the window may still have the file."""
    copy = s.dir / "copy.db"
    for end in ("", "-wal"):
        if (found := next((s.dir / "data").rglob("chats.db" + end), None)) and found.is_file():
            shutil.copy(found, f"{copy}{end}")
    db = sqlite3.connect(copy)
    sound = db.execute("PRAGMA integrity_check").fetchone()[0]
    rows, once = db.execute("SELECT count(*), count(DISTINCT chat || ' ' || id) FROM msg").fetchone()
    s.say(f"{rows} messages, {once} different ones, the file: {sound}")
    if (rows, once, sound) != (count, count, "ok"):
        s.wrong(f"there should be {count} messages, each once, in a sound file")


def all_saved(s):
    """Says the log, which is cheap to read. Copying the file all the time would slow the saving down."""
    return "history part saved, 100 percent" in s.log()


def finish(s):
    """Lets the window run until all old chats are saved."""
    s.until("everything is saved", lambda: all_saved(s), 90)
    time.sleep(2)
    s.close()
    whole(s, OLD + 1)


def kills(s):
    """The program is killed again and again while it saves."""
    s.link(away=False)
    s.must("/past", json.dumps({"count": OLD, "chats": 300, "parts": 60}).encode())
    chance, busy = random.Random(5), 0
    for _ in range(KILLS):
        time.sleep(chance.uniform(0.4, 0.8))
        busy += not all_saved(s)
        s.w.kill()
        s.w.wait()
        s.window()
    s.say(f"killed {KILLS} times, {busy} times before all was there")
    if busy < KILLS / 2:
        s.wrong("most kills came too late to say anything")
    finish(s)


class Cutter:
    """Stands between the window and the server, and cuts each line after a moment, or `early`: after the first answer, before any login."""

    def __init__(self, to, cuts, early=False):
        self.early = early
        self.to, self.left, self.chance = to, cuts, random.Random(6)
        self.door = socket.create_server(("127.0.0.1", 0))
        self.port = self.door.getsockname()[1]
        threading.Thread(target=self.serve, daemon=True).start()

    def serve(self):
        while True:
            a, _ = self.door.accept()
            b = socket.create_connection(("127.0.0.1", self.to))
            early = self.early and self.left > 0
            for x, y, once in ((a, b, False), (b, a, early)):
                threading.Thread(target=self.pipe, args=(x, y, once), daemon=True).start()
            if self.left > 0:
                self.left -= 1
                if self.early:
                    continue
                threading.Timer(self.chance.uniform(0.1, 0.8), self.cut, args=(a, b)).start()

    def cut(self, *ends):
        for x in ends:
            try:
                x.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass

    def pipe(self, a, b, once):
        try:
            while data := a.recv(4096):
                b.sendall(data)
                if once:
                    break
        except OSError:
            pass
        self.cut(a, b)


def cuts(s):
    """The line is cut after the login, again and again, while the old chats come. That is a bad network, and never the end."""
    s.link()
    way = s.ready["ws"]
    port = int(way.split("//127.0.0.1:")[1].split("/")[0])
    cutter = Cutter(port, CUTS)
    s.ready["ws"] = way.replace(f":{port}/", f":{cutter.port}/")
    s.must("/past", json.dumps({"count": OLD, "chats": 300, "parts": 60}).encode())
    s.window()
    # Six without any help, which is more than five.
    begin = time.monotonic()
    s.until("cut six times", lambda: CUTS - cutter.left >= 6, 60)
    time.sleep(2)
    s.picture("pause")
    clicks = 0
    while not (cutter.left == 0 and s.state()["phase"] == "ready" and all_saved(s)) and time.monotonic() - begin < 8 * CUTS + 60:
        if " pause of " in (s.log().splitlines() or [""])[-1]:
            # A person who does not want to wait.
            s.click(*NOW)
            clicks += 1
        time.sleep(1)
    s.say(f"cut {CUTS - cutter.left} times in {time.monotonic() - begin:.0f} s, with {clicks} clicks")
    if cutter.left > 0 or "waits for a person" in s.log():
        s.wrong("it has stopped coming")
    s.picture("cut")
    finish(s)


def second(s):
    """Another start while the window is open says so, and connects to nothing."""
    s.link(away=False)
    dials, first = s.state()["dials"], s.w
    s.window()
    time.sleep(2)
    s.picture("two")
    if s.state()["dials"] != dials or first.poll() is not None or "open already" not in (s.dir / "window.err").read_text():
        s.wrong("the second program has not kept out")
    s.w.kill()
    s.w = first


def folders(s):
    """The folder of the account is a link: to a place of ours it works, and where others may write nothing starts."""
    place, mine = s.dir / "data" / "wb-desktop", s.dir / "elsewhere"
    place.mkdir(parents=True)
    mine.mkdir(mode=0o700)
    (place / "account").symlink_to(mine)
    s.link()
    if not (mine / "chats.db").is_file():
        s.wrong("the chats are not behind the link")
    mine.chmod(0o777)
    dials, before = s.state()["dials"], s.files("elsewhere")
    s.window()
    time.sleep(3)
    s.picture("foreign")
    if s.state()["dials"] != dials or s.files("elsewhere") != before:
        s.wrong("it has started over a folder that others can change")


def no_server(s):
    s.link(away=False)
    s.fake.kill()
    time.sleep(2)
    s.picture("just-gone")
    time.sleep(3)
    s.picture("gone")
    s.say(s.log().splitlines()[-1] if s.log() else "no log")


def deleted(s, at, close):
    """Presses "Delete everything here" at this place, says yes, and closes the window."""
    s.picture("card")
    s.click(*at)
    s.picture("question")
    s.click(*YES)
    s.until("nothing is left", lambda: not [f for f in s.files("data") if not f.endswith(".lock")])
    time.sleep(0.5)
    s.picture("deleted")
    s.rest("after deleting")
    s.click(*close)
    s.until("the window is closed", lambda: s.w.poll() == 0)


# Where the buttons are.
YES, CLOSE, CLOSE_LONG = (746, 449), (459, 461), (459, 479)


def delete(s):
    s.link(away=False)
    s.must("/unlink")
    time.sleep(2)
    deleted(s, (185, 178), CLOSE)


def delete_damaged(s):
    s.link()
    for p in (s.dir / "data").rglob("chats.db"):
        p.write_bytes(b"no database any more, only some text that is long enough")
    s.window()
    time.sleep(2)
    deleted(s, (185, 145), CLOSE_LONG)


def demo(s, *more):
    env = {**os.environ, "DISPLAY": s.display, **{f"XDG_{w}_HOME": str(s.dir / w.lower()) for w in ("CONFIG", "CACHE", "DATA")}}
    s.w = s.start("window", APP, "--demo", env=env)
    time.sleep(3)
    s.picture("demo")
    s.w.terminate()
    s.w.wait(timeout=20)


def apart(s):
    """The demo before an account, and after it: neither touches what the other has."""
    demo(s)
    if s.files("data"):
        s.wrong("the demo has made files of an account")
    # The driver of the screen has a folder of its own beside it.
    place = "cache/wb-desktop/demo"
    before = s.files(place)
    s.link()
    if {k: v for k, v in s.files(place).items()} != before or not before or not s.files("data"):
        s.wrong("the account has changed the files of the demo")
    mine = s.files("data")
    demo(s)
    if s.files("data") != mine:
        s.wrong("the demo has changed the files of the account")
    s.window()
    s.until("the account is there as before", lambda: s.state()["phase"] == "ready")
    time.sleep(1)
    s.picture("account")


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


def hours(s):
    """Reads for HOURS hours with the chat open: a message every three seconds, a new connection every ten minutes (EVERY, in seconds), which has to be there at once."""
    s.link(away=False)
    s.click(230, 185)
    begin, sent, next_look, first = time.monotonic(), 1, 0, None
    while (gone := time.monotonic() - begin) < float(os.environ.get("HOURS", "3")) * 3600:
        if gone >= next_look:
            own = int(s.memory().split()[-1])
            first = own if first is None or gone < 1800 else first
            s.say(f"{gone / 60:.0f} min, {sent} messages, memory {s.memory()}")
            s.picture("now")
            next_look += float(os.environ.get("EVERY", "600"))
            s.control("/restart")
            time.sleep(3)
            s.until("there again", lambda: s.state()["phase"] == "ready", 15)
        sent += s.control("/send", f"bat {sent} of the long night".encode()) == "ok"
        time.sleep(3)
    time.sleep(5)
    s.say(f"at the end {sent} messages, memory {s.memory()}")
    if int(s.memory().split()[-1]) > first + 20:
        s.wrong(f"the memory has grown from {first} MB")
    s.rest("at the end")
    s.close()
    whole(s, sent)


STORIES = {
    "nobody-asked": nobody_asked, "reads": reads, "locked": refused("402", expire="7200"), "too-old": refused("405"), "logged-out": refused("403"), "five-times": five_times, "passkey": passkey, "old-phone": old_phone, "unclear": unclear, "clock": clock, "year-ahead": wrong_clock(31_536_000), "year-back": wrong_clock(-31_536_000), "hour-ahead": wrong_clock(3600), "hour-back": wrong_clock(-3600), "missed": missed, "past": past, "load": load, "no-server": no_server,
    "lost-key": lost_key, "damaged": damaged, "delete": delete, "delete-damaged": delete_damaged, "apart": apart, "second": second, "folders": folders, "kills": kills, "cuts": cuts, "hours": hours,
}


def run(name):
    begin = time.monotonic()
    s = Story(name)
    try:
        STORIES[name](s)
        if s.w.poll() is not None and not name.startswith("delete") and name not in ("kills", "cuts", "hours"):
            s.wrong(f"the window has ended with {s.w.returncode}")
    except Exception as e:  # a story that breaks is a wrong one, and the others go on
        s.wrong(repr(e))
    finally:
        s.end()
    said = (s.dir / "window.err").read_text()
    if said:
        s.say("the window wrote:", said[:400])
    if s.bad:
        # At GitHub nothing is kept of a run that failed, only what was said.
        s.say("its log ends with:\n   ", "\n    ".join(s.log().splitlines()[-25:]))
    s.say(f"done after {time.monotonic() - begin:.0f} s")
    return s.bad


# The long ones first, so that nothing waits for them at the end.
names = sys.argv[4:] or sorted(STORIES.keys() - {"hours", "unclear"}, key=lambda n: n not in ("cuts", "kills", "load", "five-times", "clock", "past", "missed"))
with ThreadPoolExecutor(TOGETHER) as pool:
    bad = [b for found in pool.map(run, names) for b in found]
print(f"NOT OK: {'; '.join(bad)}, fix: read the logs in {folder}" if bad else f"OK: {len(names)} stories, next: look at the pictures in {folder}")
sys.exit(1 if bad else 0)
