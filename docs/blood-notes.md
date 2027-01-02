# Notes on Blood

Gaps and surprises we met, with our way round. Found with Blood 0.0.30 unless it says otherwise. Check them at every upgrade: when one is
gone, the way round can go too.

## To report to the makers of Blood

Nothing has been reported yet. We collect first, and report everything together later. Before a report: try it with the newest Blood, as it may
be gone, and have an example of a few lines. A hole in the security never stands here: this file is public, and such a thing is reported in private.

Kind: **bug** = does something wrong, **slow**, **missing** = a wish, **unclear** = works as meant, but one falls over it.

| | Kind | What | More under | Small example | Reported |
|---|---|---|---|:---:|:---:|
| 1 | bug | Linux: a line with Hebrew or Arabic and Latin letters stands in the wrong order | Window | ✅ | ⬜ |
| 2 | bug | Windows: every line is laid out from left to right, so Hebrew and Arabic are backwards | Window | ✅ | ⬜ |
| 3 | bug | Arabic letters are not joined when the line begins with another script | Window | ⬜ | ⬜ |
| 4 | bug | Browser: every letter counts as 7 points wide, so words are cut off | Browser | ✅ | ⬜ |
| 5 | bug | Browser: pictures reach the page but are never painted | Browser | ✅ | ⬜ |
| 6 | bug | Browser: a text field with several lines gets no HTML field, so Backspace does nothing | Browser | ✅ | ⬜ |
| 7 | bug | Browser: with WebGPU the page broke off and stayed empty (seen with a software graphics card only) | Browser | ⬜ | ⬜ |
| 8 | bug | After one failed write a database connection is finished, also when the disk has room again | Database | ⬜ | ⬜ |
| 9 | bug | `blood check` and the tests accept a call to a function of another system, only `blood build` refuses it | Clicks and emoji | ⬜ | ⬜ |
| 10 | bug | `Style.rotation` of a plain box is not drawn in a picture taken without a window | Motion | ⬜ | ⬜ |
| 11 | bug | `Window.set_ui_scale` lets the window itself grow on Linux and Windows, not on a Mac | Window | ⬜ | ⬜ |
| 12 | slow | "The newest rows of one group" reads the whole group, 164 ms for `max(n)` in 300,000 rows | Database | ✅ | ⬜ |
| 13 | slow | An index with a condition is used only when it is named | Database | ✅ | ⬜ |
| 14 | slow | A full-text search with very many hits fails, although only 50 rows are wanted | Database | ✅ | ⬜ |
| 15 | missing | Dropping files on a window on Linux | Window | – | ⬜ |
| 16 | missing | Bringing a window on Linux to the front after a click on a notification | Window | – | ⬜ |
| 17 | missing | Waking the window from another thread: `post_event` is described as safe, but refused | Window | ✅ | ⬜ |
| 18 | missing | An icon in the tray | Roadmap | – | ⬜ |
| 19 | missing | Taking a file into the program | Window | – | ⬜ |
| 20 | missing | AES decryption, CBC, and a public AES round | Encryption | – | ⬜ |
| 21 | missing | proto2 in `bproto` | Protocol buffers | – | ⬜ |
| 22 | missing | A switch for the static C library on Windows | Window | – | ⬜ |
| 23 | missing | Asking whether the system wants less motion | Motion | – | ⬜ |
| 24 | unclear | The message of the C compiler is hidden when a C file does not compile | Good to know | ⬜ | ⬜ |
| 25 | unclear | `std.path.parent` and `join` split at `/` alone, on Windows too | One window, one store | ✅ | ⬜ |

## Browser (`ui.web`)

Met on 2 January 2027, when our window first ran as WebAssembly in Chromium. Blood's source of 1 January has the same four.

**Our way round for all four: the demo does not use `ui.web`.** It opens the ordinary `ui.Window`, and `pkg/wb_web/window.js` is the window for it: it supplies the
`blood_ui_*` functions that a C file supplies on Linux, and draws with Canvas 2D. The linker needs `--allow-undefined` for that, in `links` with `target: "wasm"`;
under `common` the tests on the computer break.

**Widths of letters.** `Surface.step_with` measures with `ui.OutlineText {}`, where every letter is equally wide, and one cannot pass another measure in. The page then
draws with a real font, so words are cut off or stand apart. This test passes, and should not:

```blood
priv fn draw(a: App, mut v: ui.View<Msg>) {
    v.col("root", ui.Box { w: .Hug, h: .Hug, align: .Start }, |mut v| {
        v.text("narrow", "iiii", ui.StyleId.none())
        v.text("wide", "WWWW", ui.StyleId.none())
    })
}

test "four narrow letters are as wide as four wide ones" {
    let page = ui.web.Surface.open<Msg>(320.0, 240.0, true)
    let a = App {}
    let _ = page.step_with(mut a, 1000u64, 0u32, 0u32, 0, 0, draw, on)
    let root = ui.key("root")
    assert page.win.rect_of(root.child("narrow")) is .Some(n) && page.win.rect_of(root.child("wide")) is .Some(w) && n.w == w.w
}
```

**Pictures** arrive in the page as data with place and number, but nothing paints them: `host.js` only uses them to see whether a frame is a new one. There is also no
way to hand over the pixels. Example: `v.image("photo", ui.Size.new(100.0, 100.0), id)` leaves an empty place.

**A text field with several lines** gets no HTML field, `surface.blood` says so itself. Example: a page with only `v.editor("text", "", a.doc, a.pane, ui.EditorSpec {}, …)`.
Click into it, type `ab`, press Backspace: `ab` stays. By the code there is also no paste, no input method, no keyboard on a phone and no name for a screen reader.

**WebGPU** ended with "Graphics device lost" on the software graphics of headless Chromium, and the page stayed empty instead of going on with Canvas 2D. Not tried on a
real card.

## Encryption

**No AES instructions for packages.** `@intrinsic` is allowed only inside the standard library, and 0.0.30 has no public function for an
AES round. So AES in a package runs in plain code: 55 MB/s for CBC encryption.
Way round: eight blocks at a time where the mode allows it, which makes decryption 500 MB/s. Wait for `simd_aes_round`; it is in Blood's
source after 0.0.30.

**No AES decryption and no CBC.** `std.crypto` has AES only as GCM. Way round: `libs/wb_signal/aes_cbc.blood`.

**X25519 and AES internals are private.** Ed25519 arithmetic for XEdDSA needs the field and curve functions that `std.crypto` keeps to
itself. Way round: `aes.blood` and `curve.blood` in `libs/wb_signal` are copies with their notice; in `curve.blood` three types are no
longer `Copy`. Compare them with the original at every upgrade.

## Protocol buffers

**Only proto3.** `bproto` answers a proto2 file with "only proto3 schemas are supported". Way round: `tools/fakeserver/wanted.txt` names the
fields we use, and the tool writes them as proto3 into `libs/wb_protocol/schema/whatsapp.proto`. To change it: edit the list, then in
`tools/fakeserver` run `go run . -print proto` and `go run . -print proto-vectors` into the two files the Go test names, then `bproto`.

## Window

**Another thread cannot wake the window directly.** `Window.post_event` is described as thread-safe, but the service behind it is not
marked `shareable`:

```blood
let net = fork { ui.WindowHost.post_event(window, 1, 0, 0, 0) }   // refused: worker_violation
```

Way round: `std.sys.Unix.pair_nonblocking()`, `sh.watch_fd(…)` on one end, and the thread writes one byte to the other. Empty the
socket first and the channel second, or an event can be missed. `watch_fd` does not work on Windows.

**Mixed lines with right-to-left text come out in the wrong order on Linux.**
The whole line is laid out in the direction of its first letter. A Hebrew line with "cake 23:30" in it shows "ekac 03:32".
Smallest example: `v.text("t", "שלום cake 23:30", style)`. Seen in a picture.
Way round: `pkg/wb_app/bidi.blood` puts the letters into the order of the screen before drawing.

**On Windows every line is laid out from left to right**, so all Hebrew and Arabic is backwards (`shape_utf16` in
`pkg/ui/win/text_win.c` says so itself). Smallest example: `v.text("t", "שלום", style)`. Seen in a picture from Windows.
Way round: the same file puts the letters in as they stand on the screen. The text field is not
helped by this, and the library does not tell where its letters stand. So a line above the field shows how the message will look
(`pkg/wb_app/proof.blood`).

**Arabic is not joined when the line begins with another script.**
The line is shaped with the script of its first letter, so Arabic letters after Hebrew or Latin stand alone. Seen in the header of
the "Cousins" chat. Way round: `pkg/wb_app/arabic.blood` chooses the shape of every letter itself.

**A line that is too long is cut at its right end,** which is the beginning of a Hebrew or Arabic one. Way round: `fitting` in
`bidi.blood` cuts such a line before it is drawn.

**A data stream of a file on Windows** (`x.docx:Zone.Identifier`) needs two things. The path has to begin with `\\?\`, otherwise Blood
refuses the second `:` on purpose. And it takes `Fs.open` with `.Truncate` and `Fs.write_all`, because `Fs.write` writes another
file and renames it.

**`Window.set_ui_scale` lets the window itself grow** with what is in it on Linux and Windows, but not on a Mac. Way round:
`resize` in `pkg/wb_app/main.blood` sets the logical size again afterwards.

**The program is not told when the window gets the keys or loses them.** `ui.app.Runner` knows it, a loop of one's own does not.
Way round: after `poll_inputs_with` we look for `EV_FOCUS` and `EV_BLUR` in the events it has read.

**A window on Linux cannot be brought to the front.** `Window.set_visible(true)` does nothing when the window is visible, and the
word that Wayland wants for it (`ActivationToken` of the notification) cannot be given to the library. So a click on a notification
opens the chat, but other windows may stay in front. On Windows the same call brings the window to the front.

**Tab walks through what lies behind a panel,** unless the panel lies in a container that fills the window and has the style
`overlay: true, blocks_input: true`. That also keeps the keys of `v.key` away from what is behind it, so the keys that shall work
there are declared inside.

- **Dropping files** on the window does nothing on Linux; the window library refuses them. On Windows we register our own
  drop target (`libs/wb_windows/drop.blood`).
- **The Windows program needs `VCRUNTIME140.dll`,** which not every Windows has, and there is no switch for the static one.
  `tools/ci/windows.ps1` puts the static libraries first under the other names.
- **No way to take a file into the program.** We write long texts into a Blood file with a script, and a test compares them.
- **File picker, notifications, pasting files or pictures:** not there on Linux. `libs/wb_desktop` does it over D-Bus and with
  `wl-paste` or `xclip`.
- **Embedding a file** into the program: not possible, so the logo is a copy in the code, and a test compares the two.
- **The rule for brackets** in lines of both directions (Unicode UAX 9, N0) is missing in Blood's own order of letters. Ours leaves it out too.

## Database (bsqlite)

**A full-text search with very many hits fails.**
`SELECT … WHERE words MATCH '"b"*' ORDER BY rowid DESC LIMIT 50` on 2 million messages ends with "query exceeds resource
limit" (128 MiB for one query), although only 50 rows are wanted.
Way round: the month in front of each word (`pkg/wb_store/words.blood`).

**"The newest rows of one group" reads the whole group.**
With an index on `(chat, n)`, `WHERE chat = ? AND n < ? ORDER BY n DESC LIMIT 61` takes 10 to 20 ms in a chat of 300,000 messages
and 0.4 ms in a small one. `SELECT max(n) … WHERE chat = ?` takes 164 ms.
Way round: ask for one day first, then 16, 256, and then all (`SPANS` in `pkg/wb_store/store.blood`).

**After a write that failed, a connection is finished.** On a full disk `save` fails, and from then on every question on that
`Database` fails too, also when there is room again. Opening the file again helps, but opening in WAL mode writes a small index file, also
for reading. So on a full disk nothing can be read either.
Way round: `Store.revive` opens the file again, and the app keeps all new messages and tries once a second.

**An index with a condition is used only when it is named.** With `CREATE INDEX msg_quote ON msg (chat, q_id) WHERE q_id IS NOT
NULL`, the question `WHERE chat = ? AND q_id = ? AND q_id IS NOT NULL` reads the whole chat: 350 ms. SQLite itself takes the index.
Way round: `FROM msg INDEXED BY msg_quote`, 0.1 ms. An `UPDATE` with the same condition needs the row numbers looked up first.

- **`EXPLAIN`** in bsqlite: not there. Our test that no question reads everything counts the bytes read instead.
- **`PRAGMA quick_check`** in bsqlite: not there, only the full `integrity_check`.

## Tests

**Tests that draw from a `std.Tape` run only in the slow VM.** A test over a whole session took 28 seconds there. Way round: when a test
needs only random numbers, take `seed: u64` and make them yourself. It runs natively, 0.1 seconds.

**`--fuzz` refuses a test that uses the real random numbers** ("host effects require native execution"). Way round:
`--release --seeds 0:3000`.

**`--fuzz` wants one file and one test:** `blood test FILE -k "part of the name" --fuzz 30s`.

## Packages

- A package with an `entry` cannot be a dependency. Shared code goes into a package of its own.
- The rights of indirect dependencies (`grants`) may stand only in the root file, not in the member that needs them.
- A program that uses `http`, also just for a websocket, must allow it `.Process` and `.Scheduler` too.
- Members of a workspace must lie inside its folder.

## Language

- A closure that captures something cannot be kept in a variable. Write a function.
- **A function of our own cannot pass a block on to `Shared.with_mutex`** when the block uses a service or may fail, also with
  `@inline` ("block_expand"). So share the mutex itself, and keep what belongs around it in a pair of calls with `defer`.
- `xs.remove(i)` and `map.get(k)` fail with `NotFound` instead of giving an `Option`. `map.get(k) ?? other` reads well.
- `///` is only for declarations. In front of a parameter it is an error, use `//`.

## Good to know

- When a C file does not compile, Blood hides the message of the C compiler. Run the compiler by hand to read it.
- Tests of a package with C libraries are never taken from the cache.
- Blood proves that a thread touches nothing unsafe. Reading the environment counts as unsafe, so do it on the main thread.
- **A websocket takes messages of 1 MiB at most**, or 4 MiB in parts, and then ends with `TooLarge`. Set `WsDialConfig.client` when
  the other side may send more.
- A database must be closed on every path, also after an error. The compiler insists, which found two places here.
- `bsqlite.Database.open_rw` reads the whole file; `open_rw_trusted` does not. Only for our own file, with a check beside it.

## Found while making things move

- **`fade_enter` works only for what is new inside something old.** When a box and its parent come together, only the style of the parent
  counts. So keep an empty layer where panels appear.
- **`View.shared` needs the mark in the picture before.** Mark the small one always, and take the mark away when the large one has it.
- **`Style.rotation` of a plain box is not drawn** in the pictures we take without a window. We draw the turned shape instead.
- `View.spring` begins at its goal, so nothing new can pop up with it. We count the time ourselves, see `pkg/wb_app/motion.blood`.
- **With a loop of one's own the clock of the pictures stands while nothing moves.** `Window.poll_inputs_with` sends ticks only as long as
  the last `present` said that something moves. What begins after a rest then begins in the past and is over at once. Give the scene a
  `.Tick` with `ui.WindowHost.now_ns()` before every turn.
- **What moves by our own count must be said twice**: to `present`, and to whoever decides how long the window sleeps.
- **Pictures with a clock moved by hand prove nothing about the window.** All ours looked right while nothing moved in the real one. Film the
  screen: `--move NAME` without `--shot` shows a movement 1.5 seconds after the start.
- The library does not know that the system asks for less motion. We ask Windows and the desktop ourselves.

## Found while repairing clicks and emoji

- **What is fully transparent takes no clicks**, and `hover_opacity` does nothing on a plain box: only what can be clicked or
  dragged notices the pointer. A button that shows on hover needs `View.hover_within` of a box that takes drags.
- **A clickable box around clickable things takes their clicks.** Put a closing surface below a panel, not around it.
- **Setting the focus between press and release cancels the click.** Ask `Scene.pressed` first.
- **`blood check` and the tests accept a call to a function of another system; only `blood build` refuses it**, when it can be
  reached. `if !(std.os.target() is .Windows) { return … }` in front of it is enough.
- **An `@indirect` function needs `std.Unsafe` where the service is provided**, which only `main` and tests can do.

## Found while letting only one window have a store

- **`std.path.parent`, `file_name` and `join` split at `/` alone, on Windows too.** For `C:\Me\one.db` the parent is empty. For the paths of
  the system take `parent_in`, `file_name_in` and `join_in` with `std.path.host_flavor()`. A path of our own that ends in `/name` hides the mistake.
- **`Fs.write` takes a lock away.** It writes a new file and gives it the name of the old one, and a lock of `Fs.try_lock_path` stays with
  the old one. Who wants to leave a word in the file of a lock opens it (`.WriteOnlyNoFollow`), and uses `truncate` and `write_all`. On
  Windows that works too, because the lock lies far behind the end of the file.

## Found while joining the window and the client

- **Only the entry of a program may open `std.Unsafe` and `std.sys.Host`,** and no package may depend on the one with the entry. So a second program for
  tests cannot be a package of its own that uses the app. `tools/window/build.sh` builds it from a copy of the source with another `main.blood`.
- **A call behind a constant that is `false` is left out of the program,** and the layers it alone uses too. So the client costs the demo 0.1 MB instead
  of 3.3. Some words of it (addresses, names of errors) stay.
