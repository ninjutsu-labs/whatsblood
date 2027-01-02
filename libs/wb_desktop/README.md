# wb_desktop

Parts of a Linux desktop that Blood's window library does not have. Written in Blood, without C. It does not need the Whatsblood
app. MIT licence.

| What | Call | Needs on the computer |
|---|---|---|
| The desktop's own dialog for choosing files | `Bus.pick_files(title)` | `xdg-desktop-portal` |
| A notification that can change, and the click on it | `show_notes(…)`, on a thread of its own | any notification service |
| Open a file with the person's program for it | `open_file(path)` | `xdg-open` |
| Files or a picture from the clipboard | `paste(session)` | `wl-paste` on Wayland, `xclip` on X11 |
| Any other call over D-Bus | `Bus.call`, `Bus.listen`, `Bus.signal` | a session bus |

```blood
let session = wb_desktop.Session.here()      // on the main thread
let b = wb_desktop.Bus.of(session)?          // from here on, any thread
defer b.close()
let paths = b.pick_files("Send files")?      // waits until the person has chosen
```

- Every call waits for its answer, so use a thread of its own, not the one that draws.
- What goes wrong comes as `Trouble`, with a text for a person.
- `open_file` opens only kinds of files that do nothing but show themselves, and looks at their first bytes too. For all others it
  opens the folder.
- `signal` takes only signals of the program you name, because every program of the person can send one.
- D-Bus here knows the types that these calls need, not all of them, and no file descriptors.

Tests: `blood test libs/wb_desktop`. Against a real bus with a made-up file dialog and notification service:

```sh
blood build wb_desktop.demo.main -o build/desktop-demo
dbus-run-session -- python3 libs/wb_desktop/live_test.py build/desktop-demo
```

It was not tried on a real desktop yet.
