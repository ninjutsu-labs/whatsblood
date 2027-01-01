package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/keys/prekey"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/util/optional"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/util/cbcutil"
	"go.mau.fi/whatsmeow/util/keys"
)

// stream gives the same made-up bytes on every run.
func stream(label string, n int) []byte {
	out := make([]byte, 0, n+sha256.Size)
	for i := 0; len(out) < n; i++ {
		block := sha256.Sum256(fmt.Appendf(nil, "%s %d", label, i))
		out = append(out, block[:]...)
	}
	return out[:n]
}

// writeSignalVectors prints test data for libs/wb_signal as Blood code, made by Go's
// AES and by libsignal. Only data leaves this tool, none of their code.
func writeSignalVectors(ctx context.Context, w io.Writer) error {
	fmt.Fprintln(w, "// Made by `go run . -print signal` in tools/fakeserver. Do not edit.")
	fmt.Fprintln(w, "namespace wb_signal")
	fmt.Fprintln(w, "\n/// key, iv, plain text, encrypted text")
	sizes := []int{0, 1, 15, 16, 17, 31, 32, 239, 240, 255, 256, 257, 511, 512, 700}
	fmt.Fprintf(w, "priv const CBC_VECTORS: [[str; 4]; %d] = [\n", len(sizes))
	for _, n := range sizes {
		label := fmt.Sprintf("cbc %d", n)
		key, iv, plain := stream(label+" key", 32), stream(label+" iv", 16), stream(label+" text", n)
		secret, err := cbcutil.Encrypt(key, iv, append([]byte(nil), plain...))
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "    [\"%x\", \"%x\", \"%x\", \"%x\"],\n", key, iv, plain, secret)
	}
	const signatures = 24
	fmt.Fprintln(w, "]\n\n/// private key, public key, message, signature")
	fmt.Fprintf(w, "priv const SIGNATURE_VECTORS: [[str; 4]; %d] = [\n", signatures)
	for i := range signatures {
		label := fmt.Sprintf("sign %d", i)
		pair := ecc.CreateKeyPair(stream(label+" key", 32))
		message := stream(label+" text", i*9)
		signature := ecc.CalculateSignature(pair.PrivateKey(), message)
		private, public := pair.PrivateKey().Serialize(), pair.PublicKey().PublicKey()
		fmt.Fprintf(w, "    [\"%x\", \"%x\", \"%x\", \"%x\"],\n", private, public, message, signature)
	}
	fmt.Fprintln(w, "]")
	return writeSessionVector(ctx, w)
}

// writeSessionVector has libsignal write to a device with known keys: the first
// three messages of a session.
func writeSessionVector(ctx context.Context, w io.Writer) error {
	pair := func(label string) (private, public [32]byte) {
		p := ecc.CreateKeyPair(stream(label, 32))
		return p.PrivateKey().Serialize(), p.PublicKey().PublicKey()
	}
	identityPrivate, identityPublic := pair("session identity")
	signedPrivate, signedPublic := pair("session signed prekey")
	oncePrivate, oncePublic := pair("session prekey")
	signedKey := ecc.NewDjbECPublicKey(signedPublic)
	signature := ecc.CalculateSignature(ecc.NewDjbECPrivateKey(identityPrivate), signedKey.Serialize())
	bundle := prekey.NewBundle(1, 1, optional.NewOptionalUint32(77), 5, ecc.NewDjbECPublicKey(oncePublic), signedKey,
		signature, identity.NewKey(ecc.NewDjbECPublicKey(identityPublic)))
	sender, to := newContact(minaLID, minaPN, "Mina", keys.NewKeyPair()), protocol.NewSignalAddress("device", 1)
	if err := sender.startSession(ctx, to, bundle); err != nil {
		return err
	}
	fmt.Fprintln(w, "\n/// private identity key, private signed prekey 5, private prekey 77, three first messages from libsignal")
	fmt.Fprintln(w, "priv const SESSION_VECTOR: [str; 6] = [")
	for _, key := range [][32]byte{identityPrivate, signedPrivate, oncePrivate} {
		fmt.Fprintf(w, "    \"%x\",\n", key)
	}
	for _, text := range []string{"one", "two", "three"} {
		message, _, err := sender.encrypt(ctx, to, &waE2E.Message{Conversation: &text})
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "    \"%x\",\n", message)
	}
	_, err := fmt.Fprintln(w, "]")
	return err
}
