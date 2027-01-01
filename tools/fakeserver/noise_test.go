package main

import (
	"bytes"
	"context"
	"crypto/cipher"
	"encoding/base64"
	"errors"
	"fmt"
	"testing"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	waBinary "go.mau.fi/whatsmeow/binary"
	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/util/keys"
)

func formatQR(q *qrData) string {
	b := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("https://wa.me/settings/linked_devices#%s,%s,%s,%s,1", q.ref, b(q.noise[:]), b(q.identity[:]), b(q.advSecret))
}

func TestHandshakeWithWhatsmeow(t *testing.T) {
	s := startServer(t, NoFault)
	m := newMeow(t, s)
	parsed, err := parseQR(showQR(t, s, m))
	if err != nil {
		t.Fatal(err)
	}
	if parsed.noise != *m.Store.NoiseKey.Pub || parsed.identity != *m.Store.IdentityKey.Pub {
		t.Error("the QR code holds other keys than the client")
	}
}

func TestWrongRootKeyIsRefused(t *testing.T) {
	s := startServer(t, WrongRoot)
	wantError(t, newMeow(t, s).Connect(), "failed to verify server cert")
	if got := s.State().Phase; got != "waiting" {
		t.Errorf("phase is %s, want waiting", got)
	}
}

// rawClient does the client's half of the handshake by hand, so that a test
// can send what no honest client would.
type rawClient struct {
	ws          *websocket.Conn
	read, write cipher.AEAD
}

func dialRaw(t *testing.T, s *Server, tamper func(*waWa6.HandshakeMessage_ClientFinish)) *rawClient {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), waitTime)
	defer cancel()
	ws, _, err := websocket.Dial(ctx, s.URL(), nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ws.CloseNow() })
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	f := &frames{ws: ws}
	n, err := newNoiseState(socket.WAConnHeader)
	check(err)
	ephemeral, static := keys.NewKeyPair(), keys.NewKeyPair()
	n.authenticate(ephemeral.Pub[:])
	hello, err := proto.Marshal(&waWa6.HandshakeMessage{ClientHello: &waWa6.HandshakeMessage_ClientHello{Ephemeral: ephemeral.Pub[:]}})
	check(err)
	check(ws.Write(ctx, websocket.MessageBinary, appendFrame(bytes.Clone(socket.WAConnHeader), hello)))
	var answer waWa6.HandshakeMessage
	check(f.readProto(ctx, &answer))
	server := answer.GetServerHello()
	n.authenticate(server.GetEphemeral())
	check(n.mix(*ephemeral.Priv, [32]byte(server.GetEphemeral())))
	serverStatic, err := n.decrypt(server.GetStatic())
	check(err)
	check(n.mix(*ephemeral.Priv, [32]byte(serverStatic)))
	_, err = n.decrypt(server.GetPayload())
	check(err)
	finish := &waWa6.HandshakeMessage_ClientFinish{Static: n.encrypt(static.Pub[:])}
	check(n.mix(*static.Priv, [32]byte(server.GetEphemeral())))
	identity := keys.NewKeyPair()
	signed := identity.CreateSignedPreKey(1)
	payload, err := proto.Marshal(&waWa6.ClientPayload{DevicePairingData: &waWa6.ClientPayload_DevicePairingRegistrationData{
		ERegid: []byte{0, 0, 0, 1}, EKeytype: []byte{5}, EIdent: identity.Pub[:], ESkeyID: []byte{0, 0, 1},
		ESkeyVal: signed.Pub[:], ESkeySig: signed.Signature[:], BuildHash: make([]byte, 16),
	}})
	check(err)
	finish.Payload = n.encrypt(payload)
	if tamper != nil {
		tamper(finish)
	}
	check(f.writeProto(ctx, &waWa6.HandshakeMessage{ClientFinish: finish}))
	// finish returns the server's view: what the server reads, we write.
	write, read, err := n.finish()
	check(err)
	return &rawClient{ws: ws, read: read, write: write}
}

func (c *rawClient) send(t *testing.T, data []byte) {
	t.Helper()
	if err := c.ws.Write(t.Context(), websocket.MessageBinary, data); err != nil {
		t.Fatal(err)
	}
}

func (c *rawClient) ping(t *testing.T, counter uint32, id string) []byte {
	t.Helper()
	data, err := waBinary.Marshal(waBinary.Node{Tag: "iq", Attrs: waBinary.Attrs{"id": id, "type": "get", "xmlns": "w:p"}})
	if err != nil {
		t.Fatal(err)
	}
	return appendFrame(nil, c.write.Seal(nil, noiseIV(counter), data, nil))
}

func (c *rawClient) conn() *noiseConn {
	return &noiseConn{frames: &frames{ws: c.ws}, read: c.read}
}

func TestChangedClientFinishIsRefused(t *testing.T) {
	for name, tamper := range map[string]func(*waWa6.HandshakeMessage_ClientFinish){
		"client key": func(f *waWa6.HandshakeMessage_ClientFinish) { f.Static[3] ^= 1 },
		"payload":    func(f *waWa6.HandshakeMessage_ClientFinish) { f.Payload[3] ^= 1 },
		"missing":    func(f *waWa6.HandshakeMessage_ClientFinish) { f.Static = nil },
	} {
		t.Run(name, func(t *testing.T) {
			s := startServer(t, NoFault)
			dialRaw(t, s, tamper)
			waitFor(t, s, "the refusal", func(st State) bool { return st.LastError != "" })
			wantError(t, errors.New(s.State().LastError), errBadHandshake.Error())
		})
	}
}

func TestChangedAndRepeatedFramesAreRefused(t *testing.T) {
	for name, second := range map[string]func(c *rawClient, first []byte) []byte{
		"changed":  func(c *rawClient, _ []byte) []byte { f := c.ping(t, 1, "b"); f[len(f)-1] ^= 1; return f },
		"repeated": func(_ *rawClient, first []byte) []byte { return first },
		"skipped":  func(c *rawClient, _ []byte) []byte { return c.ping(t, 2, "c") },
	} {
		t.Run(name, func(t *testing.T) {
			s := startServer(t, NoFault)
			c := dialRaw(t, s, nil)
			first := c.ping(t, 0, "a")
			c.send(t, first)
			c.send(t, second(c, first))
			waitFor(t, s, "the refusal", func(st State) bool { return st.LastError != "" })
			wantError(t, errors.New(s.State().LastError), errBadFrame.Error())
		})
	}
}

func TestFramesSplitAndJoined(t *testing.T) {
	s := startServer(t, NoFault)
	c := dialRaw(t, s, nil)
	one := c.ping(t, 0, "one")
	c.send(t, one[:2]) // not even the whole length
	c.send(t, one[2:9])
	c.send(t, one[9:])
	c.send(t, append(c.ping(t, 1, "two"), c.ping(t, 2, "three")...))
	conn, want := c.conn(), map[string]bool{"one": true, "two": true, "three": true}
	ctx, cancel := context.WithTimeout(t.Context(), waitTime)
	defer cancel()
	for len(want) > 0 {
		node, err := conn.ReadNode(ctx)
		if err != nil {
			t.Fatalf("still waiting for answers to %v: %v", want, err)
		}
		id, _ := node.Attrs["id"].(string)
		delete(want, id)
	}
}
