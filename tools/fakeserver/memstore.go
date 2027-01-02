package main

import (
	"context"
	"errors"

	"go.mau.fi/libsignal/ecc"
	groupRecord "go.mau.fi/libsignal/groups/state/record"
	"go.mau.fi/libsignal/keys/identity"
	"go.mau.fi/libsignal/protocol"
	"go.mau.fi/libsignal/state/record"
	"go.mau.fi/whatsmeow/util/keys"
)

var errNotSupported = errors.New("the fake phone does not do this")

// memStore is a libsignal store in memory: an identity, sessions and prekeys.
type memStore struct {
	own          *identity.KeyPair
	registration uint32
	known        map[string]*identity.Key
	sessions     map[string]*record.Session
	groups       map[string]*groupRecord.SenderKey
	signed       *keys.PreKey
	once         map[uint32]*keys.PreKey
	lastOnce     uint32
}

func newMemStore(own *identity.KeyPair, signed *keys.PreKey, registration uint32) *memStore {
	return &memStore{own: own, registration: registration, signed: signed, once: map[uint32]*keys.PreKey{},
		known: map[string]*identity.Key{}, sessions: map[string]*record.Session{}, groups: map[string]*groupRecord.SenderKey{}}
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

// newPreKey makes a one-time key and remembers it until somebody uses it.
func (s *memStore) newPreKey() *keys.PreKey {
	s.lastOnce++
	key := keys.NewPreKey(s.lastOnce)
	s.once[key.KeyID] = key
	return key
}

func ecPair(k *keys.PreKey) *ecc.ECKeyPair {
	return ecc.NewECKeyPair(ecc.NewDjbECPublicKey(*k.Pub), ecc.NewDjbECPrivateKey(*k.Priv))
}

func (s *memStore) LoadPreKey(_ context.Context, id uint32) (*record.PreKey, error) {
	key, ok := s.once[id]
	if !ok {
		return nil, nil
	}
	return record.NewPreKey(id, ecPair(key), signalSerializer.PreKeyRecord), nil
}
func (s *memStore) StorePreKey(context.Context, uint32, *record.PreKey) error {
	return errNotSupported
}
func (s *memStore) ContainsPreKey(_ context.Context, id uint32) (bool, error) {
	_, ok := s.once[id]
	return ok, nil
}
func (s *memStore) RemovePreKey(_ context.Context, id uint32) error {
	delete(s.once, id)
	return nil
}

func (s *memStore) LoadSignedPreKey(_ context.Context, id uint32) (*record.SignedPreKey, error) {
	if id != s.signed.KeyID {
		return nil, nil
	}
	return record.NewSignedPreKey(id, 0, ecPair(s.signed), *s.signed.Signature, signalSerializer.SignedPreKeyRecord), nil
}
func (s *memStore) LoadSignedPreKeys(context.Context) ([]*record.SignedPreKey, error) {
	return nil, errNotSupported
}
func (s *memStore) StoreSignedPreKey(context.Context, uint32, *record.SignedPreKey) error {
	return errNotSupported
}
func (s *memStore) ContainsSignedPreKey(_ context.Context, id uint32) (bool, error) {
	return id == s.signed.KeyID, nil
}
func (s *memStore) RemoveSignedPreKey(context.Context, uint32) error { return errNotSupported }

func (s *memStore) StoreSenderKey(_ context.Context, name *protocol.SenderKeyName, k *groupRecord.SenderKey) error {
	s.groups[name.GroupID()+" "+name.Sender().String()] = k
	return nil
}
func (s *memStore) LoadSenderKey(_ context.Context, name *protocol.SenderKeyName) (*groupRecord.SenderKey, error) {
	return s.groups[name.GroupID()+" "+name.Sender().String()], nil
}
