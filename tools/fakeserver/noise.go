// Copyright (c) 2025 Tulir Asokan
//
// This Source Code Form is subject to the terms of the Mozilla Public
// License, v. 2.0. If a copy of the MPL was not distributed with this
// file, You can obtain one at http://mozilla.org/MPL/2.0/.
//
// Ported from whatsmeow, socket/noisehandshake.go and handshake.go, commit
// 64f7de68a738bd9960b30bad8072fb460454f478. The original plays the client;
// this file plays the server side of the same handshake.

package main

import (
	"context"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/curve25519"
	"golang.org/x/crypto/hkdf"
	"google.golang.org/protobuf/proto"

	"go.mau.fi/whatsmeow/proto/waWa6"
	"go.mau.fi/whatsmeow/socket"
	"go.mau.fi/whatsmeow/util/gcmutil"
	"go.mau.fi/whatsmeow/util/keys"
)

// errBadHandshake means the client sent a handshake that does not decrypt.
var errBadHandshake = errors.New("handshake refused")

type noiseState struct {
	hash    []byte
	salt    []byte
	key     cipher.AEAD
	counter uint32
}

func newNoiseState(header []byte) (*noiseState, error) {
	start := []byte(socket.NoiseStartPattern) // 32 bytes, used as it is
	key, err := gcmutil.Prepare(start)
	if err != nil {
		return nil, err
	}
	n := &noiseState{hash: start, salt: start, key: key}
	n.authenticate(header)
	return n, nil
}

func (n *noiseState) authenticate(data []byte) {
	h := sha256.New()
	h.Write(n.hash)
	h.Write(data)
	n.hash = h.Sum(nil)
}

func noiseIV(count uint32) []byte {
	iv := make([]byte, 12)
	binary.BigEndian.PutUint32(iv[8:], count)
	return iv
}

func (n *noiseState) encrypt(plaintext []byte) []byte {
	out := n.key.Seal(nil, noiseIV(n.counter), plaintext, n.hash)
	n.counter++
	n.authenticate(out)
	return out
}

func (n *noiseState) decrypt(ciphertext []byte) ([]byte, error) {
	out, err := n.key.Open(nil, noiseIV(n.counter), ciphertext, n.hash)
	if err != nil {
		return nil, err
	}
	n.counter++
	n.authenticate(ciphertext)
	return out, nil
}

func (n *noiseState) expand(data []byte) (first, second []byte, err error) {
	r := hkdf.New(sha256.New, data, n.salt, nil)
	out := make([]byte, 64)
	if _, err = io.ReadFull(r, out); err != nil {
		return nil, nil, err
	}
	return out[:32], out[32:], nil
}

func (n *noiseState) mix(priv, pub [32]byte) error {
	secret, err := curve25519.X25519(priv[:], pub[:])
	if err != nil {
		return err
	}
	salt, key, err := n.expand(secret)
	if err != nil {
		return err
	}
	n.salt, n.counter = salt, 0
	n.key, err = gcmutil.Prepare(key)
	return err
}

// finish returns the two transport ciphers as the server uses them. The first
// half is what the client writes with, so the server reads with it.
func (n *noiseState) finish() (read, write cipher.AEAD, err error) {
	clientWrite, clientRead, err := n.expand(nil)
	if err != nil {
		return nil, nil, err
	}
	if read, err = gcmutil.Prepare(clientWrite); err != nil {
		return nil, nil, err
	}
	write, err = gcmutil.Prepare(clientRead)
	return read, write, err
}

// acceptNoise runs the server side of the handshake. It returns the encrypted
// connection, what the client says about itself, and the client's noise key.
func acceptNoise(ctx context.Context, f *frames, static *keys.KeyPair, chain []byte) (*noiseConn, *waWa6.ClientPayload, [32]byte, error) {
	var clientStatic [32]byte
	fail := func(what string, err error) (*noiseConn, *waWa6.ClientPayload, [32]byte, error) {
		return nil, nil, clientStatic, fmt.Errorf("%w: %s: %w", errBadHandshake, what, err)
	}

	if err := f.readHeader(ctx); err != nil {
		return fail("connection header", err)
	}
	n, err := newNoiseState(socket.WAConnHeader)
	if err != nil {
		return fail("start", err)
	}

	var hello waWa6.HandshakeMessage
	if err = f.readProto(ctx, &hello); err != nil {
		return fail("client hello", err)
	}
	clientEphemeral := hello.GetClientHello().GetEphemeral()
	if len(clientEphemeral) != 32 {
		return fail("client hello", fmt.Errorf("ephemeral key has %d bytes", len(clientEphemeral)))
	}
	n.authenticate(clientEphemeral)

	ephemeral := keys.NewKeyPair()
	n.authenticate(ephemeral.Pub[:])
	if err = n.mix(*ephemeral.Priv, [32]byte(clientEphemeral)); err != nil {
		return fail("ephemeral keys", err)
	}
	encryptedStatic := n.encrypt(static.Pub[:])
	if err = n.mix(*static.Priv, [32]byte(clientEphemeral)); err != nil {
		return fail("server key", err)
	}
	err = f.writeProto(ctx, &waWa6.HandshakeMessage{ServerHello: &waWa6.HandshakeMessage_ServerHello{
		Ephemeral: ephemeral.Pub[:],
		Static:    encryptedStatic,
		Payload:   n.encrypt(chain),
	}})
	if err != nil {
		return fail("server hello", err)
	}

	var finish waWa6.HandshakeMessage
	if err = f.readProto(ctx, &finish); err != nil {
		return fail("client finish", err)
	}
	staticPlain, err := n.decrypt(finish.GetClientFinish().GetStatic())
	if err != nil {
		return fail("client key", err)
	} else if len(staticPlain) != 32 {
		return fail("client key", fmt.Errorf("has %d bytes", len(staticPlain)))
	}
	clientStatic = [32]byte(staticPlain)
	if err = n.mix(*ephemeral.Priv, clientStatic); err != nil {
		return fail("client key", err)
	}
	payloadPlain, err := n.decrypt(finish.GetClientFinish().GetPayload())
	if err != nil {
		return fail("client payload", err)
	}
	var payload waWa6.ClientPayload
	if err = proto.Unmarshal(payloadPlain, &payload); err != nil {
		return fail("client payload", err)
	}
	read, write, err := n.finish()
	if err != nil {
		return fail("finish", err)
	}
	return &noiseConn{frames: f, read: read, write: write}, &payload, clientStatic, nil
}
