package main

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/serialize"
	"go.mau.fi/libsignal/session"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/util/keys"
)

var signalSerializer = serialize.NewProtoBufSerializer()

var errBadQR = errors.New("this is not a QR code for linking")

// qrData is what a QR code for linking says.
type qrData struct {
	ref             string
	noise, identity [32]byte
	advSecret       []byte
}

// parseQR reads "https://wa.me/settings/linked_devices#ref,noise,identity,secret,type".
func parseQR(text string) (*qrData, error) {
	if _, after, found := strings.Cut(text, "#"); found {
		text = after
	}
	parts := strings.Split(text, ",")
	if len(parts) != 5 || parts[0] == "" {
		return nil, fmt.Errorf("%w: it has %d parts, not 5", errBadQR, len(parts))
	}
	var raw [3][]byte
	for i, name := range []string{"noise key", "identity key", "secret"} {
		data, err := base64.StdEncoding.DecodeString(parts[i+1])
		if err != nil || len(data) != 32 {
			return nil, fmt.Errorf("%w: the %s is not 32 bytes of base64", errBadQR, name)
		}
		raw[i] = data
	}
	return &qrData{ref: parts[0], noise: [32]byte(raw[0]), identity: [32]byte(raw[1]), advSecret: raw[2]}, nil
}

// phone is the account's main device: it allows a new device by signing it.
type phone struct{ account *keys.KeyPair }

// sign returns the encoded device identity for pair-success, and its details.
func (p *phone) sign(qr *qrData, now time.Time) (signed, details []byte, err error) {
	details, err = proto.Marshal(&waAdv.ADVDeviceIdentity{
		RawID: proto.Uint32(1), Timestamp: proto.Uint64(uint64(now.Unix())), KeyIndex: proto.Uint32(1),
	})
	if err != nil {
		return nil, nil, err
	}
	message := bytes.Join([][]byte{whatsmeow.AdvAccountSignaturePrefix, details, qr.identity[:]}, nil)
	signature := ecc.CalculateSignature(ecc.NewDjbECPrivateKey(*p.account.Priv), message)
	inner, err := proto.Marshal(&waAdv.ADVSignedDeviceIdentity{
		Details: details, AccountSignatureKey: p.account.Pub[:], AccountSignature: signature[:],
	})
	if err != nil {
		return nil, nil, err
	}
	mac := hmac.New(sha256.New, qr.advSecret)
	mac.Write(inner)
	signed, err = proto.Marshal(&waAdv.ADVSignedDeviceIdentityHMAC{Details: inner, HMAC: mac.Sum(nil)})
	return signed, details, err
}

// checkDevice checks the new device's own signature over its identity.
func (p *phone) checkDevice(encoded, details []byte, device [32]byte) error {
	var got waAdv.ADVSignedDeviceIdentity
	if err := proto.Unmarshal(encoded, &got); err != nil {
		return err
	} else if !bytes.Equal(got.GetDetails(), details) {
		return errors.New("the device signed other details than the phone did")
	} else if len(got.GetDeviceSignature()) != 64 {
		return errors.New("the device signature does not have 64 bytes")
	}
	message := bytes.Join([][]byte{whatsmeow.AdvDeviceSignaturePrefix, details, device[:], p.account.Pub[:]}, nil)
	if !ecc.VerifySignature(ecc.NewDjbECPublicKey(device), message, [64]byte(got.GetDeviceSignature())) {
		return errors.New("the device signature is wrong")
	}
	return nil
}

// contact is somebody who writes to the linked device and reads its answers:
// another person, or the phone of the same account.
type contact struct {
	lid, pn types.JID
	name    string
	store   *memStore
	session bool // with the linked device
}

func newContact(lid, pn types.JID, name string, pair *keys.KeyPair) *contact {
	own := identity.NewKeyPair(identity.NewKey(ecc.NewDjbECPublicKey(*pair.Pub)), ecc.NewDjbECPrivateKey(*pair.Priv))
	return &contact{lid: lid, pn: pn, name: name, store: newMemStore(own, 4711)}
}

// startSession uses one of the device's prekeys. Later messages need no more.
func (c *contact) startSession(ctx context.Context, to *protocol.SignalAddress, bundle *prekey.Bundle) error {
	err := session.NewBuilderFromSignal(c.store, to, signalSerializer).ProcessBundle(ctx, bundle)
	c.session = err == nil
	return err
}

// forget drops all that is known about a device.
func (c *contact) forget(device *protocol.SignalAddress) {
	delete(c.store.known, device.String())
	c.session = false
}

// encrypt returns the encrypted message and its type, "pkmsg" or "msg".
func (c *contact) encrypt(ctx context.Context, to *protocol.SignalAddress, message *waE2E.Message) ([]byte, string, error) {
	plain, err := proto.Marshal(message)
	if err != nil {
		return nil, "", err
	}
	const pad = 7 // 1 to 15, each padding byte holds the count
	plain = append(plain, bytes.Repeat([]byte{pad}, pad)...)
	builder := session.NewBuilderFromSignal(c.store, to, signalSerializer)
	out, err := session.NewCipher(builder, to).Encrypt(ctx, plain)
	if err != nil {
		return nil, "", err
	}
	kind := "msg"
	if out.Type() == protocol.PREKEY_TYPE {
		kind = "pkmsg"
	}
	return out.Serialize(), kind, nil
}

// decryptText reads a message in a session that the contact has started.
func (c *contact) decryptText(ctx context.Context, from *protocol.SignalAddress, body []byte, kind string) (string, error) {
	if kind != "msg" {
		return "", fmt.Errorf("the contact cannot read a message of type %q", kind)
	}
	message, err := protocol.NewSignalMessageFromBytes(body, signalSerializer.SignalMessage)
	if err != nil {
		return "", err
	}
	plain, err := session.NewCipher(session.NewBuilderFromSignal(c.store, from, signalSerializer), from).Decrypt(ctx, message)
	if err != nil {
		return "", err
	}
	pad := 0
	if len(plain) > 0 {
		pad = int(plain[len(plain)-1])
	}
	if pad < 1 || pad > 16 || pad > len(plain) {
		return "", errors.New("the message has no valid padding")
	}
	var read waE2E.Message
	if err = proto.Unmarshal(plain[:len(plain)-pad], &read); err != nil {
		return "", err
	}
	return read.GetConversation(), nil
}
