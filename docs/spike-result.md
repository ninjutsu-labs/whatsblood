# Can Blood carry WhatsApp's protocol?

**Yes.** A client written only in Blood connects, shows the QR code in a window, gets linked, logs in, reads encrypted messages and
answers them. No C and no Go is involved on our side, apart from the graphics library under Blood's window.

Tried on 1 January 2027 with Blood 0.0.30 on Linux.

## What we tried

| Against | Result |
|---|---|
| Our fake server, built on the original Go code of whatsmeow and libsignal | Linked; 100 messages read, and 100 answers read by libsignal |
| A server with another root key | Refused before the client says who it is |
| A message that was changed on the way | Not shown, and asked for again |
| A message that came twice | Shown once |
| A connection that breaks off | Ends cleanly |
| The window, on a virtual screen | The fake phone read the code from a picture of the screen; the messages appeared |
| **WhatsApp's real server**, by hand, once, without an account | TLS, handshake and certificate are good, six QR references arrived, then we hung up |

`spike/run.sh` on the spike branch repeats all but the last one. It takes about 11 seconds, building included.

**Not proven:** linking and messages with the real WhatsApp. That needs a phone number.

## Numbers

| | |
|---|---|
| Memory, whole protocol without a window | 2 MB |
| Memory with the window | 76 to 127 MB over eight runs. Most of it is the software graphics driver of the test computer, 61 MB in the run we looked into; how much counts for us depends on how many programs share it at that moment. Measure again on a real graphics card |
| From the start to the QR code on the screen | 0.11 to 0.19 s, with software graphics |
| From the scan to ready for messages | 0.02 s, with the server on the same computer |
| From the start to the QR codes of the real server | 0.75 s |
| Processor time while nothing happens | none measurable in 2 s |
| Program size | 1.9 MB without a window, 3.5 MB with it, plus the graphics library |
| Decrypting media (AES-256-CBC) | 500 MB/s on one core. Encrypting: 55 MB/s |
| Signatures | 15 µs to sign, 26 µs to check |
| All 46 tests | 2.6 s the first time, 1.5 s after that |

Encrypting is slower because CBC can only do one block at a time and Blood gives packages no access to the processor's AES
instructions. 55 MB/s still sends a 100 MB video in two seconds.

## What was missing in Blood, and what we did

Details and examples are in [blood-notes.md](blood-notes.md).

- **AES decryption and CBC.** Written in Blood in `libs/wb_signal`, on the AES code of Blood's standard library.
- **XEdDSA**, the signatures of Signal. Written from Signal's specification.
- **Signal sessions.** Written from Signal's specifications, in 620 lines.
- **QR codes.** `libs/wb_qr`.
- **proto2.** WhatsApp's message types are proto2 and Blood reads only proto3. We converted by hand the few we need, see below.
- **Waking the window from the network.** Works on Linux through a pair of sockets. Windows needs another way.

## Is the encryption safe?

It is **not audited**, neither ours nor Blood's own, and Blood says so itself. What speaks for it:

- It agrees with others: the AES examples of NIST, Go's AES, and libsignal for signatures and messages in both directions.
- Random tests: 200,000 random inputs to the message reader, 6,000 random bad networks that lose, repeat and swap messages, 30,000
  damaged nodes, 21,000 random splits of the stream, 3,000 random servers. No crash and nothing accepted that should not be.
- Time does not depend on the key: 1,000,000 encryptions and decryptions and 100,000 signatures with a fixed and with random keys,
  eight runs each, look like the control group. This is a measurement and no proof.

**The random tests found a real hole.** X25519 ignores the top bit of a public key. Whoever delivers the message, so WhatsApp's server,
could flip that bit in the first message of a session, and the client took the copy for a new message and showed it twice. Now a key that is not written in its
one normal form is refused, and a test guards it. Keep these random tests.

**The independent review found a second one.** A first message with a new identity key was accepted without a question. So WhatsApp's
server could have written in a contact's name and got our answers, or shown an old first message again under another name. Now such a
message is not shown, and the app is told. **The app must then ask the person**, as WhatsApp does with "security code changed".

From Blood's standard library we use SHA-256, HMAC, HKDF, MD5 (only for a version number that WhatsApp wants as MD5), AES-GCM, X25519,
the comparison in constant time, the random numbers, and the TLS of its `tls` package. We saw nothing wrong in them, but we did not
review them. Blood's X25519 and AES internals are private, so `aes.blood` and `curve.blood` are copies. The only change
in the code itself: three types in `curve.blood` can no longer be copied by accident. **When Blood fixes something there, we must copy it again.**

## What the spike does not do

No groups, no media, no history, no receipts for reading. Sessions and keys are only in memory. Message keys are cleared after use,
but not every key everywhere. It uploads prekeys at login and never again in between.
The same device
under its phone number and under its hidden number (LID) counts as two, and the second is refused; the app must learn which belong
together. When a receipt gets lost and the message comes again, the sender never sees "delivered". It answers in a session but cannot
start one.

## History

The phone sends the history after linking. What the client can ask for, from whatsmeow's code (not tried yet):

- When linking: how many days and how many megabytes of full history, how many days of recent messages, how many messages per chat at
  first, and whether to get everything (`requireFullSync`). whatsmeow asks for 10 GB of storage and not for everything.
- Later: older messages of one chat, going back from a message we know, about 50 at a time. The phone must be online.

It arrives in parts: first the newest messages of all chats, then the rest. So the app can show chats early. Each part must be read as
a stream, saved in batches, and carried on after a restart.

## What a proto2 converter must do

whatsmeow has 63 `.proto` files. For all of them a converter must:

- Turn `required` (180 times) into `optional`, and keep every `optional`: "not there" and "zero" mean different things to WhatsApp.
- Give an enum that does not start at 0 (43 of 340) a zero value, or use `int32`. We used `int32` everywhere, so that an unknown value
  survives.
- Write out `[packed = false]` for repeated numbers without `packed` (14 times): proto2 and proto3 have opposite defaults.
- Move the one `default =` into code.
- There are no groups and no extensions, so nothing else is in the way.

## What to do differently in the app

- Keep the protocol free of network, clock and disk, as it is now. That is why it can be tested in a second.
- One thread for the network, one for the database, and only finished events to the window.
- Save the changed session **before** the message is confirmed to the server. Otherwise a crash loses the message.
- Keep the fake server as the judge, and teach it groups, media and history **before** the app learns them.
- Watch for WhatsApp's new handshake: its message types already name post-quantum versions. whatsmeow still uses the old one, and it
  worked with the real server today. When WhatsApp drops it, whatsmeow will show how.
- Try the media server with Blood early. Blood's TLS speaks only version 1.3. The server does too, which we checked with OpenSSL.
