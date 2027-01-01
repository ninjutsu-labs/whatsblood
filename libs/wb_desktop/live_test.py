"""A made-up desktop on a private bus: checks wb_desktop against the real dbus-daemon.

usage: dbus-run-session -- python3 libs/wb_desktop/live_test.py PROGRAM
PROGRAM is the built wb_desktop.demo.main. RUNTIME: about 3 s. Needs python3-dbus and python3-gi.
"""
import subprocess
import sys

import dbus
import dbus.lowlevel
import dbus.mainloop.glib
import dbus.service
from gi.repository import GLib

dbus.mainloop.glib.DBusGMainLoop(set_as_default=True)
bus = dbus.SessionBus()
intruder = dbus.SessionBus(private=True)
notes = []
CHOSEN = ["file:///home/a/cat%20%F0%9F%90%B1.jpg", "file:///tmp/b.pdf"]


class Request(dbus.service.Object):
    @dbus.service.signal("org.freedesktop.portal.Request", signature="ua{sv}")
    def Response(self, code, details):
        pass


class Portal(dbus.service.Object):
    count = 0

    @dbus.service.method("org.freedesktop.portal.FileChooser", in_signature="ssa{sv}", out_signature="o", sender_keyword="asker")
    def OpenFile(self, parent, title, options, asker=None):
        assert bool(options["multiple"]) and title == "Choose files", (title, options)
        Portal.count += 1
        path = f"/org/freedesktop/portal/desktop/request/x/{Portal.count}"
        request = Request(bus, path)
        answer = {"uris": dbus.Array(CHOSEN, signature="s"), "choices": dbus.Array([], signature="(ss)")}
        # Another program answers first, straight to the one who asked, with a file that nobody chose.
        false = dbus.lowlevel.SignalMessage(path, "org.freedesktop.portal.Request", "Response")
        false.append(dbus.UInt32(0), {"uris": dbus.Array(["file:///secret"], signature="s")}, signature="ua{sv}")
        false.set_destination(asker)
        intruder.send_message(false)
        intruder.flush()
        # Once at once, before the answer of the call may be read, and then after a while.
        GLib.timeout_add(1 if Portal.count == 1 else 300, lambda: request.Response(dbus.UInt32(0), answer))
        return dbus.ObjectPath(path)


class Notes(dbus.service.Object):
    @dbus.service.method("org.freedesktop.Notifications", in_signature="susssasa{sv}i", out_signature="u")
    def Notify(self, app, replaces, icon, title, body, actions, hints, timeout):
        notes.append((str(app), str(title), str(body), int(timeout)))
        return dbus.UInt32(7)


loop = GLib.MainLoop()
failures = []


def check(name, good, seen):
    print(("ok    " if good else "FAIL  ") + name + ("" if good else f": {seen!r}"))
    if not good:
        failures.append(name)


def steps():
    def run(*args, then):
        p = subprocess.Popen([sys.argv[1], *args], stderr=subprocess.PIPE, text=True)

        def poll():
            if p.poll() is None:
                return True
            then(p.returncode, p.stderr.read())
            return False

        GLib.timeout_add(20, poll)

    def no_portal(code, text):
        check("without a portal there is a message", code == 1 and "NOT OK" in text, text)
        global portal_name, portal, notes_name, service
        portal_name = dbus.service.BusName("org.freedesktop.portal.Desktop", bus)
        portal = Portal(portal_name, "/org/freedesktop/portal/desktop")
        notes_name = dbus.service.BusName("org.freedesktop.Notifications", bus)
        service = Notes(notes_name, "/org/freedesktop/Notifications")
        run("pick", then=first)

    def chosen(code, text):
        return code == 0 and text.splitlines()[1:] == ["/home/a/cat 🐱.jpg", "/tmp/b.pdf"]

    def first(code, text):
        check("files are picked when the dialog answers at once", chosen(code, text), text)
        run("pick", then=second)

    def second(code, text):
        check("files are picked when the person takes their time", chosen(code, text), text)
        run("notify", "Anna", "<b>hi</b> & 🦇", then=last)

    def last(code, text):
        check("a notification arrives", code == 0 and notes == [("Demo", "Anna", "&lt;b&gt;hi&lt;/b&gt; &amp; 🦇", -1)], notes)
        loop.quit()

    run("pick", then=no_portal)
    return False


GLib.idle_add(steps)
GLib.timeout_add_seconds(20, lambda: (failures.append("took too long"), loop.quit()))
loop.run()
print("NOT OK: " + ", ".join(failures) if failures else "OK: wb_desktop works on a real bus")
sys.exit(bool(failures))
