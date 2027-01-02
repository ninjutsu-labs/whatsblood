package main

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
)

const waitTime = 10 * time.Second

// testRoot is the root key of every server in the tests. whatsmeow keeps the
// key it trusts in a global variable, so it is set once, before all tests.
var testRoot = NewRoot()

func TestMain(m *testing.M) {
	whatsmeow.WACertPubKey = testRoot.Public()
	os.Exit(m.Run())
}

func startServer(t *testing.T, fault Fault) *Server {
	t.Helper()
	log := slog.New(slog.NewTextHandler(t.Output(), nil))
	s, err := NewServer(Options{Root: testRoot, Fault: fault, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// meow is the original whatsmeow as a client of our server.
type meow struct {
	*whatsmeow.Client
	qr       chan string
	ready    chan struct{}
	messages chan string
	out      chan events.ConnectFailureReason // logged out
	lock     sync.Mutex
	unread   int
}

func (m *meow) undecryptable() int {
	m.lock.Lock()
	defer m.lock.Unlock()
	return m.unread
}

// newMeow makes a fresh, unlinked client. It believes it talks to WhatsApp:
// only the network connection leads to our server instead, and it trusts the
// test root key.
func newMeow(t *testing.T, s *Server) *meow {
	t.Helper()
	ctx := context.Background()
	// After the login whatsmeow saves 812 one-time keys, each in a transaction of
	// its own. That makes 3,300 waits for the disk, which took a slow one more
	// than waitTime. Nobody needs this file after a crash, so it does not wait.
	db := "file:" + filepath.Join(t.TempDir(), "client.db") + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(0)"
	file, err := sql.Open("sqlite", db)
	if err != nil {
		t.Fatal(err)
	}
	container := sqlstore.NewWithDB(file, "sqlite", waLog.Noop)
	if err = container.Upgrade(ctx); err != nil {
		t.Fatal(err)
	}

	m := &meow{qr: make(chan string, 10), ready: make(chan struct{}, 10), messages: make(chan string, 10),
		out: make(chan events.ConnectFailureReason, 1)}
	m.Client = whatsmeow.NewClient(container.NewDevice(), waLog.Noop)
	t.Cleanup(func() {
		m.Disconnect()
		_ = container.Close()
		// The client may still be writing, and Close does not wait for that. The folder can only go after it.
		for end := time.Now().Add(waitTime); file.Stats().OpenConnections > 0 && time.Now().Before(end); {
			time.Sleep(time.Millisecond)
		}
	})
	m.EnableAutoReconnect = false
	toServer := func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", s.listen.Addr().String())
	}
	web := &http.Client{Transport: &http.Transport{DialContext: toServer, DialTLSContext: toServer}}
	m.SetWebsocketHTTPClient(web)
	m.SetPreLoginHTTPClient(web)
	m.AddEventHandler(func(event any) {
		switch e := event.(type) {
		case *events.QR:
			m.qr <- e.Codes[0]
		case *events.Connected:
			m.ready <- struct{}{}
		case *events.LoggedOut:
			m.out <- e.Reason
		case *events.Message:
			m.messages <- e.Info.PushName + ": " + e.Message.GetConversation()
		case *events.UndecryptableMessage:
			m.lock.Lock()
			m.unread++
			m.lock.Unlock()
		}
	})
	t.Cleanup(m.Disconnect)
	return m
}

func receive[T any](t *testing.T, what string, from <-chan T) T {
	t.Helper()
	select {
	case got := <-from:
		return got
	case <-time.After(waitTime):
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func waitFor(t *testing.T, s *Server, what string, done func(State) bool) {
	t.Helper()
	for end := time.Now().Add(waitTime); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if done(s.State()) {
			return
		}
	}
	t.Fatalf("timed out waiting for %s, state is %+v", what, s.State())
}

func inPhase(phase string) func(State) bool {
	return func(st State) bool { return st.Phase == phase }
}

// showQR connects a fresh whatsmeow and returns its first QR text.
func showQR(t *testing.T, s *Server, m *meow) string {
	t.Helper()
	if err := m.Connect(); err != nil {
		t.Fatal(err)
	}
	qr := receive(t, "the QR code", m.qr)
	waitFor(t, s, "the QR phase", inPhase("qr"))
	return qr
}

func link(t *testing.T, s *Server) *meow {
	t.Helper()
	m := newMeow(t, s)
	if err := s.Scan(showQR(t, s, m)); err != nil {
		t.Fatal(err)
	}
	receive(t, "the login", m.ready)
	waitFor(t, s, "the ready phase", inPhase("ready"))
	return m
}

func wantError(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("got error %q, want one with %q", fmt.Sprint(err), part)
	}
}
