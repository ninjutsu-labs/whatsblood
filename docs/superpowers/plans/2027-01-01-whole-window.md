# 0.1 "First Blood": the whole window

**Goal:** everything in [the roadmap's 0.1](../../roadmap.md) works with made-up chats, on Windows and Linux.
**Design:** [the design](../specs/2027-01-01-whatsblood-design.md). The plan says in which order, with which new words in the model, and how
it is proven. Each part ends with a version to try.

## Tried before planning (on a Windows test server, 1 January 2027)

| Question | Answer |
|---|---|
| Can files be dragged onto the window? | **Yes.** `libs/wb_windows` gives Windows a drop target written in Blood. Tested with a real list of files from Windows and the calls that Windows makes, Hebrew and emoji in names too. Not tried yet: a real mouse, and our real window |
| Can video be shown inside the app? | **Yes, on Windows.** Windows decodes MP4 and hands us picture after picture, which we draw ourselves. Speed and memory are not measured yet |
| Can sound be played inside the app? | **Decoding works** for MP4, M4A and MP3. The server has no speakers, so playing has to be heard by a person |
| Voice notes (Ogg with Opus)? | **Not that simple:** Windows refused the file. Next try: take the Ogg file apart in Blood and give the pieces to Windows' Opus decoder. Until that works they open in the system's player |
| Windows without Media Foundation ("N" editions)? | Looked for while running. Missing: the system's player, and the app starts all the same |
| Paste, file dialogs, show in folder, open a link? | `ui.desktop`, a part of Blood, has them for Windows. It reads only PNG pictures from the clipboard; the Print key gives a plain bitmap, so we read that ourselves. On Linux it can do nothing, so `libs/wb_desktop` stays there |
| Notifications on Windows? | `ui.desktop` has none there. To be tried in part 6 |

## Model first

All of it in `wb_model`, saved by `wb_store`, answered by `wb_demo` now and by `wb_live` later. Nobody has real messages saved yet, so
the file may still change freely. But it gets its version number now, so that the way up is tried before it matters.

**A message can also be:** a GIF (video that loops), a sticker, a voice note (sound with its wave), contacts, a place, a poll, or a
notice ("Mina added Vlad"). Every message can be starred, forwarded (once or often), mention people, and have a time at which it goes.

**A file** knows how much of it is there (`done` of `bytes`), and can be waiting, on its way, ready, failed or cancelled.

**A chat** can be pinned, muted until a time, archived, marked as unread, and have a picture and a time after which messages go.
Online, last seen, members and "about" come as events of their own, because they change often or are needed rarely.

| New commands | The answer |
|---|---|
| `Send` (files with a caption each, "as file"), `Cancel`, `Retry` | `Arrived`, then `Progress`, then `Ticked` or `FileChanged` |
| `Edit`, `Delete` (for me or for all), `Forward`, `Star`, `Vote`, `SendPoll`, `SendContact`, `SendPlace` | `Changed`, `Deleted`, `Arrived` |
| `Pin`, `Mute`, `Archive`, `MarkUnread`, `ClearChat`, `DeleteChat`, `Vanish` | `Chats`, `Gone` |
| `NewChat`, `NewGroup`, `Rename`, `SetPicture`, `AddMembers`, `RemoveMember`, `Leave` | `Chats`, `Info` |
| `AskInfo`, `AskReceipts` (who has read it), `AskMedia` (media, links, files of a chat), `AskStarred` | `Info`, `Receipts`, `MediaPage`, `Starred` |
| `SearchIn` (one chat) | `FoundIn`: how many, and where |
| `Trust` (a contact's new security key) | `NewKey` comes before it; messages wait until the person says yes |

**What WhatsApp does differently** (from the protocol side; not all of it checked against the real server):

- Edit: own messages only, for about 20 minutes. Delete for all: own ones for about two days, and those of others for an admin. So a message
  says until when.
- Messages that go after a time: only off, 24 hours, 7 days or 90 days.
- A new chat needs a phone number, and the answer can be "not on WhatsApp". Making a group or adding people is answered for each
  person: who is in, who is not, and why. What is refused shows at the field.
- Only admins may change some things of a group, so `Info` says what I may do.
- A mention is a place in the text and a person. So sending, editing, captions and messages that arrive all carry that list.
- A vote always sends the whole choice, also an empty one. A poll says how many one may choose; its options all differ.
- Nobody can be asked who has read a message: we know what came while we were linked. So "read by", "delivered to" and "not known".
- Three pinned chats at most, and archiving takes the pin away. Pin, mute, archive and star may work only some time after linking.
- Each file is a message of its own. Cancel works until the upload is over. After weeks a file can be gone from the server.
- How often a message was forwarded is a number.

**What a backend cannot do yet, it says:** an event `Can` lists what works. The window shows the rest as switched off, with the reason.
So the first test build that only reads needs no window of its own.

## Parts

Each part: model and store with tests, the demo's content, the window, pictures of it on Windows and Linux, numbers, review, READY.

1. **Files,** in two steps: first everything up to sending, to try; then progress, groups of photos and saving. Paste (files, pictures, the Print key), choose, drag in with a sign of where they go. The look before sending: strip, add,
   take out, order, caption for each, "as file". Progress, cancel, try again; the demo plays them, and one fails. Photos in a row form
   one group. Save as, show in folder; programs never start. *Bad input in tests: 30 files, a folder, an empty file, a name with Hebrew or
   200 letters, a file that vanishes before sending, one without permission.*
2. **Viewer.** Left and right, strip of small pictures, sender and time, zoom, save, Esc. Neighbours are loaded ahead. Photos are
   decoded beside the window's thread, also those in the conversation: a large one makes the window wait today. Videos play in it on
   Windows; on Linux they open in the system's player. With it comes the search inside one chat, with marks and "3 of 27".
3. **Messages.** The menu of a message by mouse and by key: reply, react, forward, copy, edit, delete, star, select several. Links, mentions,
   bold, italic, struck, code. All emoji with groups, search, skin tones, last used, also for reactions. Emoji in colour in the
   message field and beside Hebrew and Arabic on Windows. Polls, messages that go after a time.
4. **Media.** GIFs, stickers, sound, voice notes, contacts, places, each with its own look. A place shows its
   coordinates and a button for the browser; a link shows its address. Neither loads anything by itself.
5. **Chats and groups.** Pin, mute, archive, unread, delete, filters, new chat, groups with members, who has read it, info pages with
   all media, links and files. Online and last seen. Starred messages. A contact's new key.
6. **The app.** Settings, size of the text, notifications, everything by keyboard, the screens for linking.
7. **Memory on Windows.** Where the 114 MB are: empty window, demo, big store, with and without emoji. Then what can go.
8. **Motion,** as the design says. Recordings of every movement to look at.

Small things that go along: the order of Hebrew and Latin in the chat list on Windows (part 1, with a picture), a free set of flags
for Windows (part 3).

**Prepared for motion from the start:** every row, bubble and picture keeps the same name while it moves; a panel knows from where it was
opened; the state changes at once and only the drawing follows.

## How it is proven

- **Every button is clicked for real in a test,** and reached by keyboard. A test walks over all buttons of every screen, so a new one without
  a click test is noticed.
- **Every kind of message** is drawn in all three themes, narrow and wide, also with the longest and emptiest content.
- **What only Windows can do** (dragging, clipboard, dialogs, video) is tested on the Windows runner, dragging also with a moving mouse.
- **Numbers that must not get worse:** opening a chat, a frame while scrolling and typing, search, memory, and no work at rest. The
  memory on the Windows runner is written down after every part.
- **A person is needed for:** the sound, and how it feels.

## Review focus

1. A file changes, grows or vanishes between choosing and sending: it says so, the others go on.
2. Many files or a huge one: the window never waits, and no file is read whole into memory.
3. Names and texts of others: they cannot pretend to be another kind of file, leave the folder, or start a program. Signs that turn the
   direction of writing are taken out of names. A saved file gets Windows' mark "from the internet".
4. Files of strangers are an attack: Windows decodes nothing received before a person clicks on it. There are limits for size, width,
   height and time, and a broken file never takes the window down.
5. Deleting, leaving and sending while something else runs: nothing comes back and nothing is sent twice.
6. Old messages in the file when the model grows: they still open.

## Open, for the coordinator

- Flags: a free set is still to be found, and its licence to be checked before it goes in.
- Content of the demo: every picture, sound and video is made by our own scripts.
- On Linux, dragging in and video inside the app are not in 0.1.
