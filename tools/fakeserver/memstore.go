package main

import (
	"context"
	"errors"

	groupRecord "go.mau.fi/libsignal/groups/state/record"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/state/record"
)

var errNotSupported = errors.New("the fake phone only sends first messages to one device")

// memStore is the part of a libsignal store that a sender needs: its own
// identity, and its sessions. It holds no prekeys, because nobody writes to
// the fake phone.
type memStore struct {
	own          *identity.KeyPair
	registration uint32
	known        map[string]*identity.Key
	sessions     map[string]*record.Session
}

func newMemStore(own *identity.KeyPair, registration uint32) *memStore {
	return &memStore{own: own, registration: registration,
		known: map[string]*identity.Key{}, sessions: map[string]*record.Session{}}
}

func (s *memStore) GetIdentityKeyPair() *identity.KeyPair { return s.own }
func (s *memStore) GetLocalRegistrationID() uint32        { return s.registration }

func (s *memStore) SaveIdentity(_ context.Context, a *protocol.SignalAddress, k *identity.Key) error {
	s.known[a.String()] = k
	return nil
}

func (s *memStore) IsTrustedIdentity(_ context.Context, a *protocol.SignalAddress, k *identity.Key) (bool, error) {
	old, ok := s.known[a.String()]
	return !ok || old.Fingerprint() == k.Fingerprint(), nil
}

func (s *memStore) LoadSession(_ context.Context, a *protocol.SignalAddress) (*record.Session, error) {
	if found, ok := s.sessions[a.String()]; ok {
		return found, nil
	}
	return record.NewSession(signalSerializer.Session, signalSerializer.State), nil
}

func (s *memStore) StoreSession(_ context.Context, a *protocol.SignalAddress, r *record.Session) error {
	s.sessions[a.String()] = r
	return nil
}

func (s *memStore) ContainsSession(_ context.Context, a *protocol.SignalAddress) (bool, error) {
	_, ok := s.sessions[a.String()]
	return ok, nil
}

func (s *memStore) DeleteSession(_ context.Context, a *protocol.SignalAddress) error {
	delete(s.sessions, a.String())
	return nil
}

func (s *memStore) DeleteAllSessions(context.Context) error {
	clear(s.sessions)
	return nil
}

func (s *memStore) GetSubDeviceSessions(context.Context, string) ([]uint32, error) { return nil, nil }

func (s *memStore) LoadPreKey(context.Context, uint32) (*record.PreKey, error) {
	return nil, errNotSupported
}
func (s *memStore) StorePreKey(context.Context, uint32, *record.PreKey) error {
	return errNotSupported
}
func (s *memStore) ContainsPreKey(context.Context, uint32) (bool, error) { return false, nil }
func (s *memStore) RemovePreKey(context.Context, uint32) error           { return errNotSupported }

func (s *memStore) LoadSignedPreKey(context.Context, uint32) (*record.SignedPreKey, error) {
	return nil, errNotSupported
}
func (s *memStore) LoadSignedPreKeys(context.Context) ([]*record.SignedPreKey, error) {
	return nil, errNotSupported
}
func (s *memStore) StoreSignedPreKey(context.Context, uint32, *record.SignedPreKey) error {
	return errNotSupported
}
func (s *memStore) ContainsSignedPreKey(context.Context, uint32) (bool, error) { return false, nil }
func (s *memStore) RemoveSignedPreKey(context.Context, uint32) error           { return errNotSupported }

func (s *memStore) StoreSenderKey(context.Context, *protocol.SenderKeyName, *groupRecord.SenderKey) error {
	return errNotSupported
}
func (s *memStore) LoadSenderKey(context.Context, *protocol.SenderKeyName) (*groupRecord.SenderKey, error) {
	return nil, errNotSupported
}
