# Whatsblood: design

Status: approved by the owner on 2027-01-01, with the scope kept simple: fast, texts, media and search first.
Repository: https://github.com/ninjutsu-labs/whatsblood

## What and why

Whatsblood is a desktop client for WhatsApp on Linux, macOS and Windows, written in
[Blood](https://github.com/anomalyco/blood). It links to your phone by QR code, like the official desktop app.

Two reasons to build it:

1. The official desktop app is slow and uses a lot of memory.
2. It is a real test of Blood: can it carry a complete network, encryption, database and window application?

It is open source, and contributions are welcome once the first version works.

## Goals for version 1

- Link to a phone by QR code, stay linked after a restart, and log out.
- Chat list on the left, conversation on the right, with the shortcuts WhatsApp users know.
- Receive and send text, emoji, replies and reactions, in direct chats and groups.
- **Send and receive every kind of media file:** photos, videos, GIFs, audio files and documents. By file picker or
  paste, and by drag and drop where Blood allows it (not on Linux today). Files are streamed from disk, so a large video does not fill the memory.
- Photos open in the app. Videos show a preview and play in the system's own player, because Blood has no video decoder.
  Audio files, voice notes and documents open the same way.
- Delivery and read ticks, typing indicator, unread counts.
- Load the history the phone sends after linking, and ask the phone for older messages when somebody scrolls further back.
- Fast search over all chats, with results while you type.
- Desktop notifications.
- A demo mode with made-up chats that needs no phone and no network.
- Three themes: **Blood** (deep red, the default), Dark and Light. Warnings are amber, because red is the normal colour here.
- Start a chat with a contact the phone has synced.
- Edits, "delete for everyone" and disappearing messages are honoured, also in the local file.
  What is deleted here goes from the app and from its files as far as we can: the message, its file, its preview, and the key to
  fetch the file again. Traces can stay for a while: words in the search index, copies in gaps of the database, and old
  blocks of the disk. A file that somebody sent from another folder is never touched.
- Anything version 1 cannot show (a view-once message, for example) appears as "Open this on your phone".

### Speed comes first (the owner's most important point)

The app is for people with a very long history who use it all day. **It must feel the same with 2 million messages as with
2,000.** Every number below is measured with the big test set: **2 million messages in 3,000 chats**, one of them with
300,000 messages. Memory at 1280x800 after 30 seconds idle, all on Linux:

| What | Target |
|---|---|
| Memory (PSS) with a chat open | under 100 MB |
| Window visible and usable after start | under 1 second |
| Open any chat, also the biggest | under 50 ms |
| Search: first results while typing | under 100 ms |
| Scrolling and typing | no frame over 16 ms, also while history is loading |
| CPU when idle | close to 0 |

How we get there:

- Memory holds the chat list and one page of messages, never a whole history. The rest stays in the database.
- Nothing slow runs on the thread that draws: database, network, encryption and pictures work beside it.
- History is saved in the background in big steps. The app can be used from the first second and continues after a restart.
- No query may walk through all messages. Each one uses an index, and a test checks that.
- Pictures are decoded in the size shown and dropped when they leave the screen.
- **The numbers are a gate:** a change that makes one clearly worse is not merged.
- The app never deletes old messages to become faster.

Whats4Linux reports 111 to 206 MB for this kind of measurement in its usual settings. These are goals. We publish what we measure,
also when we miss them. Graphics memory is reported separately, because Blood's window library reserves it in
large blocks on Linux.

### Sync: nothing is missing

| When | What happens |
|---|---|
| First time, after linking | The phone sends its history in parts. The newest chats can be used at once, the rest is saved beside that. A quiet line says how far it is. Stopped at any point, it goes on |
| The app was closed or offline | At the next start everything that waited at the server comes in, in the right order, before "connected" is shown. Also thousands of messages, and the window stays quick. One summary instead of a hundred notifications |
| The connection breaks | It connects again by itself: at once, then with growing pauses. What was written meanwhile goes out once, with the same id. A bad network alone stops it only after twelve hours in which no connection held, and then it says that it does not know why |
| WhatsApp refuses us | Logged out, locked, used elsewhere or too old: it stops at once and says why. Any other no five times in a row: the same. Ended ten times before the login without a word: it stops too, and says that it does not know why. Only a person starts it again, also after the program was closed, and a new link needs a new yes. When the server names a time to wait, it is kept |
| Another account is linked | The chats here belong to the first one, and two accounts never share a file. The new link is taken back at once, before anything of it is saved. A new phone number is no other account |
| The clock of the computer is wrong | It says so, and goes on by itself when the clock is right. Messages with an end go by the server's time only, and by none at all when that time has jumped |
| Changed on the phone | Read, pinned, muted, archived, deleted and the names of contacts follow here, and the other way round |
| Older than what the phone sent | Asked for when somebody scrolls there, 50 at a time |
| A message cannot be read | It is asked for again. Until it comes, its place in the chat says so. Nothing is dropped in silence |

The phone decides how far back its history goes. We ask for as much as it gives. What it does not give can only come from a backup.

### Sending files

- **Three ways in, one way on:** paste, choose, or drag onto the chat. While files hang over the window, it shows where they will go.
  All three lead to the same look before sending.
- **Any kind of file, and many at once, also mixed.** Photos and videos show a picture; everything else shows an icon for its
  kind, the name and the size. A PDF shows its first page only if the system can make that picture for us.
- **The look before sending:** a strip with all files; add more, take one out, change the order, a caption for each. A photo can be sent
  as a file, in its full quality. Enter sends, Esc asks before it throws away more than one file.
- **After sending:** several photos in a row form one group in the chat. Each file has its own progress, cancel, and try again. One that
  fails does not stop the others, and the chat can be used all the time.
- **Said before sending, not after:** too large, empty, a folder, or a file that cannot be read.
- Files are read in pieces, never whole into memory. Twenty files of 100 MB each must not make the window stutter.
- A received file opens in the system's own program, can be saved elsewhere or shown in its folder. A program or script never
  starts with a click on it: it can only be saved or shown in its folder.

### Search inside one chat

Ctrl+F or the magnifier in the head of a chat opens a field there. It searches **only this chat, and all of it**, also what is not
loaded. The hits are marked in the messages, with "3 of 27" and arrows (also Enter and Shift+Enter) to go to the next and the one
before. Esc closes it, and the chat is where it was. Ctrl+K stays the search in everything. First hits in under 100 ms, also in the
chat with 300,000 messages.

### Settings

One page, opened by a gear at the bottom left or Ctrl+comma. Every change works at once; there is no button to save.

| Part | What one can set |
|---|---|
| Look | Theme, size of the text, motion: full, reduced, off |
| Notifications | On or off, with or without the text of the message, sound |
| Chats | Enter sends or makes a new line, read receipts, which media load by themselves and up to which size |
| Storage | How much space chats and media need, where they are, and a way to remove downloaded media |
| Start | Start with the computer. Later, when Blood can do a tray icon: keep running when the window is closed |
| Account | The linked phone, and unlink |
| About | Version, licences, credits, "unofficial" |

Only what works is shown. In the demo that is the look, the size of the text, Enter, and About.

### Motion (the owner's wish)

**Using the app should feel great: smooth, clean and alive.** Motion shows where something comes from and where it goes. It is
never decoration that a person has to wait for.

| Where | What moves |
|---|---|
| New message | Rises softly into its place, and the others make room |
| Sending | The bubble leaves the text field and lands in the chat. Ticks change softly |
| Reaction | Pops up with a small bounce, the count changes in place |
| Chat list | A chat with a new message slides to the top, the others move aside |
| Opening a chat | The marked row glides to the new chat. **The messages are there at once** |
| Photo | Grows out of its bubble to full size, and back into it |
| Emoji, menus, hints | Open from the button that was pressed, close faster than they open |
| Going to a message | The list glides there when it is near. The message lights up for a moment |
| Themes | The colours blend |
| Signature | One small drop of blood, only in rare moments, such as a linked phone. Never while writing |

Rules:

- **Motion never delays anything.** Typing, clicking and opening a chat take effect at once, and every movement can be interrupted.
- **Short:** about 100 to 250 ms. Something done a hundred times a day moves the least.
- **Springs from Blood's own motion system**, with three named settings in one file (quick, soft, bouncy). No number elsewhere.
- **Every frame in time:** no frame over 16 ms on a computer with a graphics card, also with 2 million messages and while history
  loads. Many messages at once appear without a show.
- **At rest nothing runs:** no endless movement in the window, so the idle CPU stays close to 0.
- **The system's "reduce motion" setting counts**, and the app has its own switch: full, reduced, off.

## Not in version 1

The order of everything, version by version: [the roadmap](../../roadmap.md).

Recording voice notes and playing them in the app (Blood has no Opus codec), sending stickers, video playback inside the
app, status, channels, communities, managing groups and calls. They follow later in roughly that order; calls
last, if at all. Closing the window quits the app; running on in the
system tray comes later, because Blood's window library has no tray support.

## Never

- No bulk or scheduled messages, no scraping, no bot interface.
- View-once messages are not saved.
- No telemetry.
- No Meta logo, icon, sound or artwork. The layout and behaviour feel familiar; the icons, colours, wallpaper and
  sounds are our own.

## Risks the user must know

- WhatsApp does not approve unofficial clients and may restrict or ban an account. The readme and the login screen
  say so. Automatic tests never use a real account; a real one is linked by hand only, by a person who
  accepts that risk.
- Our encryption code is new and has had no outside audit. The readme says so until that changes. An
  independent internal security review must pass before the first release.
- WhatsApp can demand a passkey when linking. A client like ours cannot answer that without a large extra piece of
  work, so version 1 shows a clear "not supported for this account yet" screen. We do not know how many accounts this
  hits; the first real account tells us.
- Blood is pre-alpha and breaks compatibility between releases. We pin one exact version and upgrade on purpose.

## Approaches considered

| Approach | For | Against |
|---|---|---|
| A. Wrap WhatsApp Web in a window | Little work | Keeps the memory problem, hardly any Blood |
| B. Blood window on top of whatsmeow or whatsapp-rust, linked as a library | The protocol is ready on day one | The hard half is not Blood; two toolchains; no real test of the language |
| **C. Port the needed protocol parts to Blood** | One small native program, a real test of Blood | The most work, and we must follow protocol changes ourselves |

**Chosen by the owner: C.** If the spike below fails for a reason Blood cannot solve soon, B is the fallback, and the
owner decides.

## Sources and licence

| Part | Ported from | Their licence |
|---|---|---|
| Connection, login, messages, groups, sync, media | [whatsmeow](https://github.com/tulir/whatsmeow) | MPL-2.0 |
| End-to-end encryption | Not ported: written from [Signal's specifications](https://signal.org/docs/) | Public domain |
| Second opinion for encryption tests | [libsignal-protocol-go](https://github.com/tulir/libsignal-protocol-go) | GPL-3.0 |
| App features, screen behaviour, demo mode idea | [Whats4Linux](https://github.com/lugvitc/whats4linux) | AGPL-3.0 |

### The app and its libraries (decided by the owner)

One repository, two folders. **The folder decides the licence:**

| Folder | What | Licence |
|---|---|---|
| `pkg/` | The app: `model`, `demo`, `store`, `app` | AGPL-3.0: every version of the app stays open source |
| `libs/` | Libraries that work without our app, for any Blood program | open, see below |

| Library | Job | Licence |
|---|---|---|
| `wb_protocol` | WhatsApp's protocol: the parts `wire`, `proto` and `client` below | MPL-2.0, like whatsmeow |
| `wb_signal` | Message encryption: the parts `crypto` and `signal` below | MIT, with the notices of files taken from Blood (MIT) or curve25519-dalek (BSD-3-Clause) |
| `wb_qr` | QR codes | MIT |
| `wb_desktop` | Notifications, file picker and what else Blood lacks on a desktop | MIT |

Rules:

- A library never depends on anything in `pkg/`, and has its own readme, tests and `LICENSE` file.
- **No code from whatsapp-rust's `wacore/libsignal`.** It is marked MIT, but until commit `1017f263` (2026-11-05) it held
  Signal's own AGPL files, and how they were replaced is not written down. So we do not build on it.
- **A library never contains code from Whats4Linux (AGPL) or libsignal-protocol-go (GPL).** Testing against them is fine. The
  app may port code from Whats4Linux, with its notice.
- A ported file keeps the other project's notice and licence at its top and names the source file and commit.
- `tools/fakeserver` uses the GPL library, so it is GPL-3.0. It is a test tool and no part of the app.
- Libraries stay in this repository. Blood can load one from a subfolder, so others can use them from here. One moves to its
  own repository only when it needs its own releases or has its own contributors.

## How it is built

**Everything we write for the app is Blood: no C file of ours.** Test tools may use other languages. Two things below us are
not Blood, and we cannot change that: Blood's window library contains C code to talk to each system's graphics, and on
Linux it uses `wgpu-native`, which is written in Rust.

One program, one process. Each part is a Blood package with one job, and can be tested without the others.

| Part | Job | Depends on |
|---|---|---|
| `crypto` | One small interface to all encryption, plus the pieces Blood lacks: AES-CBC and WhatsApp's key signatures | Blood's `std.crypto` |
| `signal` | One-to-one and group message encryption | `crypto`, a key store interface |
| `wire` | WhatsApp's binary node format and the encrypted connection | `crypto`, Blood's websocket client and its own TLS (`tls.Unaudited`) |
| `proto` | Message types generated from the `.proto` files in whatsmeow, after a conversion step (see the gaps below) | Blood's `proto` |
| `client` | Login, keys, send, receive, receipts, groups, history, media | all of the above |
| `store` | Chats, messages, keys and settings on disk | Blood's SQLite (`bsqlite`) |
| `model` | What the window shows, as plain data; takes typed events | nothing |
| `demo` | A stand-in for `client` with made-up chats | `model` |
| `app` | The window | `model`, Blood's `ui` |

Rules:

- **The window never touches the network or the disk.** `client` and `demo` send the same typed events; the window
  applies them and sends commands back.
- **The name is set in one place.** The data folder and the application id are neutral (`wb-desktop`), so a rename
  keeps everybody's chats.
- **Ported code stays recognisable.** Same split and function names as the source where that is reasonable, so later
  upstream fixes are easy to follow.

### Encryption

- **All of it is Blood** (decided by the owner): SHA-2, HMAC, HKDF, AES-GCM, X25519 and the random numbers come from Blood's
  standard library, TLS from Blood's `tls` package.
- Two pieces are missing and we write them in Blood: AES-256-CBC, and XEdDSA, the signatures WhatsApp uses. They are the
  most delicate code we have: they must not leak a key through timing, and they get their own security review.
- **The price:** Blood's encryption and TLS are unaudited, and Blood itself says not to use them in production. Their code is
  written to avoid timing leaks and Blood's CI checks for them, but nobody independent has confirmed it. The readme says
  this plainly.
- Everything goes through our one `crypto` interface. If a serious problem turns up, an audited library can take over
  without changing the rest of the app.
- Every function is checked against published test vectors, and against results produced by AWS-LC, whatsapp-rust and
  libsignal-protocol-go. These are test tools only and are not part of the app. Tests also feed in damaged messages, repeated messages and messages in the wrong order.

### Local data

- One SQLite file in the user's data folder, readable only by that user.
- Version 1 does not encrypt the file. The readme says so. Keeping its key in the system keychain comes later; Blood
  supports that only on macOS today.
- The keys in that file are sealed (ChaCha20-Poly1305) under one key in a file of its own, in another folder that only the user can
  read. So a copy of the database alone, in a backup for example, is not enough to read along or to write in the user's name. Once a
  day, at the start or in a quiet moment, everything is sealed again under a new key and the old one is removed, so what the database
  leaves behind in its file is unreadable too. If the key is lost, the messages stay and the phone has to be linked again.
- What that does not help against: a program that runs as the same user, somebody who has both files, and an SSD that keeps the bytes
  of a removed file for a while. The messages themselves are not sealed.
- Keys are saved before a message is acknowledged or sent, so a crash cannot break a chat's encryption.
- Logs never contain message text, names, phone numbers, ids or keys. A line can only be made of our own words, words of the protocol and
  small numbers. The log lies beside the key, has at most about 600 KB and is never sent anywhere.
- On Windows the folders have to lie in the person's own profile (`LOCALAPPDATA`, which is not copied to other computers): a new folder gets the
  rights of the one above it.
- "Unlink and delete everything here" tells WhatsApp when it can, and deletes keys, log and chats in any case, also without a network. Then
  the person is told to remove this computer on the phone too.
- A client can be told to only read. Then it has a list of what it may send: answers that the encryption and the server need. Everything else
  is held back in the protocol itself, whatever the window asks for.

### The account in the window

- `--account` starts the window with the real client, and everything else is the demo. They share no file and no folder: the demo lies in the folder
  for the cache, an account in `account` in the folder for data. A constant in `pkg/wb_app/account.blood` says whether this version can link at all.
  While it is off, the program says that it is only a demo.
- Nothing is connected before a person has read what can happen and clicked. That yes is for one start and is never saved.
- A client that only reads has no button that writes, and the window asks it for nothing that others could notice.
- The window and the client share one store on one thread each. The window goes first: the client gives the store back after each step.
- Messages whose time is over are not shown, by the clock of this computer. They are deleted only by the time of the server, so a wrong clock
  here costs nothing.

### When something goes wrong

- Connection lost: reconnect with growing pauses, keep unsent messages queued. After three seconds without a connection the window says so, in the
  list of chats and on the page with the code. When it keeps breaking, it says when the next try is, and a button tries at once.
- A message cannot be decrypted: ask the sender's phone to resend, and show "Waiting for this message".
- Logged out from the phone: say so above the chats, which stay readable. The person chooses: link again, or delete everything here. Nothing is
  deleted without the question.
- The file with the chats is damaged: the client does not start, and the person can delete everything here and link again.
- Started twice with the same chats: one file has one window. On Windows the second start brings the first window to the front, elsewhere it
  says that Whatsblood is open already. The system holds the lock, so a crash keeps nobody out.
- The folder for the files of the chats (`<store>-files`) is itself a link, or belongs to another user: the program does not start and says why in
  a window, with the path. The folders above it may be links, and OneDrive may keep them. To keep the files on another disk, put the whole store there with `--store`.
- The folder of an account holds the keys, so it is stricter: it may be a link, but the place behind it has to belong to the person and nobody else
  may write there. If it cannot be made, or others can write in it, the program does not start and says why. If its disk knows no rights and others can read it, the page before the code says that
  others can read the chats, and the person decides.
- WhatsApp rejects our version: show a clear message with a link to the releases page; do not retry in a loop.

### What Blood lacks for us

Found in the 0.0.30 source:

| Gap | What we do |
|---|---|
| The `.proto` generator accepts only the proto3 format; 60 of whatsmeow's 63 files are proto2, the main message file included | A conversion step of our own, **needed before the spike**; the spike uses a hand-picked subset |
| No QR code generator | Write a small one |
| No video or Opus support | Use the system's player; a preview for a video we send is made with FFmpeg if it is installed, else a plain one |
| Linux: no notifications, file dialogs, opening of links or pasting of images in `ui.desktop` | Small integrations of our own, in Blood |
| Windows: notifications not supported | Small integration of our own, in Blood |
| Windows is experimental; the window library has not been retested there since a large rewrite | Try a Windows build early, with the first demo window |
| Linux needs `wgpu-native` v29 | We ship it with the app |

General fixes are reported to Blood as issues; the project takes no outside pull requests.

## Order of work

1. **Fake server and login spike.** No phone number is needed.
   - The fake server is a small Go test tool. It plays WhatsApp's server and a phone, and uses the original whatsmeow and
     libsignal-protocol-go code for its side. So our Blood code is checked against a working implementation, not against
     our own assumptions. This tool is kept.
   - The spike client in Blood is throwaway: show a QR code, get linked by the fake phone, receive one text message,
     decrypt it, draw it in a window.
   - One check against the real WhatsApp server, which also needs no account: connect and get as far as the QR code.
   - It ends with a written answer: does Blood carry this, what was missing, how much memory does it use.
2. **Encryption and connection**, test-first, with the vectors above.
3. **Window in demo mode**, in parallel with 2. It needs no account, so the look can be judged early.
4. **Join both:** login, history, text and search, then replies and reactions, groups, media.
5. **Linux release**, then Windows, then macOS (Apple Silicon).
6. **A real account**, linked by hand with the test build that only reads. Only this proves real linking, including whether WhatsApp asks
   for a passkey. No release before it.

Automatic tests run on Linux only for now. After each larger batch there is a Windows build, which the owner tries by hand.
macOS waits until somebody can test it. Windows and Mac downloads start unsigned, so those systems warn on first start.

## Tests

- Unit tests next to each part, run on every change; encryption vectors included. `blood test` skips tests whose result
  cannot have changed, so this stays fast.
- We use what Blood's test tool brings:
  - **Property tests and fuzzing** for everything that reads outside data: the node format, messages, encryption, media.
    Blood makes up the input and shrinks a failure to the smallest example.
  - **Simulated time, network and disk** (`std.sim`): lost connections, reconnects and a crash in the middle of saving, in
    milliseconds and repeatable by a seed.
  - **Model checking** (`verify`) for the few state machines where a rare order of events hurts: linking, reconnecting, and
    the send queue (no message lost, none sent twice).
- The fake server (above) tests `client` without WhatsApp: linking, messages, lost connections, damaged and repeated
  messages.
- Window: demo chats rendered to pictures and compared.
- The real window with the real client against the fake server (`tools/window`): it links by a photo of the screen, and then plays every way a
  connection can end, is killed 50 times while it saves, is cut off while the old chats come, and deletes everything by a real click. The same
  walk, shorter, runs on Windows with every build.
- All speed numbers measured with the 2-million-message set after each larger batch and before every release.
- Before a release: one manual round with a real account.

Nothing of a real account is recorded or committed, also not cleaned. Test data is always made up.

## Calls made by the builder, open to correction

- History as far as the phone sends it. The phone decides how far back that goes; how much really arrives is measured with the
  first real account. Importing a phone backup would be the way to a complete old history. It is not in version 1, and a
  candidate for right after it.
- English first; texts are kept in one place so translations can follow.
- Linux x86-64 first, as an AppImage.
- Reviewed changes go straight to the main branch (decided by the owner); pull requests are for outside contributors.
- Logo: a dripping round chat bubble with a blood drop inside (`assets/icon.svg`).
