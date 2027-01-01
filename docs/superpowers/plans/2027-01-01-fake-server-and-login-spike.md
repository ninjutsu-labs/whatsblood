# Fake server and login spike Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [x]`) syntax for tracking.

**Goal:** Prove that a Blood program can link, receive and decrypt one WhatsApp message and show it in a window, checked against
a fake server built on the original Go code.

**Architecture:** `tools/fakeserver` is a Go program that plays WhatsApp's server and a phone. whatsmeow itself is its first
client, so the server is proven before Blood touches it. `spike/` is a throwaway Blood workspace with its own manifest: a network
task talks to the server and sends plain events to a window. A Go end-to-end command starts both, reads the QR code from a
screenshot, "scans" it and checks what the window shows.

**Tech Stack:** Go 1.27.5, whatsmeow at 64f7de6, go.mau.fi/libsignal v0.2.3; Blood 0.0.30 (`std.crypto`, `tls.Unaudited`),
wgpu-native v29.

**Spec:** `docs/superpowers/specs/2027-01-01-whatsblood-design.md`, "Order of work" step 1.

## Global Constraints

- The fake server listens on 127.0.0.1 only. The client's default root key is WhatsApp's; a test root key is a setting.
- No automatic test contacts WhatsApp. The manual check uses no account and runs a few times at most.
- No company names, personal data, box paths or secrets in files or commits. Test numbers are made up.
- A ported file keeps the source's notice and licence at its top and names the source file and commit.
- No code from Whats4Linux (AGPL) or libsignal-protocol-go (GPL) is copied or translated into Blood. They may be run as judges.
- `spike/` never goes to main. `tools/fakeserver`, `docs/spike-result.md` and `docs/blood-notes.md` do.
- Not ours: root `workspace.blood`, `pkg/wb_model`, `pkg/wb_demo`, `pkg/wb_app`, `Makefile`.

## Facts settled before the plan

- `std.crypto` 0.0.30 offers SHA-256, SHA-512, HMAC, HKDF, AES-256-GCM, X25519 and Ed25519 verification as public functions.
  Random bytes come from `std.sys.Random`.
- Missing in public: AES on single blocks (so no CBC; decryption does not exist at all), scalar times base point with the sign
  kept, and arithmetic modulo the group order (both needed to sign with XEdDSA). The last two exist as private functions in
  `std/crypto/ed25519.blood`, the AES encryption core in `std/crypto/aes.blood`.
- So we copy those private parts (MIT, notice kept) instead of writing new curve code, and write only what is really new: the AES
  inverse cipher, CBC, and the XEdDSA steps around the curve code. No C file of ours.
- For a later swap of the backend: the AWS-LC build Blood pins has all of this on Linux x64, macOS arm64 and Windows x64.
- whatsmeow dials `wss://web.whatsapp.com`. A test passes it an HTTP client whose `DialTLSContext` returns a plain connection to
  127.0.0.1. `whatsmeow.WACertPubKey` is an exported variable, so the test sets the test root key there.

## Review Focus

1. A frame split over several websocket messages, or several frames in one: both are read whole (Task 1, Task 4).
2. A QR text from an older run, or one scanned twice: the phone refuses it with a clear text (Task 2).
3. Messages arriving out of order: decrypted through stored skipped keys; a huge gap is refused (Task 5).
4. The server disappears while the client waits: the client shows "Connection lost" and ends, no hang (Task 6).
5. The server port is already taken: a one-line error and a non-zero exit code (Task 3).

---

### Task 1: Fake server handshake

**Files:** Create `tools/fakeserver/go.mod`, `noise.go` (port of `socket/noisehandshake.go`, server side), `cert.go`, `conn.go`;
Test `noise_test.go`.

**Interfaces, produces:**
- `NewRoot() (*Root, error)`, `(*Root).Public() [32]byte`, `(*Root).Chain(serverStatic [32]byte, now time.Time) ([]byte, error)`
- `acceptNoise(ctx, ws *websocket.Conn, static keys.KeyPair, chain []byte) (*noiseConn, *waWa6.ClientPayload, [32]byte, error)`
- `(*noiseConn).ReadNode(ctx) (*waBinary.Node, error)`, `(*noiseConn).WriteNode(ctx, waBinary.Node) error`

- [x] Failing tests, all with whatsmeow as the client: `TestHandshakeWithWhatsmeow` (server receives a payload with pairing data);
  `TestWrongRootKeyIsRefused` (`Connect` error contains "failed to verify server cert"); `TestChangedClientFinishIsRefused`;
  `TestRepeatedFrameIsRefused` and `TestChangedFrameIsRefused` (`ReadNode` returns `errBadFrame`);
  `TestFramesSplitAndJoined` (one frame in 3 websocket messages, then 2 frames in one).
- [x] Implement, run `go test ./...` in `tools/fakeserver`, expect ok, commit.

### Task 2: Linking and the phone

**Files:** Create `phone.go`, `memstore.go` (libsignal `store.SignalProtocol` in memory), `server.go`; Test `link_test.go`.

**Interfaces, produces:**
- `NewServer(Options) (*Server, error)`; `Options{Root *Root; Addr string; Fault Fault; Log *slog.Logger}`;
  `Fault` is `""`, `"wrong-root"`, `"changed-message"`, `"repeated-message"`
- `(*Server).Scan(qr string) error`, `(*Server).SendText(text string) error`, `(*Server).State() State`
  (`State{Phase string; PreKeys int; Acked, Retried []string}`; phases `waiting`, `qr`, `scanned`, `linked`, `ready`, `closed`)

Server flow: `pair-device` with 6 refs, `Scan` checks ref, noise key and identity key and answers with `pair-success`; the
`pair-device-sign` reply's device signature is verified; stream error 515; the client logs in again and its static noise key must be
the linked one; `success`; prekey count, upload (signed prekey signature verified), `passive`; then messages as `pkmsg`.

- [x] Failing tests: `TestWhatsmeowLinksAndReadsMessage` (event text equals the sent text, server sees the ack);
  `TestChangedMessageIsRefused` and `TestRepeatedMessageIsRefused` (exactly 0 and 1 message events);
  `TestOldQRIsRefused`, `TestSecondScanIsRefused`; `TestLoginWithOtherNoiseKeyIsRefused`.
- [x] Implement, `go test -race ./...` ok, commit.

### Task 3: The command

**Files:** Create `tools/fakeserver/main.go`, `control.go`, `qrimage.go`, `README.md`; Test `control_test.go`.

**Interfaces, produces:** `fakeserver serve [-port N] [-control-port N] [-fault F]` prints one JSON line
`{"ws":"ws://127.0.0.1:N/ws/chat","control":"http://127.0.0.1:M","root_key":"<64 hex>"}`. Control: `POST /scan` (QR text),
`POST /scan-image` (PNG, decoded with gozxing), `POST /send` (text), `GET /state`.

- [x] Failing tests: `TestListensOnLoopbackOnly`, `TestPortTaken` (error names the port), `TestControlScanAndSend`, `TestScanImage`.
- [x] Implement, test, `go vet ./...`, commit.

### Task 4: Blood crypto, frames and nodes

**Files:** Create `spike/workspace.blood`, `spike/package.blood`, `crypto.blood` (the one interface), `aes.blood`
and `ed25519_core.blood` (copied from Blood's std, see the facts), `aes_cbc.blood`, `xeddsa.blood`, `noise.blood`, `frame.blood`, `node.blood`, `tokens.blood` (generated from `binary/token/token.go` by `spike/gen/tokens`), `proto/wa.proto` and its `bproto`
output; tests beside them; `spike/gen/vectors` (Go) writes test vectors made with whatsmeow and libsignal.

**Interfaces, produces:** only through `crypto.blood`: `sha256`, `x25519`, `x25519_public`, `aes_cbc_encrypt`, `aes_cbc_decrypt`, `gcm_seal`,
`gcm_open`, `hmac_sha256`, `random`, `xeddsa_sign`, `xeddsa_verify`, `hkdf`;
`Noise.{start, authenticate, encrypt, decrypt, mix_shared, finish}`; `Framer.{push, next}`; `Node`, `node_encode`, `node_decode`.

- [x] Failing tests against the Go vectors: X25519 (RFC 7748), HKDF (RFC 5869), AES-256-CBC (NIST SP 800-38A F.2.5 and F.2.6, and
  Go for lengths 0 to 300; bad padding is refused); a Blood signature verifies in Go and a Go
  signature verifies in Blood; a changed signature fails; node round trip and byte equality with Go for nibble, hex, JID and list
  forms; truncated node input fails without a trap; frames split and joined.
- [x] No branch or table index depends on a key or on plaintext in `aes_cbc.blood` and `xeddsa.blood`; check under Valgrind with the
  secrets marked, as Blood's CI does, if Valgrind is on the box, else by reading the code. Measure CBC speed.
- [x] Implement, `blood test` and `blood lint` ok, commit.

### Task 5: Blood Signal session

**Files:** Create `spike/signal.blood` (ported from whatsapp-rust, `wacore/libsignal`), `signal_tests.blood`.

**Interfaces, produces:** `Session.from_prekey_message(keys, [u8])`, `mut Session.decrypt([u8]) -> Vec<u8> fails { SignalError }`;
`SignalError` is `BadVersion | BadMac | Duplicate | TooFarAhead | UnknownPreKey | Malformed`.

- [x] Failing tests with Go vectors: first message; second message of the chain; order 1, 3, 2; changed message fails `BadMac`;
  repeated message fails `Duplicate`; a jump over 2000 messages fails `TooFarAhead`.
- [x] Implement, test, commit.

### Task 6: Blood client, QR code and window

**Files:** Create `spike/client.blood`, `qr.blood`, `app.blood`, `main.blood`, `spike/run.sh`, `spike/e2e/main.go`.

**Interfaces, produces:** `spike --url URL --root-key HEX`, defaults WhatsApp's own; `--probe` stops at the QR refs without a window.
Events from network to window: `Qr(str) | Linked | Message(str, str) | Failed(str)`.

- [x] QR test: byte mode, level L, versions 1 to 20; Go decodes the rendered picture back to the text.
- [x] `spike/run.sh` starts the fake server and the spike under Xvfb, scans the QR from a screenshot, sends a text, and passes only
  if the client acknowledged it and the screenshot changed; the picture is looked at by hand.
- [x] The same with each fault: wrong root refused before any key is sent, changed message not shown, repeated message shown once.
- [x] The server is stopped mid-wait: "Connection lost" within 5 seconds.
- [x] Commit.

### Task 7: Real server, measurements, result

- [x] `spike --probe` against WhatsApp, at most 3 runs, no account; write down what came back.
- [x] Measure over 5 runs: PSS 30 seconds after the message is shown, start to window visible, size of the binary.
- [x] `docs/spike-result.md` (for the owner, plain words; what of `std.crypto` was used and anything there that
  looks wrong or unsafe) and `docs/blood-notes.md`.
- [x] Independent review, answer it, READY to the integrator. Reviews are not committed in this repository.

## Where the work left the plan

- Valgrind is not on the computer, so `spike/timing` measures instead whether the time depends on the key.
- The protocol and the QR code went straight into `libs/wb_protocol` and `libs/wb_qr`; only the network and the window are in `spike/`.
- QR codes use level M in all forty sizes, compared with gozxing square by square.
- Memory was measured a second after the last message, not thirty.
- The fake contact also reads answers, which proves our sending side against libsignal.
