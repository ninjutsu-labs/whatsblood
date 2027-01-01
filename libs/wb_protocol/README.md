# wb_protocol

WhatsApp's web protocol in Blood: the encrypted connection, linking a device, logging in, reading and writing text
messages. **Early and not audited.** Groups, media and history are still missing.

It has no network, no disk and no clock: bytes and nodes go in; what to save, what happened and what to send come out. That
way every step can be tested without a server.

| File | What it does |
|---|---|
| `node.blood` | The binary format of WhatsApp's nodes |
| `noise.blood` | Frames, the Noise handshake and the check of the server's certificate |
| `device.blood` | This device's keys, its QR code, and the check of the phone's answer |
| `client.blood` | What to do with each node: link, log in, upload prekeys, keep enough one-time keys |
| `receive.blood` | Decrypt, confirm, ask again |
| `people.blood` | Who wrote it and in which chat; a person's phone number and hidden number (LID) are one |
| `send.blood` | Ask for devices and keys, encrypt for each device, wait for the answer, send again |
| `trust.blood` | Which devices belong to a person, and what happens when their key changes |
| `message.blood` | What a message says: text, quote, edit, delete, reaction |
| `vault.blood` | What the app must save, and in which order |
| `tokens.blood`, `vectors_tests.blood` | Made from whatsmeow by `go run . -print tokens` and `-print nodes` in `tools/fakeserver` |
| `schema/` | The message types we use. `tools/fakeserver` picks them from whatsmeow (`wanted.txt`) into `whatsapp.proto`, and Blood's `bproto` makes the code |

The encryption of messages is in [`wb_signal`](../wb_signal).

## What the app must check

- **Edit and delete** count only from the person who wrote the message. The library says who sent them, and only the app knows
  who wrote the old message.
- **A quote** is a copy made by its sender, and can be wrong on purpose.
- **Messages in your own name** are checked here: the account on the phone must have signed the device that wrote them. The chat
  they belong to is taken from inside the encryption, not from the server.
- **Phone number and LID** come from the server, and nothing proves that they belong together. The first answer stays: when the
  server later names somebody else, the app gets `Moved`, and the chats stay apart.

## Who can read along

A message is encrypted once for each device of both people. The server lists these devices, so a bad server could add one of its
own. Therefore a device gets a message only when the account on its person's phone has signed it. We remember the key of an
account from the first time we see it. When it changes, messages in both directions wait until somebody has said yes
(`Untrusted`, `trust`). A message from a device that shows no such
signature is still shown, with a warning (`Unproven`), because losing it would be worse; that device gets nothing from us. The
very first key has to be believed: only comparing security codes would prove it, and we have no
screen for that yet.

## Messages on their way

`send` saves a message before anything goes out. What the server has not confirmed goes out again after the next login, with the
same id, so nobody sees it twice. The newest 500 are kept after that, because a device may ask for one again: it gets it at
most four times, and only when it belongs to that chat.

## Many nodes in one step

After days offline thousands of messages come at once. `take` handles a node and leaves the step open, `finish` ends it. So
hundreds of messages wait for the disk only once, and nothing is confirmed before all of it is saved.

## Keeping the keys

Each call gives back a `Step`. **The order is a promise:** save its `changes` and what its `events` bring in one transaction, and
only then send its `nodes`. Then a crash at any moment loses no message, shows none twice, and never uses a key twice. To read
the keys back, the app provides the service `Vault`.

**Who can read them:** the keys are not encrypted on disk. The app must make its file readable only by the user. Every program
that runs as the same user can still read it, and so can somebody with the disk in their hands when the disk is not encrypted.
With the keys they can act as this linked device until the phone removes it: read what comes in and write in your name.

**What the system's key store would change:** the file would be encrypted, and its key would lie in the key store. A stolen
disk or a copied backup would then be useless. On macOS the store can also ask before another program gets the key. On Linux and
Windows any program of the same user can usually ask for it too. There it helps against copies of the file, and not against a
bad program that is already running.

## Licence

[MPL-2.0](LICENSE). Ported in part from [whatsmeow](https://github.com/tulir/whatsmeow), the files say from where.
