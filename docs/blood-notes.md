# Notes on Blood

Gaps and surprises we met, with our way round. Found with Blood 0.0.30 unless it says otherwise. Check them at every upgrade: when one is
gone, the way round can go too.

## Encryption

**No AES instructions for packages.** `@intrinsic` is allowed only inside the standard library, and 0.0.30 has no public function for an
AES round. So AES in a package runs in plain code: 55 MB/s for CBC encryption.
Way round: eight blocks at a time where the mode allows it, which makes decryption 500 MB/s. Wait for `simd_aes_round`; it is in Blood's
source after 0.0.30.

**No AES decryption and no CBC.** `std.crypto` has AES only as GCM. Way round: `libs/wb_signal/aes_cbc.blood`.

**X25519 and AES internals are private.** Ed25519 arithmetic for XEdDSA needs the field and curve functions that `std.crypto` keeps to
itself. Way round: `aes.blood` and `curve.blood` in `libs/wb_signal` are copies with their notice; in `curve.blood` three types are no
longer `Copy`. Compare them with the original at every upgrade.

## Protocol buffers

**Only proto3.** `bproto` answers a proto2 file with "only proto3 schemas are supported". Way round: `tools/fakeserver/wanted.txt` names the
fields we use, and the tool writes them as proto3 into `libs/wb_protocol/schema/whatsapp.proto`. To change it: edit the list, then in
`tools/fakeserver` run `go run . -print proto` and `go run . -print proto-vectors` into the two files the Go test names, then `bproto`.

## Window

**Another thread cannot wake the window directly.** `Window.post_event` is described as thread-safe, but the service behind it is not
marked `shareable`:

```blood
let net = fork { ui.WindowHost.post_event(window, 1, 0, 0, 0) }   // refused: worker_violation
```

Way round: `std.sys.Unix.pair_nonblocking()`, `sh.watch_fd(…)` on one end, and the thread writes one byte to the other. Empty the
socket first and the channel second, or an event can be missed. `watch_fd` does not work on Windows.

## Tests

**Tests that draw from a `std.Tape` run only in the slow VM.** A test over a whole session took 28 seconds there. Way round: when a test
needs only random numbers, take `seed: u64` and make them yourself. It runs natively, 0.1 seconds.

**`--fuzz` refuses a test that uses the real random numbers** ("host effects require native execution"). Way round:
`--release --seeds 0:3000`.

**`--fuzz` wants one file and one test:** `blood test FILE -k "part of the name" --fuzz 30s`.

## Packages

- A package with an `entry` cannot be a dependency. Shared code goes into a package of its own.
- The rights of indirect dependencies (`grants`) may stand only in the root file, not in the member that needs them.
- A program that uses `http`, also just for a websocket, must allow it `.Process` and `.Scheduler` too.
- Members of a workspace must lie inside its folder.

## Language

- A closure that captures something cannot be kept in a variable. Write a function.
- `xs.remove(i)` and `map.get(k)` fail with `NotFound` instead of giving an `Option`. `map.get(k) ?? other` reads well.
- `///` is only for declarations. In front of a parameter it is an error, use `//`.
