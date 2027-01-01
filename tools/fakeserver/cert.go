package main

import (
	"time"

	"google.golang.org/protobuf/proto"

	"go.mau.fi/libsignal/ecc"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCert"
	"go.mau.fi/whatsmeow/util/keys"
)

const intermediateSerial, leafSerial = 1, 2

// Root is a test root key. It signs the certificate the server shows in the
// handshake, in the place of WhatsApp's own root key.
type Root struct{ key *keys.KeyPair }

// NewRoot makes a fresh random root key.
func NewRoot() *Root { return &Root{key: keys.NewKeyPair()} }

// Public is the key a client must be told to trust.
func (r *Root) Public() [32]byte { return *r.key.Pub }

// Chain returns the encoded certificate chain for a server key, valid from an
// hour before now to a day after it.
func (r *Root) Chain(serverStatic [32]byte, now time.Time) ([]byte, error) {
	intermediate := keys.NewKeyPair()
	from, to := uint64(now.Add(-time.Hour).Unix()), uint64(now.Add(24*time.Hour).Unix())
	middle, err := signCert(r.key, &waCert.CertChain_NoiseCertificate_Details{
		Serial: proto.Uint32(intermediateSerial), IssuerSerial: proto.Uint32(whatsmeow.WACertIssuerSerial),
		Key: intermediate.Pub[:], NotBefore: &from, NotAfter: &to,
	})
	if err != nil {
		return nil, err
	}
	leaf, err := signCert(intermediate, &waCert.CertChain_NoiseCertificate_Details{
		Serial: proto.Uint32(leafSerial), IssuerSerial: proto.Uint32(intermediateSerial),
		Key: serverStatic[:], NotBefore: &from, NotAfter: &to,
	})
	if err != nil {
		return nil, err
	}
	return proto.Marshal(&waCert.CertChain{Intermediate: middle, Leaf: leaf})
}

func signCert(by *keys.KeyPair, details *waCert.CertChain_NoiseCertificate_Details) (*waCert.CertChain_NoiseCertificate, error) {
	raw, err := proto.Marshal(details)
	if err != nil {
		return nil, err
	}
	signature := ecc.CalculateSignature(ecc.NewDjbECPrivateKey(*by.Priv), raw)
	return &waCert.CertChain_NoiseCertificate{Details: raw, Signature: signature[:]}, nil
}
