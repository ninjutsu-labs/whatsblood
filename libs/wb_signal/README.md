# wb_signal

Signal's message encryption for any Blood program: X3DH to start a session, the Double Ratchet from then on, sender keys for
groups, and XEdDSA signatures. No network, no disk.

> [!WARNING]
> **Early and unaudited.** Nobody from outside has reviewed this code, nor Blood's own cryptography below it.

```blood
let record = wb_signal.Record.new()
record.add(wb_signal.Session.start(my_identity, their_bundle)?)
match record.seal(my_registration_id, b"hello")? {
    .First(data) => send("pkmsg", data),   // carries the keys that start the session
    .Later(data) => send("msg", data),
}
let text = record.open(their_answer)?
```

| File | What |
|---|---|
| `crypto.blood` | The only file that calls `std.crypto`: swap the implementation here |
| `aes_cbc.blood`, `xeddsa.blood` | What Blood 0.0.30 lacks, written by us |
| `aes.blood`, `curve.blood` | Private functions of Blood's standard library, carried over; in `curve.blood` three types are no longer `Copy` (MIT, notice kept) |
| `messages.blood`, `session.blood` | The messages and sessions, written from [Signal's public specifications](https://signal.org/docs/) |
| `group.blood` | Messages to a group: one key for each device that writes |
| `number.blood` | The security number: 60 digits that two people compare |

**Tested against others:** NIST's examples, Go's AES, and signatures and messages made by libsignal (`vectors_tests.blood`, from
`go run . -print signal` in `tools/fakeserver`). A random network that loses, delays, repeats and changes messages runs in every test;
the long run is `blood test libs/wb_signal/session_tests.blood -k "bad network" --release --seeds 0:6000`.

**Not there yet:** wiping old session keys from memory.
