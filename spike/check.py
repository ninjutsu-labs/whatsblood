"""Runs the spike's programs against the fake server. Called by run.sh.

All cases run at the same time, each with its own server. Every wait has a limit.
"""
import concurrent.futures
import json
import os
import pathlib
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request

OUT = pathlib.Path(sys.argv[1])
LIMIT = 20  # seconds for any single wait


class Run:
    """One fake server and one client, with the lines the client prints."""

    def __init__(self, name, program, *args, fault="", env=None):
        self.name, self.lines, self.times = name, [], []
        self.news = threading.Condition()
        self.server_log = open(OUT / f"{name}-server.log", "w")
        command = [OUT / "fakeserver"] + (["-fault", fault] if fault else [])
        self.server = subprocess.Popen(command, stdout=subprocess.PIPE, stderr=self.server_log, text=True)
        self.info = json.loads(self.server.stdout.readline())
        self.started = time.monotonic()
        self.client = subprocess.Popen(
            [OUT / program, "--url", self.info["ws"], "--root", self.info["root_key"], *args],
            stderr=subprocess.PIPE, text=True, env={**os.environ, **(env or {})})
        threading.Thread(target=self.read, daemon=True).start()

    def read(self):
        for line in self.client.stderr:
            with self.news:
                self.lines.append(line.strip())
                self.times.append(time.monotonic() - self.started)
                self.news.notify_all()
        with self.news:
            self.news.notify_all()

    def wait(self, start, count=1):
        """The count-th line that begins with start, and when it came."""
        end = time.monotonic() + LIMIT
        with self.news:
            while True:
                found = [i for i, line in enumerate(self.lines) if line.startswith(start)]
                if len(found) >= count:
                    return self.lines[found[count - 1]], self.times[found[count - 1]]
                if time.monotonic() > end:
                    raise AssertionError(f"{self.name}: no line {start!r}, got {[l[:90] for l in self.lines[-5:]]}")
                self.news.wait(0.2)

    def post(self, path, body):
        data = body if isinstance(body, bytes) else body.encode()
        try:
            urllib.request.urlopen(self.info["control"] + path, data=data, timeout=LIMIT).read()
        except urllib.error.HTTPError as e:
            raise AssertionError(f"{self.name}: {path}: {e.read().decode().strip()}") from None

    def state(self):
        return json.load(urllib.request.urlopen(self.info["control"] + "/state", timeout=LIMIT))

    def wait_state(self, what, done):
        end = time.monotonic() + LIMIT
        while not done(self.state()):
            if time.monotonic() > end:
                raise AssertionError(f"{self.name}: no {what}, state {self.state()}")
            time.sleep(0.02)

    def link(self):
        self.post("/scan", self.wait("codes ")[0].split(" ", 2)[2])
        self.wait("ready")
        self.wait_state("ready client", lambda s: s["phase"] == "ready")

    def close(self):
        for process in (self.client, self.server):
            process.terminate()
            process.wait(LIMIT)
        self.server_log.close()


def good():
    r = Run("good", "login", "--texts", "1000", "--echo")
    try:
        r.link()
        texts = [f"Message {i}: äöü 🩸" for i in range(50)]
        for i, text in enumerate(texts):  # one by one, so that the keys turn every time
            r.post("/send", text)
            r.wait(f"text Mina: {text}")
            r.wait_state("answer", lambda s: len(s["received"] or []) == i + 1)
        for i in range(50):  # and in a burst
            r.post("/send", f"burst {i}")
        r.wait_state("all answers", lambda s: len(s["received"] or []) == 100)
        s = r.state()
        want = [f"you said: {t}" for t in texts] + [f"you said: burst {i}" for i in range(50)]
        assert s["received"] == want, "Mina read something else than we wrote"
        assert len(s["delivered"]) == 100 and not s["retried"] and not s["last_error"], s
        return "linked, 100 messages read and 100 answers read by libsignal"
    finally:
        r.close()


def wrong_root():
    r = Run("wrong-root", "login", fault="wrong-root")
    try:
        r.wait("ended ConnError.BadCertificate")
        assert r.state()["phase"] == "waiting" or not r.state()["sent"]
        return "a server with another root key is refused before the client says who it is"
    finally:
        r.close()


def changed():
    r = Run("changed-message", "login", "--texts", "9", fault="changed-message")
    try:
        r.link()
        r.post("/send", "never readable")
        r.wait("unreadable ")
        r.wait_state("retry request", lambda s: len(s["retried"] or []) == 1)
        assert not any(l.startswith("text") for l in r.lines)
        return "a changed message is not shown, and is asked for again"
    finally:
        r.close()


def repeated():
    r = Run("repeated-message", "login", "--texts", "9", fault="repeated-message")
    try:
        r.link()
        r.post("/send", "one")
        r.wait("repeated ")
        r.post("/send", "two")
        r.wait("repeated ", 2)
        texts = [l for l in r.lines if l.startswith("text")]
        assert texts == ["text Mina: one", "text Mina: two"], texts
        return "a repeated message is shown once"
    finally:
        r.close()


def lost():
    r = Run("lost-connection", "login", "--texts", "9")
    try:
        r.link()
        r.server.kill()
        line, _ = r.wait("ended ")
        r.client.wait(LIMIT)
        return f"a lost connection ends cleanly: {line!r}"
    finally:
        r.close()


def grab(display, name):
    path = OUT / name
    subprocess.run(["ffmpeg", "-loglevel", "error", "-y", "-f", "x11grab", "-video_size", "800x700",
                    "-i", display, "-frames:v", "1", path], check=True, timeout=LIMIT)
    return path.read_bytes()


def pss(pid):
    for line in pathlib.Path(f"/proc/{pid}/smaps_rollup").read_text().splitlines():
        if line.startswith("Pss:"):
            return int(line.split()[1]) / 1024


def window():
    read, write = os.pipe()
    screen = subprocess.Popen(["Xvfb", "-displayfd", str(write), "-screen", "0", "800x700x24", "-nolisten", "tcp"],
                              pass_fds=[write], stderr=subprocess.DEVNULL)
    os.close(write)
    display = ":" + os.read(read, 16).decode().strip()
    env = {"DISPLAY": display, "VK_ICD_FILENAMES": "/usr/share/vulkan/icd.d/lvp_icd.json"}
    env["WAYLAND_DISPLAY"] = ""
    r = Run("window", "window", env=env)
    try:
        _, shown = r.wait("drawn Scan")
        r.post("/scan-image", grab(display, "1-code.png"))
        r.wait("drawn Ready")
        for text in ("Hallo from the fake phone", "It is all Blood"):
            r.post("/send", text)
            r.wait(f"text Mina: {text}")
        r.wait_state("answers", lambda s: len(s["received"] or []) == 2)
        time.sleep(0.3)  # let the last picture reach the screen
        grab(display, "2-messages.png")
        memory = pss(r.client.pid)
        before = cpu(r.client.pid)
        time.sleep(2)
        used = cpu(r.client.pid) - before
        return (f"the phone read the code from the screen after {shown * 1000:.0f} ms; "
                f"{memory:.0f} MB of memory; {used * 1000:.0f} ms of processor time in 2 idle seconds")
    finally:
        r.close()
        screen.terminate()
        screen.wait(LIMIT)


def cpu(pid):
    fields = pathlib.Path(f"/proc/{pid}/stat").read_text().rsplit(")", 1)[1].split()
    return (int(fields[11]) + int(fields[12])) / os.sysconf("SC_CLK_TCK")


def main():
    bad = 0
    with concurrent.futures.ThreadPoolExecutor() as pool:
        jobs = {f.__name__: pool.submit(f) for f in (good, wrong_root, changed, repeated, lost, window)}
        for name, job in jobs.items():
            try:
                print(f"  ok    {name}: {job.result()}", flush=True)
            except Exception as e:
                bad += 1
                print(f"  FAIL  {name}: {type(e).__name__}: {e}", flush=True)
    if bad:
        sys.exit(f"NOT OK: {bad} of {len(jobs)} cases failed, fix: read the logs in {OUT}")
    print(f"OK: all {len(jobs)} cases passed, next: look at the pictures in {OUT}")


main()
