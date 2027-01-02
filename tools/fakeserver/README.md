# fakeserver

A stand-in for WhatsApp, for tests without an account. It plays WhatsApp's server, a phone that links a device, and one contact
who writes to it and reads the answers. It is a test tool and no part of the app.

It is built on the original [whatsmeow](https://github.com/tulir/whatsmeow) and
[libsignal-protocol-go](https://github.com/tulir/libsignal-protocol-go), so it judges our client by a working implementation.
Its own tests use whatsmeow as the client, and then our own client, `pkg/wb_live/probe`, which they build with Blood and kill at
any moment. Without Blood on the `PATH` that second part is skipped. It listens on 127.0.0.1 only and never contacts WhatsApp.

```sh
go test ./...
go run . -fault changed-message   # or wrong-root, repeated-message; without -fault it behaves
```

It prints one line of JSON: `ws` is the address for the client, `root_key` the key the client must trust in place of WhatsApp's,
`control` the address for a test script:

| Request | What happens |
|---|---|
| `POST /scan-image` | The phone scans the QR code in this PNG picture |
| `POST /scan` | The same with the text of the QR code |
| `POST /ask-passkey` | The next scan does not link: the server asks for a passkey |
| `POST /phone-cannot-link` | The next scan does not link: the phone is too old |
| `POST /new-codes` | The server wants a new secret in the QR codes that are shown |
| `POST /refuse-login` | What the next logins hear, for example `[{"reason": "405"}]`; `{}` lets the client in and ends the line |
| `POST /clock` | So many seconds the clock of the server is ahead |
| `POST /past` | The phone gives old messages: `{"count": 5000, "chats": 20, "parts": 5}` |
| `POST /pile-up` | Messages that wait for a client that is away: `{"count": 300, "chats": 5}` |
| `POST /community` | From now on there is a community with four groups, and the person is in two of them. Before the first login |
| `POST /restart` | The server asks the client to come again |
| `POST /send` | The contact, Mina, sends this text. It waits until the client confirms it, also over a new login |
| `POST /send-from-phone` | The person writes this text to Mina on the phone, and the linked device hears of it |
| `POST /use-prekeys` | Strangers use up the one-time keys until this many are left, and the client is told |
| `POST /unlink` | The phone removes the linked device |
| `GET /state` | The phase (`waiting`, `qr`, `scanned`, `linked`, `ready`, `closed`), prekeys left, ids sent, delivered and asked for again, texts that Mina received, last error |

A refused request answers 409 with the reason.

## Licence

[GPL-3.0](LICENSE), because it is built on libsignal-protocol-go. `noise.go` is ported from whatsmeow and keeps its MPL-2.0 notice.
