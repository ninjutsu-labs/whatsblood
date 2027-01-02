"""A made-up desktop on a private bus: checks wb_desktop against the real dbus-daemon.

usage: dbus-run-session -- python3 libs/wb_desktop/live_test.py PROGRAM
PROGRAM is the built wb_desktop.demo.main. RUNTIME: about 8 s. Needs python3-dbus and python3-gi.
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
# The service that is started anew has a connection of its own, and so had the one before it.
old, new = dbus.SessionBus(private=True), dbus.SessionBus(private=True)
old.set_exit_on_disconnect(False)
notes = []
clicked = []
CHOSEN = ["file:///home/a/cat%20%F0%9F%90%B1.jpg", "file:///tmp/b.pdf"]


class Request(dbus.service.Object):
    @dbus.service.signal("org.freedesktop.portal.Request", signature="ua{sv}")
    def Response(self, code, details):
        pass


class Portal(dbus.service.Object):
    count = 0
    animations = True

    @dbus.service.method("org.freedesktop.portal.Settings", in_signature="ss", out_signature="v")
    def Read(self, space, key):
        assert (space, key) == ("org.gnome.desktop.interface", "enable-animations")
        if Portal.animations is None:
            raise dbus.DBusException("unknown", name="org.freedesktop.portal.Error.NotFound")
        return dbus.Boolean(Portal.animations, variant_level=1)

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
    number = 6
    restarts = False

    @dbus.service.signal("org.freedesktop.Notifications", signature="us")
    def ActionInvoked(self, number, action):
        pass

    @dbus.service.method("org.freedesktop.Notifications", in_signature="", out_signature="as")
    def GetCapabilities(self):
        return ["body", "actions", "body-markup"]

    @dbus.service.method("org.freedesktop.Notifications", in_signature="susssasa{sv}i", out_signature="u", sender_keyword="asker")
    def Notify(self, app, replaces, icon, title, body, actions, hints, timeout, asker=None):
        notes.append((str(app), int(replaces), str(title), str(body), [str(a) for a in actions], "sound-name" in hints, int(timeout)))
        if self.restarts and len(notes) == 2:
            GLib.timeout_add(100, restart)
        elif len(notes) == 2:
            # A click that another program makes up, one on something else, and after a while the real one.
            false = dbus.lowlevel.SignalMessage("/org/freedesktop/Notifications", "org.freedesktop.Notifications", "ActionInvoked")
            false.append(dbus.UInt32(7), "default", signature="us")
            false.set_destination(asker)
            intruder.send_message(false)
            intruder.flush()
            GLib.timeout_add(50, lambda: self.ActionInvoked(8, "default"))
            GLib.timeout_add(600, lambda: (clicked.append(GLib.get_monotonic_time()), self.ActionInvoked(7, "default")) and False)
        Notes.number = int(replaces) or Notes.number + 1
        return dbus.UInt32(Notes.number)

    @dbus.service.method("org.freedesktop.Notifications", in_signature="u", out_signature="")
    def CloseNotification(self, number):
        # Before the real click nobody may have reacted.
        notes.append(("closed", int(number), bool(clicked)))
        if number == 7:
            # As the rules allow when it is gone already.
            raise dbus.DBusException("gone", name="org.freedesktop.DBus.Error.Failed")


def restart():
    """The service ends and another one takes its place. There somebody clicks on the old number, which nobody may take for ours."""
    global fresh
    old.close()
    fresh = Notes(dbus.service.BusName("org.freedesktop.Notifications", new), "/org/freedesktop/Notifications")
    Notes.number = 40
    GLib.timeout_add(50, lambda: fresh.ActionInvoked(7, "default"))
    return False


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
        run("calm", then=lively)

    def lively(code, text):
        check("a desktop with animations is not calm", code == 0 and text.splitlines()[1:] == ["false"], text)
        Portal.animations = False
        run("calm", then=calm)

    def calm(code, text):
        check("a desktop without animations is calm", code == 0 and text.splitlines()[1:] == ["true"], text)
        Portal.animations = None
        run("calm", then=silent)

    def silent(code, text):
        check("a desktop without this setting says so", code == 1 and "NOT OK" in text, text)
        run("notify", "Anna", "<b>hi</b> & 🦇", then=last)

    def last(code, text):
        safe = "&lt;b&gt;hi&lt;/b&gt; &amp; 🦇"
        press = ["default", "Open"]
        want = [("Demo", 0, "Anna", safe, press, True, -1), ("Demo", 7, "Anna", safe + "!", press, False, -1), ("closed", 7, True)]
        want += [("Demo", 0, "Anna", "again", press, False, -1), ("closed", 8, True)]
        check("a notification is shown, changed, clicked and taken away", code == 0 and notes == want and text.split() == ["clicked"], (notes, text))
        global notes_name, service, old_service
        service.remove_from_connection()
        bus.release_name("org.freedesktop.Notifications")
        notes.clear()
        Notes.number, Notes.restarts = 6, True
        old_service = Notes(dbus.service.BusName("org.freedesktop.Notifications", old), "/org/freedesktop/Notifications")
        run("notify", "Anna", "hi", then=restarted)

    def restarted(code, text):
        press = ["default", "Open"]
        want = [("Demo", 0, "Anna", "hi", press, True, -1), ("Demo", 7, "Anna", "hi!", press, False, -1)]
        want += [("Demo", 0, "Anna", "again", press, False, -1), ("closed", 41, True)]
        check("a service that is started anew shows the next one once, and a click on the old number is nobody's", code == 0 and notes == want and "clicked" not in text, (notes, text))
        loop.quit()

    run("pick", then=no_portal)
    return False


GLib.idle_add(steps)
GLib.timeout_add_seconds(20, lambda: (failures.append("took too long"), loop.quit()))
loop.run()
print("NOT OK: " + ", ".join(failures) if failures else "OK: wb_desktop works on a real bus")
sys.exit(bool(failures))
