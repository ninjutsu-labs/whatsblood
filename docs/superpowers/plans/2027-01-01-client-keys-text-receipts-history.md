# Client: stay linked, text, receipts, history

**Goal:** `libs/wb_protocol` stays linked after a restart, receives and sends text in direct chats, shows ticks, and reads the history
in small steps. All of it proven against the fake server.

**Spec:** [the design](../specs/2027-01-01-whatsblood-design.md). What we know so far: [spike-result.md](../../spike-result.md).

**Not in this plan:** groups, media files, contact names and archived chats from WhatsApp's "app state", typing, polls. Group messages
keep the event `Unsupported`. Groups and media come next, and both build on tasks 1 to 4.

## Rules for every task

- The library touches no network, no disk and no clock. The time comes in as a parameter. That is why it can be tested in a second.
- The fake server learns a thing first, with whatsmeow or libsignal as the judge. Then a Blood test that fails, then the code.
- Everything that reads outside data gets a random test. Everything that keeps a promise gets a counter-check: break it, see a test fail.
- The gate in `AGENTS.md` before every hand-over. Made-up people only.

## Decisions

1. **Message types are picked, not converted whole.** All 63 files would become more than a megabyte of Blood code. A list names the
   messages and fields we use. The Go side already holds whatsmeow's compiled types, so `fakeserver -print proto` writes our proto3
   file from the list, and no parser is needed. `required` and `optional` both become `optional`, enums become `int32`, `[packed = false]` is written out.
2. **The library says what to save, the app saves it.** One step gives back three things together: changes, events, nodes.
   **The order is the promise:** the app saves changes and events in one transaction, and only then sends the nodes. So a crash never
   loses a message, and never uses a key twice.
3. **Keys are read from disk when needed**, through a service `Vault`. Thousands of sessions do not belong in memory. A read that
   fails is an error, never "there is no session".
4. **History never lies in memory as a whole.** The encrypted file goes to disk. First pass: check hash and MAC. Then decrypt, unpack and
   read in pieces. Blood unpacks a stream in pieces only for gzip, so `unpack.blood` dresses zlib data up as gzip.
5. **Phone number and hidden number (LID) are one person.** Sessions live under the LID as soon as it is known, as in whatsmeow. Without
   this, a contact's second address is refused today.

## Interfaces

```blood
pub service Vault {
    fn read(key: str) -> Option<Vec<u8>> fails { VaultError };
    fn keys(prefix: str) -> Vec<str> fails { VaultError };   // to delete everything, and for the outbox
}

/// `value` is `.None` when the entry is to be deleted.
pub struct Change { pub key: str, pub value: Option<Vec<u8>> }
pub struct Step { pub changes: Vec<Change>, pub events: Vec<Event>, pub nodes: Vec<Node> }

pub fn Client.open() -> Option<Client> needs { Vault } fails { VaultError }   // `.None`: no device is linked
pub fn Client.on_node(mut c: Client, n: Node, now: i64) -> Step needs { Vault, std.sys.Random } fails { VaultError }
pub fn Client.send(mut c: Client, to: Jid, id: str, body: Outgoing, now: i64) -> Step needs { Vault, std.sys.Random } fails { VaultError }
pub fn Client.mark_read(mut c: Client, chat: Jid, ids: [str], now: i64) -> Step needs { Vault } fails { VaultError }

pub fn Client.history(c: Client) -> Vec<HistoryPart> needs { Vault } fails { VaultError }   // what the phone has announced
pub fn HistoryPart.check(p: HistoryPart) -> HistoryCheck       // first pass: is it the right file?
pub fn HistoryPart.outline(p: HistoryPart) -> HistoryOutline   // second pass: who is who, which chats; `Client.meet` saves that
pub fn HistoryPart.reader(p: HistoryPart) -> HistoryReader     // third pass: the messages; `Client.keep_past` saves some hundred
pub fn Client.part_saved(mut c: Client, p: HistoryPart) -> Step needs { Vault } fails { VaultError }
pub fn Client.part_broken(mut c: Client, p: HistoryPart) -> Step needs { Vault, std.sys.Random } fails { VaultError }   // asks the phone again
```

Keys in the vault: `device`, `session/<address>`, `owner/<identity key>`, `prekey/<number>`, `lid/<number>`, `outbox/<id>`, `history/<id>`,
`name/<address>`, `again/history`.
The device is a protobuf of our own, in `schema/saved.proto`. A session has a short binary format that begins with its version
(`wb_signal`, `Record.save`), because `wb_signal` knows no protobuf schema.

## Tasks

Each ends with the gate, a commit and a working state.

### 1. Message types

Files: `tools/fakeserver/protopick.go`, `tools/fakeserver/wanted.txt`, `schema/whatsapp.proto` (replaces `login.proto`).

- [x] Go test: the committed `whatsapp.proto` is exactly what `-print proto` writes. A name in the list that whatsmeow does not have is an error.
- [x] Go fills every picked field with a value, also 0 and "not there". Blood reads it, writes it, and the bytes are the same.
  The numbers are compared as well: read and written in the same wrong way, the bytes alone would not show it.
- [x] Pick: login, text, quote, reaction, edit, delete, `deviceSentMessage`, the wrappers (disappearing, view once, edited), history.

### 2. Stay linked

Files: `vault.blood`, `schema/saved.proto`, `client.blood`, `device.blood`; fake server: log in again, log out, "few keys left".

- [x] `a client that is closed after every single step goes on as if nothing had happened` (random order of messages, both directions).
- [x] `a crash between saving and sending loses nothing and shows nothing twice`, with a seed that picks the moment.
- [x] `a vault that fails changes nothing and sends nothing`.
- [x] New one-time keys go up when the server says that few are left, and never one that was used.
- [x] In the docs: who can read the keys on disk (any program of the same user), and what a key store of the system would change.
- [x] Logged out by the phone: event `LoggedOut`, all keys are deleted, chats are not touched.

### 3. Receive text completely

Files: `message.blood` (what a message says), `people.blood` (LID and phone number).

- [x] Event `Message` with chat, sender, name, time and a body: text, quote, reaction, edit, delete, or `Unsupported` with the kind.
- [x] My own messages from the phone land in the right chat as mine.
- [x] The same person under both numbers is one chat and one session. A number that suddenly belongs to another LID is not believed silently.
- [x] An edit or a delete counts only when it comes from the author of that message.
- [x] After a person trusts a new identity key, the messages that came with it are asked for again. Today they are lost.

### 4. Send text

Files: `send.blood`; fake server: several devices for each contact, device lists, key bundles, a lost answer.

- [x] Ask for the devices, fetch keys for those without a session, encrypt once for each device and for my own other devices.
- [x] Ticks: `Waiting` until the server confirms, then `Sent`. `Failed` with the reason when it refuses.
- [x] `outbox`: what was not confirmed goes out again after a restart **with the same id**, so nobody sees it twice.
- [x] A device asks for a repeat: encrypt again for that device only, at most four times.
- [x] A contact's new identity key: do not send, give `Untrusted`, go on after `trust`.
- [x] A device that its person's account has not signed gets no message, and may not write one.
- [x] Written without a connection: saved at once.

### 5. Receipts

Files: `receipt.blood`.

- [x] Incoming: delivered and read, one or many ids in one node. A tick never goes back, and only messages that are really mine get one.
- [x] Read on my phone: the count here is what came after that.
- [ ] Outgoing: read, grouped by sender.
- [ ] In groups: when everybody has it, or has read it.
- [ ] The app can switch read receipts off, and then none goes out.

### 5b. Catching up after a pause

Files: `pkg/wb_live`, fake server: thousands of waiting messages, in many chats, mixed with receipts and not in order.

- [x] All of them are saved once, in big steps, and the window learns how far it is.
- [x] A crash in the middle: nothing is missing, nothing is there twice.
- [x] Connecting again with growing pauses, and what was written meanwhile goes out.
- [x] The client stops and waits for a person when it is locked out, unlinked, too old, or refused 15 times in a row.
- [x] Measured with 20,000 messages in 300 chats and the real store: 2.4 s, highest memory 30 MB. `WB_MEASURE=20000 go test -run Measure -v .` in
  `tools/fakeserver` does it again, and reads the file with another SQLite to see that each message is there once and in order.

### 6. History

We ask for the fullest history that whatsmeow knows how to ask for. The docs say what the phone is told.

Files: `unpack.blood` (zlib in pieces), `history.blood`; fake server: a file server on the same port and made-up history of any size.

- [x] `unpack.blood` gives the same bytes as Go for random data, in random pieces. Damaged data is an error and never a crash.
- [x] `HistoryReader` gives at most 500 messages at a time, with chat names, unread counts and the LID list.
- [x] A damaged or shortened file is refused **before** the first message is shown, and the phone is asked to send it again.
- [x] `history/<id>` keeps how far we are. Stopped at any point, it goes on and has every message once.
- [ ] Older messages of one chat on request (`PEER_DATA_OPERATION`, 50 at a time), and "there is nothing older".
- [x] Measured: the memory does not grow with the history. 32 MB with 100,000 messages and with 2 million. Catching up with 20,000 messages needs as
  much, most of it for the database. The hoped-for "less than 10 MB more" than the 12 MB of an idle client is not reached. Numbers in `spike-result.md`.
- [x] The same with 2 million messages in total: time and highest memory.

### 7. Before the first real account

Files: `pkg/wb_live/safe.blood`, `log.blood`, `client.blood` (`read_only`, `is_harmless`).

- [x] Unlink and delete everything here: with a network, without one, and when the server does not answer.
- [x] A client that only reads. A test lists everything it has ever said. What was written before and not sent waits.
- [x] "Delivered" is sent as `inactive`, as whatsmeow does while it is not online, so nobody sees two ticks because of us.
- [x] A log of our own words and counts. It is read and checked after every test with the real client.
- [x] The key for the keys changes while the program runs: after 3 quiet seconds, or without them after two days. 5,000 sessions: 160 ms.
- [ ] Rights of the folder and the lock between two windows, tried on Windows.

## Where it can go wrong

- **A store that saves changes and messages apart** breaks the promise of decision 2. The app needs one call for both.
- **LID and phone number:** the newest and least documented part. We follow whatsmeow, and the real account has the last word.
- ~~The media server may not speak TLS 1.3.~~ It does (one connection on 2027-01-01, no account, no data): X25519 and AES-128-GCM, which
  Blood has too. Blood's own TLS has not been tried with it yet.
- **A real phone may send history in another order** than the fake one. The reader must not count on any order.

## Reviews

One independent review after task 4, because keys and sessions are complete then, and one after task 6.
