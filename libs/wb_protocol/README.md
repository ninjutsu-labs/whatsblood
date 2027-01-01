# wb_protocol

WhatsApp's web protocol in Blood: the encrypted connection, linking a device, logging in, and reading text messages.
**Early and not audited.** Groups, media and history are still missing.

It has no network, no disk and no clock: bytes and nodes go in; what to save, what happened and what to send come out. That
way every step can be tested without a server.

| File | What it does |
|---|---|
| `node.blood` | The binary format of WhatsApp's nodes |
| `noise.blood` | Frames, the Noise handshake and the check of the server's certificate |
| `device.blood` | This device's keys, its QR code, and the check of the phone's answer |
| `client.blood` | What to do with each node: link, log in, upload prekeys, decrypt, confirm |
| `vault.blood` | What the app must save, and in which order |
| `tokens.blood`, `vectors_tests.blood` | Made from whatsmeow by `go run . -print tokens` and `-print nodes` in `tools/fakeserver` |
| `schema/` | The message types we use. `tools/fakeserver` picks them from whatsmeow (`wanted.txt`) into `whatsapp.proto`, and Blood's `bproto` makes the code |

The encryption of messages is in [`wb_signal`](../wb_signal).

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
