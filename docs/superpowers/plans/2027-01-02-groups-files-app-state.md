# Groups, files and the state of the chats

**Goal:** the real client can do what the window of 0.1 shows with made-up chats. First everything that only reads, so that a version
that only reads is worth trying. Then everything that writes.
**Design:** [the design](../specs/2027-01-01-whatsblood-design.md). Before this: [keys, text and history](2027-01-01-client-keys-text-receipts-history.md).

## Decisions

1. **Reading comes first** (parts 1 to 4), writing after it (parts 5 to 9). After part 4 the client that only reads shows groups with names,
   pictures and files, and the chats pinned, muted and archived as on the phone.
2. **Each part widens the list of what a client that only reads may send** (`is_harmless`) by exactly what it needs, and the test
   `TestOurClientOnlyReads` with it: `w:g2` only as `get`; `w:sync:app:state` only without a `patch`; nothing else.
3. **Files go past the protocol library.** `libs/wb_protocol` makes the keys, checks and words; `pkg/wb_live` moves the bytes, in pieces of
   64 KB, in the helper that fetches the history today. A file is never in memory as a whole.
4. **Names as in the window's plan.** Commands and events are those of `wb_model`. What is not done yet is missing in `Can`.
5. **Group encryption is written from public descriptions and tested against the original Go code**, like the sessions. No code is taken from
   Signal's own libraries, because of their licence. The state of the chats is ported from whatsmeow (MPL-2.0, as `libs/wb_protocol`).

## What the window gets

| Part | Events | Commands that begin to work |
|---|---|---|
| 1, 2 | `Arrived` in groups, `Chats`, `Info`, notices ("Mina added Vlad") | `AskInfo` |
| 1b | `NewKey` | `Trust` |
| 3 | `FileChanged`, `Progress` | `Retry`, `Cancel` (download) |
| 4 | `Chats`, `Gone`, `Starred` | `AskStarred`, `AskMedia` and `SearchIn` (both from the store alone) |
| 5 | `Ticked`, `Receipts` | `Read`, `AskReceipts` |
| 6 | `Arrived`, `Changed`, `Deleted` | `Send` in groups, `Edit`, `Delete`, `Forward`, `Vote`, `SendPoll`, `SendContact`, `SendPlace`, `Vanish` |
| 7 | `Progress`, `FileChanged` | `Send` with files |
| 8 | `Chats`, `Gone` | `Pin`, `Mute`, `Archive`, `MarkUnread`, `Star`, `ClearChat`, `DeleteChat` |
| 9 | `Info`, `Chats` | `NewChat`, `NewGroup`, `Rename`, `SetPicture`, `AddMembers`, `RemoveMember`, `Leave` |

## Parts

Each part: the fake server first, then a failing test, then the code, breaks on purpose to test the tests, numbers, READY.

### 1. Read in groups

Files: `libs/wb_signal/group.blood`; `receive.blood`, `vault.blood`; fake server: a group with five people, each with two devices.

- [x] `GroupRecord`: take in a sender's key (`learn`), open a message (`open`). Up to 2,000 skipped messages, five older keys of each sender.
      Fails like `SignalError`, and a message that fails changes nothing.
- [x] Messages made by the Go library open, in any order, with losses and repeats; random damage never crashes. The other direction comes
      with part 6, when we write in groups.
- [x] `group/<group>/<device>` in the vault. A key counts only for the device that sent it, and only when that device is proven to be its person's.
- [x] A message without a key is asked for again, as today in a chat of two, and shown once it can be read.
- [x] The sender inside of the message, the one on the envelope and the one of the key are the same, or it is not shown.
- [x] Measured: 5,000 messages of 200 devices in 2.6 seconds, 15 MB.

### 1b. A contact has a new security key

Before anybody tries the client: without it, what comes from a contact with a new phone is missing, in groups too.

- [x] `NewKey` names the person and how many messages wait. It comes when it happens, and after each start as long as nobody has answered.
- [x] `Trust` accepts the key, and the messages that waited are asked for again. The yes stays on this computer: nobody can see it, and a
      client that only reads may do it too. Asking again is a technical answer, as for any message that could not be read.
- [x] Without an answer everything stays as it is. Nothing is ever accepted by itself.
- [x] The messages stay on a list until they are here. So a connection that breaks right after the yes loses none of them.

### 2. Who is in a group

Files: `libs/wb_protocol/groups.blood`; fake server: answers to `w:g2`, and the notices of changes.

- [x] After linking one question for all groups (`participating`), later only for a group that is new or has changed.
- [x] Name, description, members with their role, who may write, the time after which messages go. LID and number of each member are kept with
      the group. They join no chats: only a message that proves genuine does that.
- [x] Notices: made, renamed, joined, added, left, removed, new role, new picture, new settings. Each is a message in the chat, once.
- [x] Communities: their groups appear as normal groups.
- [x] Measured: 300 groups with 200 members each. The list of chats is there before the answer comes. All are saved 0.1 s after the
      login, with 69 MB at most; the next start needs 12 MB.
- [x] An answer that is too large cannot break the line for ever: after three logins without one, each group is asked for alone.

### 3. Get files

Files: `libs/wb_protocol/files.blood` (keys, check, address); `pkg/wb_live/files.blood`; fake server: the file server of the history, with every kind.

- [ ] Picture, video, GIF, sound, voice note, sticker, file: kind, size, name, caption, small picture, length. The small picture shows at once.
- [ ] By itself only what a person sees on the screen: pictures and voice notes in the open chat, never the whole history, and nothing from
      people who are not contacts. Everything else on demand. Two at a time, and the history waits for them.
- [ ] Hash and signature are checked before the file gets its name. Until then it is `<name>.part`, and it goes on where it stopped.
- [ ] Gone from the server: the phone is asked to upload it again (a receipt `server-error` to our own phone, which nobody else sees).
- [ ] The name in the message never decides the path. Our own name on the disk, and the sender's name only when a person saves it.
- [ ] Measured: 1 GB with at most 10 MB more memory.

### 4. The state of the chats, read

Files: `libs/wb_protocol/state.blood` (ported from whatsmeow's `appstate`), `libs/wb_signal/sum.blood` (the sum over all entries).

- [ ] Keys from the phone, sealed in the vault. The five collections, each with version and sum, and the keys for entries that are not here yet.
- [ ] Snapshot and changes; a wrong sum or signature: take the whole collection again once, then stop and say so. Never guess.
- [ ] Contact names, pinned, muted, archived, marked as unread, starred, deleted for me, cleared, deleted chats.
- [ ] A new name or a pin changes the list of chats at once.

**After this part: a version that only reads, to try.**

### 5. Receipts

Part 5 of the plan before, as written there, for groups too: who got it, who has read it.

### 6. Write in groups, and everything that is no file

- [ ] Our own key for each group, given to each device that does not have it. A new one when somebody leaves or is removed.
- [ ] The server's list of members differs from ours: ask for the group again, and give the key to those who are missing.
- [ ] Mention, reaction, edit, delete for all, forward (once, often), poll and votes, contact, place, messages that go after a time.

### 7. Send files

- [ ] Encrypt and upload in pieces, from the file as it was when it was chosen. Changed meanwhile: it fails and says so.
- [ ] Small picture and measures come from the window, which has the picture open anyway. Location and camera data are taken out first.
- [ ] Cancel at any moment. A crash: the upload begins again, the message goes out once.

### 8. Change the state of the chats

- [ ] One change at a time. Somebody else was faster: read theirs, then send ours on top of it.
- [ ] Nothing of this is sent when the client only reads, tested with the list.

### 9. Look after groups

- [ ] Make, rename, describe, picture, add, remove, leave. What the server refuses for one member is said for that member.
- [ ] Leave and delete ask first, in the window.

## Where it can go wrong

- **A group's key from the wrong person** would let somebody write in another's name. Part 1 gets a review of its own.
- **Writing the state wrong** can confuse all devices of the account: the phone may then ask for everything anew or unlink us. So part 8
  comes late, and is tried first with an account that nobody needs. Without such an account it is not tried.
- **Many questions after linking** look like a robot. One question for all groups, pictures of chats only when they are seen.
- **Voice notes and videos**: this plan moves the bytes. Whether they can be played is the window's part.

## Review focus

1. A file with a name such as `..\..\start.bat`, one without a name, and one that says it is a picture and is a program: it lands in our folder under our name.
2. A group message that arrives before its key, or after its sender has left: it is shown late, or a notice says that it is missing.
3. The network goes at 90 % of a big file, or the disk is full: nothing half is shown as whole, and it goes on later.
4. Somebody is removed while we write: they cannot read what comes after it.
5. Two devices pin and archive at the same moment: both changes are there in the end.

## Reviews

One after part 1 (keys of groups), one after part 4 (before anybody tries it), one after part 8.
