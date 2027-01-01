# wb_protocol

WhatsApp's web protocol in Blood: the encrypted connection, linking a device, logging in, and reading text messages.
**Early and not audited.** Groups, media and history are still missing.

It has no network, no disk and no clock: bytes and nodes go in, events and nodes to send come out. That way every step can be
tested without a server.

| File | What it does |
|---|---|
| `node.blood` | The binary format of WhatsApp's nodes |
| `noise.blood` | Frames, the Noise handshake and the check of the server's certificate |
| `device.blood` | This device's keys, its QR code, and the check of the phone's answer |
| `client.blood` | What to do with each node: link, log in, upload prekeys, decrypt, confirm |
| `tokens.blood`, `vectors_tests.blood` | Made from whatsmeow by `go run . -print tokens` and `-print nodes` in `tools/fakeserver` |
| `schema/` | The message types we use. `tools/fakeserver` picks them from whatsmeow (`wanted.txt`) into `whatsapp.proto`, and Blood's `bproto` makes the code |

The encryption of messages is in [`wb_signal`](../wb_signal).

## Licence

[MPL-2.0](LICENSE). Ported in part from [whatsmeow](https://github.com/tulir/whatsmeow), the files say from where.
