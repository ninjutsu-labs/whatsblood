# Whatsblood window in demo mode: plan

> Executed in one session with superpowers:executing-plans. Steps are ticked here as they finish.

**Goal:** a Linux window that looks and behaves like the approved mock, fed by made-up chats, with measured numbers.

**Architecture:** `wb_model` is plain data: typed events go in, commands come out. `wb_demo` and the later real client send the
same events. `wb_store` is the only package that knows SQLite. `wb_app` draws the model. Its `draw` and `on` are pure; only
`main.blood` and `host_*.blood` touch files, processes or the clock.

**Tech stack:** Blood 0.0.30 (pinned in `workspace.blood`), its `ui`, `bsqlite`, `image` and `svg` packages, wgpu-native v29.0.1.1.

**Spec:** `docs/superpowers/specs/2027-01-01-whatsblood-design.md`

## Global constraints

- Everything we ship is Blood: no C file of ours. System libraries only through `extern service`, or D-Bus spoken by us.
- Targets: under 110 MB PSS with a chat open, window visible under 1 s, idle CPU close to 0, search under 100 ms with 100,000
  messages. We publish what we measure, also when we miss it. Graphics memory is reported separately.
- Name in one place: shown name "Whatsblood", data folder and application id `wb-desktop`.
- Themes: Blood (default), Dark, Light. Warnings are amber. No Meta icon, artwork or sound: icons are our own strokes.
- No company names, personal data or box paths in files and commit messages. Logs hold no message text.
- English texts stand in one file (`wb_app/words.blood`).

## Decisions

1. **The model holds one page of messages, not all.** Chats are all in memory; messages only for the open chat, loaded in pages
   of 60 (`Command.LoadOlder`). 100,000 messages in memory would break the memory target.
2. **Our own event loop** over `ui.Window` and `ui.Scene` instead of `ui.app.run`: a virtual list needs its measured row heights
   back before the picture is shown, and commands must leave `on` without doing work there.
3. **Commands collect in `State.out`.** The loop takes them after each event and gives them to the backend or the host.
4. **Time comes in as an event** (`Msg.Clock`), so draw and tests are repeatable.
5. **Photos are decoded once to tile size** and dropped when their chat closes. The full photo is decoded only in the viewer.
6. **The composer is Blood's multi-line editor.** Enter sends, Shift+Enter makes a new line.

## Files

| File | Job |
|---|---|
| `Makefile`, `tools/linux-ui-setup.sh` | `make setup`, `check`, `run-demo`, `shots`, `measure` |
| `pkg/wb_model/types.blood` | `Chat`, `Message`, `Body`, `File`, `Ticks`, `Event`, `Command` |
| `pkg/wb_model/model.blood` | `Model`, `Model.apply` |
| `pkg/wb_model/format.blood` | clock and day labels, sizes, initials, preview line, emoji-only check |
| `pkg/wb_demo/chats.blood`, `demo.blood`, `bulk.blood` | the made-up chats, the simulated life, the 100,000-message set |
| `pkg/wb_store/store.blood` | schema, save, page, search |
| `pkg/wb_app/theme.blood`, `icons.blood`, `words.blood` | colours, our icons, texts |
| `pkg/wb_app/state.blood`, `update.blood` | `State`, `Msg`, `on` |
| `pkg/wb_app/view_*.blood` | rail, chat list, conversation, bubble, composer, emoji, viewer |
| `pkg/wb_app/host_*.blood`, `main.blood` | photos, file picker, open a file, paste, the loop |

## Interfaces

```blood
pub enum Ticks { Incoming, Waiting, Sent, Delivered, Read, Failed }
pub enum FileState { Remote, Loading, Ready, Failed }
pub struct File { name: str, mime: str, bytes: u64, path: str, width: u32, height: u32, seconds: u32, state: FileState }
pub enum Body { Text(str), Photo { file, caption }, Video { file, caption }, Audio(File), Document { file, caption }, Deleted, Unsupported }
pub struct Message { id, chat, from, name: str, at: i64, body: Body, quote: Option<Quote>, reactions: Vec<Reaction>, ticks: Ticks }
pub enum Event { Chats, History, Arrived, Ticked, Reacted, Typing, Unread, Link, Found, FileChanged, Edited, Deleted }
pub enum Command { Open, LoadOlder, SendText, SendFiles, React, MarkRead, Typing, Search, Fetch }
pub fn Model.apply(mut m: Model, move e: Event) -> Changed
pub fn Demo.start(now: i64) -> Demo
pub fn Demo.command(mut d: Demo, c: Command, now_ms: i64, mut out: Vec<Event>)
pub fn Demo.tick(mut d: Demo, now_ms: i64, mut out: Vec<Event>)
pub fn Demo.next_due(d: Demo) -> Option<i64>
pub fn Store.open(path: str) -> Store;  Store.save(messages);  Store.page(chat, before, limit);  Store.search(text, limit)
```

## Review focus: input that bites, each with a test in the task that owns it

| Input | What a person expects | Task |
|---|---|---|
| 20,000-character message | shows the start and "Read more"; scrolling stays smooth | 4 |
| No spaces at all | breaks inside the word, never wider than the bubble | 4 |
| Right-to-left text, also mixed with Latin | reads correctly | 4 |
| Only emoji (1 to 3) | large, no bubble | 2, 4 |
| Empty chat | a friendly line, composer works | 4 |
| Broken photo file | "This photo cannot be shown", never a crash | 5 |
| File names with quotes, newline, leading dash, `../`, RTL override | one harmless line; opening never runs a command | 2, 5 |
| Search text with `"`, `*`, `AND`, `-` | found as plain text, no error | 6 |
| Message arrives while reading older ones | the view does not jump | 4 |
| Same event twice, or for an unknown chat | no double message, no crash | 2 |

## Tasks

- [x] **1. Ground.** Workspace, lock file, setup script, Makefile. Proof: `make check` and `make run-demo`.
- [x] **2. `wb_model`.** Tests first in `model_tests.blood` and `format_tests.blood`.
- [x] **3. `wb_demo`.** Same start gives the same chats; typing comes before the message; `next_due` is `.None` when nothing
  waits, so the idle window sleeps; `bulk(100_000)` is repeatable.
- [x] **4. Window.** Themes, rail, chat list, conversation, bubbles, composer, emoji picker, reply, reactions, keyboard. Tests
  run `draw` and `on` against `ui.FakeShell`; contrast of every text colour is at least 4.5 to 1 in all three themes.
- [x] **5. Media.** Photo tile and viewer, video, audio and document tiles, picker over D-Bus (desktop portal), open with the
  system's program, paste of images. Drop: Blood refuses drops on Linux, see `docs/blood-notes.md`.
- [x] **6. `wb_store` and search.** FTS5 with words found by their start; measured with 100,000 messages in a release build.
- [x] **7. Numbers and pictures.** `tools/measure.sh`; results in `docs/measurements.md`; artifact `whatsblood-demo`.
- [x] **8. Windows build.** Findings in `docs/windows-build.md`. No workflow file before the coordinator agrees.
- [ ] **9. Review and READY.** One independent review, answers in `docs/reviews/`.

Keys: Ctrl+K or Ctrl+F search, Ctrl+Up/Down or Ctrl+Tab change chat, Ctrl+1/2/3 theme, Ctrl+E emoji, Ctrl+O attach, Esc closes
the top-most thing, Enter sends, Shift+Enter new line.
