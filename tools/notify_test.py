"""The real program with a made-up notification service: a message comes while the window has no keys, and somebody clicks.

usage: dbus-run-session -- python3 tools/notify_test.py PROGRAM
RUNTIME: up to 60 s, as long as the demo needs for its first message. Needs Xvfb, python3-dbus and python3-gi.
"""
import os
import subprocess
import sys
import tempfile

import dbus
import dbus.mainloop.glib
import dbus.service
from gi.repository import GLib

NAME = "org.freedesktop.Notifications"
dbus.mainloop.glib.DBusGMainLoop(set_as_default=True)
bus = dbus.SessionBus()
loop = GLib.MainLoop()
seen = []


class Notes(dbus.service.Object):
    @dbus.service.signal(NAME, signature="us")
    def ActionInvoked(self, number, action):
        pass

    @dbus.service.method(NAME, in_signature="", out_signature="as")
    def GetCapabilities(self):
        return ["body", "actions"]

    @dbus.service.method(NAME, in_signature="susssasa{sv}i", out_signature="u")
    def Notify(self, app, replaces, icon, title, body, actions, hints, timeout):
        seen.append("shown")
        print(f"shown: {title!s}: {body!s}", flush=True)
        with open(str(icon), "rb") as picture:
            assert picture.read(4) == b"\x89PNG", icon
        if len(seen) == 1:
            GLib.timeout_add(300, lambda: self.ActionInvoked(5, "default"))
        return dbus.UInt32(5)

    @dbus.service.method(NAME, in_signature="u", out_signature="")
    def CloseNotification(self, number):
        # The program takes it away when the click has reached the window. That wakes up by itself and not after a minute.
        seen.append("closed")
        loop.quit()


name = dbus.service.BusName(NAME, bus)
service = Notes(name, "/org/freedesktop/Notifications")
screen = f":{180 + os.getpid() % 60}"
with tempfile.TemporaryDirectory() as home:
    env = dict(os.environ, DISPLAY=screen, HOME=home, XDG_CONFIG_HOME=home, XDG_CACHE_HOME=home)
    env.pop("WAYLAND_DISPLAY", None)
    server = subprocess.Popen(["Xvfb", screen, "-screen", "0", "1400x900x24"], stderr=subprocess.DEVNULL)
    GLib.timeout_add(1000, lambda: loop.quit())
    loop.run()
    program = subprocess.Popen([sys.argv[1], "--demo"], env=env)
    GLib.timeout_add_seconds(60, loop.quit)
    loop.run()
    alive = program.poll() is None
    program.terminate()
    program.wait()
    server.terminate()
    server.wait()
good = alive and seen[:1] == ["shown"] and seen[-1:] == ["closed"]
print("OK: a message was shown and the click came through" if good else f"NOT OK: {seen}, running: {alive}")
sys.exit(not good)
