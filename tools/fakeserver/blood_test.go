package main

import (
	"bufio"
	"bytes"
	"crypto/sha512"
	"database/sql"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
)

// buildProbe builds pkg/wb_live/probe, our own client without a window, once
// for all tests.
var buildProbe = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "wb-probe-")
	if err != nil {
		return "", err
	}
	path := filepath.Join(dir, "probe")
	build := exec.Command("blood", "build", "wb_live.probe.main", "-o", path)
	build.Dir = filepath.Join("..", "..")
	if out, err := build.CombinedOutput(); err != nil {
		return "", fmt.Errorf("blood build: %w\n%s", err, out)
	}
	return path, nil
})

// probe is one run of our client. Its file outlives it.
type probe struct {
	t     *testing.T
	cmd   *exec.Cmd
	in    io.WriteCloser
	lines chan string
	// What came while a test waited for something else.
	skipped map[string]bool
}

// keysOf is the folder with the key for the keys in this file.
func keysOf(file string) string {
	return filepath.Join(filepath.Dir(file), "keys", filepath.Base(file))
}

func startProbe(t *testing.T, s *Server, file string, more ...string) *probe {
	t.Helper()
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skip("Blood is not installed, so our own client is not tested")
	}
	path, err := buildProbe()
	if err != nil {
		t.Fatal(err)
	}
	root := s.RootKey()
	p := &probe{t: t, lines: make(chan string, 1000), skipped: map[string]bool{}}
	p.cmd = exec.Command(path, "--url", s.URL(), "--root", hex.EncodeToString(root[:]), "--file", file, "--keys", keysOf(file))
	p.cmd.Args = append(p.cmd.Args, more...)
	p.cmd.Stderr = t.Output()
	if p.in, err = p.cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := p.cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = p.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() {
		for scan := bufio.NewScanner(out); scan.Scan(); {
			p.lines <- scan.Text()
		}
		close(p.lines)
	}()
	t.Cleanup(func() {
		p.kill()
		checkLog(t, file)
	})
	return p
}

// A time, and then words, small numbers and little else. What belongs to a
// person has capital letters, long numbers or other signs.
var (
	logLine = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ ([a-zA-Z0-9 ,;:?._-]+)$`)
	private = regexp.MustCompile(`\d{6}|[A-Z]`)
	allowed = strings.NewReplacer("TLS", "")
)

// checkLog reads the log of a client after each test: nothing private is in it.
func checkLog(t *testing.T, file string) {
	for _, name := range []string{"log", "log-old"} {
		data, err := os.ReadFile(filepath.Join(keysOf(file), name))
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(data)) {
			m := logLine.FindStringSubmatch(strings.TrimSuffix(line, "\n"))
			if m == nil || private.MatchString(allowed.Replace(m[1])) {
				t.Errorf("in the log: %q", line)
			}
		}
		if testing.Verbose() {
			t.Logf("the log:\n%s", data)
		}
	}
}

// kill ends the client as a crash would.
func (p *probe) kill() {
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
}

// ends waits for a client that has stopped. It reads its input to the end.
func (p *probe) ends() {
	p.t.Helper()
	_ = p.in.Close()
	if err := p.cmd.Wait(); err != nil {
		p.t.Error(err)
	}
}

// quit ends the client and waits until its process is gone. Only then nobody
// else uses its files: while the client closes its store, it locks out
// everybody, and the server has heard the goodbye long before.
func (p *probe) quit() {
	p.t.Helper()
	p.say("quit")
	timeout := time.After(waitTime)
	for {
		select {
		case _, open := <-p.lines:
			if !open {
				p.ends()
				return
			}
		case <-timeout:
			p.t.Fatal("the client does not end")
		}
	}
}

func (p *probe) say(line string) {
	p.t.Helper()
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		p.t.Fatal(err)
	}
}

// wait reads until a line begins with start, and returns that line.
func (p *probe) wait(start string) string {
	p.t.Helper()
	return p.waitLong(start, waitTime)
}

func (p *probe) waitLong(start string, limit time.Duration) string {
	p.t.Helper()
	timeout := time.After(limit)
	for {
		select {
		case line, open := <-p.lines:
			if !open {
				p.t.Fatalf("the client ended before it said %q", start)
			}
			if strings.HasPrefix(line, start) {
				return line
			}
			p.skipped[line] = true
			p.t.Logf("client: %.100s", line)
		case <-timeout:
			p.t.Fatalf("timed out waiting for %q", start)
		}
	}
}

// hasSaid waits for a whole line, unless it has come before.
func (p *probe) hasSaid(line string) {
	p.t.Helper()
	if !p.skipped[line] {
		p.wait(line)
	}
}

// next gives the next line, whatever it is.
func (p *probe) next() string {
	p.t.Helper()
	select {
	case line, open := <-p.lines:
		if !open {
			p.t.Fatal("the client ended")
		}
		return line
	case <-time.After(waitTime):
		p.t.Fatal("the client says nothing")
	}
	return ""
}

func linkProbe(t *testing.T, s *Server, file string, more ...string) *probe {
	t.Helper()
	p := startProbe(t, s, file, more...)
	code := strings.TrimPrefix(p.wait("codes https"), "codes ")
	waitFor(t, s, "the QR phase", inPhase("qr"))
	if err := s.Scan(code); err != nil {
		t.Fatal(err)
	}
	p.wait("link Link.Connected")
	waitFor(t, s, "the ready phase", inPhase("ready"))
	return p
}

// saved returns the texts of the saved messages.
func saved(t *testing.T, file string) []string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var texts []string
	for line := range strings.Lines(string(data)) {
		if parts := strings.SplitN(strings.TrimSpace(line), " ", 6); len(parts) == 6 && parts[0] == "message" {
			texts = append(texts, parts[5])
		}
	}
	return texts
}

func TestOurClientLinksReadsAndWrites(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	if err := s.SendText("Hello 🩸"); err != nil {
		t.Fatal(err)
	}
	line := p.wait("message")
	if !strings.HasSuffix(line, " Hello 🩸") {
		t.Errorf("got %q", line)
	}
	waitFor(t, s, "the receipt", func(st State) bool { return len(st.Delivered) == 1 })

	// The client sleeps now, for 25 seconds. A command has to wake it.
	time.Sleep(300 * time.Millisecond)
	begin := time.Now()
	p.say("send " + strings.Fields(line)[1] + " MINE1 Hello back")
	waitFor(t, s, "the answer", func(st State) bool { return slices.Equal(st.Received, []string{"Hello back"}) })
	if took := time.Since(begin); took > 5*time.Second {
		t.Errorf("the answer took %s", took)
	}
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
}

// The client is killed again and again while messages come in and go out.
func TestOurClientSurvivesBeingKilled(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	p := linkProbe(t, s, file)
	var want []string
	for i := range 25 {
		for j := range 3 {
			text := fmt.Sprintf("text %d.%d", i, j)
			if err := s.SendText(text); err != nil {
				t.Fatal(err)
			}
			want = append(want, text)
		}
		// Another moment each time: before, while and after the messages are saved and confirmed.
		time.Sleep(time.Duration(i) * 400 * time.Microsecond)
		p.kill()
		p = startProbe(t, s, file)
		if i%5 == 4 {
			p.wait("link Link.Connected")
		}
	}
	waitFor(t, s, "all confirmations", func(State) bool {
		s.lock.Lock()
		defer s.lock.Unlock()
		return len(s.open) == 0
	})
	if got := saved(t, file); !slices.Equal(got, want) {
		t.Errorf("saved %q\nwant  %q", got, want)
	}
	if st := s.State(); len(st.Retried) != 0 {
		t.Errorf("the client could not read %q", st.Retried)
	}
	// Our side of the encryption is still good too.
	p.say("send " + minaLID.String() + " MINE1 still here")
	waitFor(t, s, "the answer", func(st State) bool { return slices.Equal(st.Received, []string{"still here"}) })
}

func TestPhoneUnlinksOurClient(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	p := linkProbe(t, s, file)
	if err := s.SendText("before"); err != nil {
		t.Fatal(err)
	}
	p.wait("message")
	if err := s.Unlink(); err != nil {
		t.Fatal(err)
	}
	p.wait("link Link.LoggedOut")
	// It does not link again by itself. The keys are gone and the chat is still there.
	p.wait("stopped")
	if got := s.State().Phase; got != "waiting" {
		t.Errorf("somebody is there, phase %q", got)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "key ") || !slices.Equal(saved(t, file), []string{"before"}) {
		t.Errorf("the file holds %q", data)
	}
	if left, err := filepath.Glob(filepath.Join(keysOf(file), "key-*")); err != nil || len(left) != 0 {
		t.Errorf("the key is still there: %q, %v", left, err)
	}
}

// nothingLeft looks for anything that a client keeps.
func nothingLeft(t *testing.T, file string) {
	t.Helper()
	for _, pattern := range []string{file + "*", keysOf(file) + "*"} {
		if left, err := filepath.Glob(pattern); err != nil || len(left) != 0 {
			t.Errorf("still there: %q, %v", left, err)
		}
	}
}

// Unlink and delete everything here. The server is told, and the phone with it.
func TestOurClientUnlinksItself(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	if err := s.SendText("secret"); err != nil {
		t.Fatal(err)
	}
	p.wait("message")
	p.say("unlink")
	p.wait("unlinked, the phone knows true")
	p.wait("stopped")
	waitFor(t, s, "the end of the link", inPhase("waiting"))
	p.ends()
	nothingLeft(t, file)
	// The next start begins anew.
	linkProbe(t, s, file)
}

// Before the person has said yes, nothing may connect.
func TestOurClientWaitsForAYes(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	unasked := func(what string) {
		t.Helper()
		before := s.State().Dials
		p := startProbe(t, s, file, "--read-only", "--unasked")
		// Also when the window wants something.
		p.say("people")
		p.wait("to link")
		p.wait("stopped")
		p.ends()
		// Connections are taken in their order. So when this one is counted, those of the client are too.
		last, err := net.Dial("tcp", s.listen.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = last.Close() }()
		waitFor(t, s, "the last connection", func(st State) bool { return st.Dials > before })
		if now := s.State().Dials; now != before+1 {
			t.Errorf("%s: %d connections without a yes", what, now-before-1)
		}
	}
	unasked("a new computer")
	p := startProbe(t, s, file, "--read-only")
	p.wait("codes https")
	waitFor(t, s, "the QR phase", inPhase("qr"))
	p.kill()
	// Until the server has noticed that, it takes the codes of the next client for wrong ones.
	waitFor(t, s, "the client to be gone", inPhase("waiting"))
	if s.State().Dials == 0 {
		t.Error("the server does not count")
	}
	unasked("codes that nobody has used")

	// Linked, it needs no other yes. Afterwards it does.
	linkProbe(t, s, file, "--read-only").kill()
	p = startProbe(t, s, file, "--read-only", "--unasked")
	p.wait("link Link.Connected")
	if err := s.Unlink(); err != nil {
		t.Fatal(err)
	}
	p.wait("link Link.LoggedOut")
	p.wait("stopped")
	p.ends()
	unasked("the phone has ended the link")

	// Who only reads can end it too.
	p = linkProbe(t, s, file, "--read-only")
	p.say("unlink")
	p.wait("unlinked, the phone knows true")
	p.wait("stopped")
	p.ends()
	nothingLeft(t, file)
	unasked("the person has ended the link")
}

// Without a network, and while the client is waiting for the next try.
func TestOurClientUnlinksItselfOffline(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	s.Close()
	p := startProbe(t, s, file)
	p.wait("link Link.Connecting")
	p.wait("link Link.Connecting")
	p.say("unlink")
	p.wait("unlinked, the phone knows false")
	p.wait("stopped")
	p.ends()
	nothingLeft(t, file)
}

// The server hears the wish and says nothing.
func TestOurClientUnlinksItselfWithoutAnAnswer(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	s.Mute()
	p.say("unlink")
	p.waitLong("unlinked, the phone knows false", 15*time.Second)
	p.wait("stopped")
	p.ends()
	nothingLeft(t, file)
}

// onlyReads is all that a client ever says that only reads.
var onlyReads = []string{"ack encrypt", "ack server_sync", "iq get encrypt", "iq get w:g2", "iq set encrypt", "iq set passive", "iq set w:m", "iq set w:sync:app:state", "message text", "receipt hist_sync", "receipt inactive",
	"receipt peer_msg", "receipt sender", "receipt server-error"}

// A client that only reads gets everything, and nobody can see that it is
// there.
func TestOurClientOnlyReads(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	s.SpoilFiles(FileGone)
	past := Past{Count: 2000, Chats: 10, Start: 1_700_000_000}
	if err := s.SendPast(past, 2); err != nil {
		t.Fatal(err)
	}
	if err := s.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	hello := p.wait("message")
	if !strings.HasSuffix(hello, "hello") {
		t.Fatalf("got %q", hello)
	}
	// Not the last one that was sent: meanwhile the phone may have sent a part of the past again.
	if err := s.Send(edit(strings.Fields(hello)[3], "hello again")); err != nil {
		t.Fatal(err)
	}
	text := "from my phone"
	if err := s.SendFromPhone(&waE2E.Message{Conversation: &text}); err != nil {
		t.Fatal(err)
	}
	p.wait("edited")
	p.wait("message")
	p.say("send " + minaLID.String() + " MINE1 I must not say this")
	if line := p.wait("message"); !strings.Contains(line, "MINE1 Ticks.Failed") {
		t.Errorf("got %q", line)
	}
	p.hasSaid("past 100")
	// The state of the chats: the client asks for it, and the phone for a key that is missing.
	if err := s.ChangeState(chats, time.Now(), false, archiveEntry(minaPN, true), unarchiveEntry(true)); err != nil {
		t.Fatal(err)
	}
	if err := s.ShareStateKeys(); err != nil {
		t.Fatal(err)
	}
	p.wait(stateLine(minaLID, false, "0", true, false))
	s.NewStateKey()
	if err := s.ChangeState(chats, time.Now(), false, pinEntry(minaPN, true)); err != nil {
		t.Fatal(err)
	}
	if err := s.TellState(chats); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "the question for the key", func(st State) bool { return len(st.KeysAsked) == 1 })
	if err := s.UsePreKeys(1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "new keys", func(st State) bool { return st.PreKeys > 1 })
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	p = startProbe(t, s, file, "--read-only")
	p.wait("link Link.Connected")
	if err := s.SendText("still there?"); err != nil {
		t.Fatal(err)
	}
	p.wait("message")
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	if got := slices.Sorted(slices.Values(s.State().Kinds)); !slices.Equal(got, onlyReads) {
		t.Errorf("the client has said %q", got)
	}
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// What was written and not sent before stays here, and goes out on the day on
// which the client may write again.
func TestOurClientStopsWriting(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	s.LoseAnswers(1)
	p.say("send " + minaLID.String() + " OLD from before")
	waitFor(t, s, "the message", func(st State) bool { return len(st.Received) == 1 })
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	p = startProbe(t, s, file, "--read-only")
	p.wait("link Link.Connected")
	for range 3 {
		if err := s.SendText("hello"); err != nil {
			t.Fatal(err)
		}
		p.wait("message " + minaLID.String() + " " + minaLID.String())
	}
	if st := s.State(); len(st.Received) != 1 || len(st.Twice) != 0 {
		t.Errorf("the client has written: %+v", st)
	}
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	startProbe(t, s, file).wait("ticked OLD Ticks.Sent")
}

// People leave it open for weeks, so the key is changed while it runs.
func TestOurClientChangesItsKeyWhileItRuns(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	old := ageKey(t, file, 24*time.Hour-2*time.Second)
	p := startProbe(t, s, file)
	p.wait("link Link.Connected")
	begin := time.Now()
	gone := func() bool { _, err := os.Stat(old); return os.IsNotExist(err) }
	// Not while messages come in.
	for time.Since(begin) < 5*time.Second {
		if err := s.SendText("busy"); err != nil {
			t.Fatal(err)
		}
		p.wait("message")
		if gone() {
			t.Fatal("the key was changed in the middle of a conversation")
		}
		time.Sleep(200 * time.Millisecond)
	}
	for begin = time.Now(); !gone(); time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > 10*time.Second {
			t.Fatal("the key is still the old one")
		}
	}
	changed := func() bool {
		log, err := os.ReadFile(filepath.Join(keysOf(file), "log"))
		return err == nil && strings.Contains(string(log), "the key for the keys was changed")
	}
	for begin = time.Now(); !changed(); time.Sleep(20 * time.Millisecond) {
		if time.Since(begin) > waitTime {
			t.Fatal("the log does not say it")
		}
	}
	// It goes on with the new one, now and after the next start.
	for range 2 {
		if err := s.SendText("after"); err != nil {
			t.Fatal(err)
		}
		p.wait("message")
		p.kill()
		waitFor(t, s, "the client to be gone", inPhase("closed"))
		p = startProbe(t, s, file)
		p.wait("link Link.Connected")
	}
}

// securityNumber is what two people compare: made from both keys and numbers.
func securityNumber(a, b *contact) string {
	half := func(c *contact) string {
		key := c.store.own.PublicKey().Serialize()
		data := slices.Concat([]byte{0, 0}, key, []byte(c.pn.User))
		for range 5200 {
			all := sha512.Sum512(append(data, key...))
			data = all[:]
		}
		text := ""
		for i := 0; i < 30; i += 5 {
			text += fmt.Sprintf("%05d", binary.BigEndian.Uint64(append([]byte{0, 0, 0}, data[i:i+5]...))%100_000)
		}
		return text
	}
	return min(half(a), half(b)) + max(half(a), half(b))
}

// Mina has a new phone. What she writes waits for a yes, over a new start too,
// and then it comes. The client may do this also when it only reads.
func TestOurClientReadsANewPhoneAfterAYes(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file, "--read-only")
	say := func(text string) {
		t.Helper()
		if err := s.SendText(text); err != nil {
			t.Fatal(err)
		}
	}
	say("from my old phone")
	p.wait("message")
	if err := s.NewMinaPhone(); err != nil {
		t.Fatal(err)
	}
	who := minaLID.String()
	say("one")
	// The number belongs to the key that waits, and not to the old one.
	digits := securityNumber(s.me, s.mina)
	if line := p.wait("new key " + who + " ~Mina 1"); !strings.HasSuffix(line, " "+digits) {
		t.Errorf("%q, and the number is %s", line, digits)
	}
	say("two")
	p.wait("new key " + who + " ~Mina 2")
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	p = startProbe(t, s, file, "--read-only")
	p.wait("new key " + who + " ~Mina 2")
	p.wait("link Link.Connected")
	p.say("trust 300000000000009@lid") // nobody has asked about this one
	p.say("trust " + who)
	p.wait("new key " + who + " ~Mina 0")
	for _, text := range []string{"one", "two"} {
		if line := p.wait("message"); !strings.HasSuffix(line, text) {
			t.Errorf("%q, want %q", line, text)
		}
	}
	say("three")
	if line := p.wait("message"); !strings.HasSuffix(line, "three") {
		t.Errorf("%q", line)
	}
}

// Ticks, and what was read on the phone, with the real store.
func TestOurClientHearsReceipts(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"))
	for i := range 3 {
		p.say(fmt.Sprintf("send %s M%d text", minaLID, i))
		p.wait(fmt.Sprintf("ticked M%d Ticks.Sent", i))
	}
	tell := func(kind string, mine bool, ids ...string) {
		if err := s.SendReceipt(kind, mine, ids...); err != nil {
			t.Fatal(err)
		}
	}
	tell("", false, "M0")
	p.wait("ticked M0 Ticks.Delivered")
	tell("read", false, "M0", "M1", "M2")
	for i := range 3 {
		p.wait(fmt.Sprintf("ticked M%d Ticks.Read", i))
	}
	for range 3 {
		if err := s.SendText("hello"); err != nil {
			t.Fatal(err)
		}
		p.wait("message")
	}
	sent := s.State().Sent
	tell("read-self", true, sent[len(sent)-2])
	p.wait("unread " + minaLID.String() + " 1")
	tell("read", true, sent[len(sent)-1])
	p.wait("unread " + minaLID.String() + " 0")
}

func TestOurClientUploadsNewKeys(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	if err := s.UsePreKeys(1); err != nil {
		t.Fatal(err)
	}
	waitFor(t, s, "new keys", func(st State) bool { return st.PreKeys > 1 })
	// A new session with one of the new keys.
	if err := s.SendText("new key"); err != nil {
		t.Fatal(err)
	}
	p.wait("message")
}

// edit changes a message of the sender.
func edit(id, text string) *waE2E.Message {
	chat := minaLID.String()
	return &waE2E.Message{EditedMessage: &waE2E.FutureProofMessage{Message: &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{
		Key:  &waCommon.MessageKey{RemoteJID: &chat, FromMe: new(true), ID: &id},
		Type: waE2E.ProtocolMessage_MESSAGE_EDIT.Enum(), EditedMessage: &waE2E.Message{Conversation: &text}}}}}
}

// A chat that began under the phone number goes on under the LID, also when
// the first thing under the LID changes an old message.
func TestOurClientJoinsNumberAndLID(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	p := linkProbe(t, s, file)
	s.ByNumber(true)
	if err := s.SendText("Who is there?"); err != nil {
		t.Fatal(err)
	}
	p.wait("message " + minaPN.String() + " " + minaPN.String())
	s.ByNumber(false)
	first := s.State().Sent[0]
	if err := s.Send(edit(first, "It is me")); err != nil {
		t.Fatal(err)
	}
	p.wait("same " + minaLID.String() + " " + minaPN.String())
	p.wait("edited " + first + " It is me")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if want := "message " + minaLID.String() + " " + minaLID.String() + " " + first; !strings.Contains(string(data), want) {
		t.Errorf("%q is not in the file", want)
	}
}

// Nobody has written before, so our client has to ask for the devices and
// their keys. The server also lists a device that Mina's account has not signed.
func TestOurClientWritesToAllDevices(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	if err := s.AddGhost(); err != nil {
		t.Fatal(err)
	}
	p.say("send " + minaLID.String() + " ONE first")
	p.wait("trouble WhatsApp names a device")
	p.wait("ticked ONE Ticks.Sent")
	// Mina's phone forgets everything, asks again, and gets it.
	s.LoseSession()
	p.say("send " + minaLID.String() + " TWO second")
	waitFor(t, s, "both messages on all devices", func(st State) bool { return len(st.Reached) >= 6 })
	st := s.State()
	slices.Sort(st.Reached)
	chat := "to " + minaLID.String() + ": "
	want := []string{"me:0 " + chat + "first", "me:0 " + chat + "second", "mina:0 first", "mina:0 second", "mina:3 first", "mina:3 second"}
	if !slices.Equal(st.Reached, want) || len(st.Unread) == 0 {
		t.Errorf("unexpected state %+v", st)
	}
	if err := s.SendFromLaptop("got it"); err != nil {
		t.Fatal(err)
	}
	p.wait("message " + minaLID.String() + " " + minaLID.String())
	// With a new phone she is somebody else until a person says so.
	if err := s.NewMinaPhone(); err != nil {
		t.Fatal(err)
	}
	p.say("send " + minaLID.String() + " THREE is it you?")
	p.wait("new key " + minaLID.String() + " ~Mina 1")
	if got := s.State().Received; len(got) != 2 {
		t.Errorf("the new phone has read %q", got)
	}
	p.say("trust " + minaLID.String())
	p.wait("ticked THREE Ticks.Sent")
	if got := s.State().Received; len(got) != 3 || got[2] != "is it you?" {
		t.Errorf("after the yes the new phone has read %q", got)
	}
}

// The line breaks twice before the server's answer.
func TestOurClientSendsUntilAnswered(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	s.LoseAnswers(2)
	for i := range 5 {
		p.say(fmt.Sprintf("send %s M%d text %d", minaLID, i, i))
	}
	for i := range 5 {
		p.wait(fmt.Sprintf("ticked M%d Ticks.Sent", i))
	}
	st := s.State()
	if want := []string{"text 0", "text 1", "text 2", "text 3", "text 4"}; !slices.Equal(st.Received, want) || len(st.Twice) == 0 {
		t.Errorf("unexpected state %+v", st)
	}
}

// When the server breaks the line for one message again and again, that message
// is given up, and the client goes on.
func TestOurClientGivesUpOneMessage(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	s.LoseAnswers(3)
	p.say("send " + minaLID.String() + " POISON one")
	p.waitLong("ticked POISON Ticks.Failed", time.Minute) // with the pauses between three connections
	p.say("send " + minaLID.String() + " GOOD two")
	p.waitLong("ticked GOOD Ticks.Sent", time.Minute)
	if err := s.SendText("still here"); err != nil {
		t.Fatal(err)
	}
	p.wait("message " + minaLID.String() + " " + minaLID.String())
}

// ageKey makes the key for the keys look this old, and returns its file.
func ageKey(t *testing.T, file string, age time.Duration) string {
	t.Helper()
	all, err := filepath.Glob(filepath.Join(keysOf(file), "key-*"))
	if err != nil || len(all) != 1 {
		t.Fatalf("one key file was expected, and not %q, %v", all, err)
	}
	data, err := os.ReadFile(all[0])
	if err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-age).Unix()
	binary.LittleEndian.PutUint64(data[32:], uint64(then))
	if err = os.WriteFile(all[0], data, 0o600); err != nil {
		t.Fatal(err)
	}
	return all[0]
}

// All keys in the database are sealed. The key for them changes, and the link
// and the sessions go on. Without that key the client asks to be linked again.
func TestOurClientSealsItsKeys(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	first := linkProbe(t, s, file)
	if err := s.SendText("one"); err != nil {
		t.Fatal(err)
	}
	first.wait("message " + minaLID.String())
	first.kill()

	ageKey(t, file, 30*24*time.Hour)
	second := startProbe(t, s, file)
	second.wait("link Link.Connected")
	if err := s.SendText("two"); err != nil {
		t.Fatal(err)
	}
	second.wait("message " + minaLID.String())
	second.kill()
	all, err := filepath.Glob(filepath.Join(keysOf(file), "key-*"))
	if err != nil || len(all) != 1 || filepath.Base(all[0]) != "key-2" {
		t.Fatalf("the key did not change: %q, %v", all, err)
	}
	if info, err := os.Stat(all[0]); err != nil || runtime.GOOS != "windows" && info.Mode() != 0o600 {
		t.Errorf("others can read the key: %v, %v", info, err)
	}

	db, err := sql.Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT key, value FROM secret")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	count := 0
	for ; rows.Next(); count++ {
		var key string
		var value []byte
		if err = rows.Scan(&key, &value); err != nil {
			t.Fatal(err)
		}
		// Unsealed, some of them name the person they belong to.
		if bytes.Contains(value, []byte(minaLID.User)) {
			t.Errorf("%q is not sealed", key)
		}
	}
	if err = rows.Err(); err != nil || count < 5 {
		t.Errorf("only %d secrets, %v", count, err)
	}

	if err = os.Remove(filepath.Join(keysOf(file), "key-2")); err != nil {
		t.Fatal(err)
	}
	third := startProbe(t, s, file)
	third.wait("halted Halt.KeyLost")
	third.wait("stopped")
	if s.State().Phase != "closed" {
		t.Errorf("it has connected without its keys: %+v", s.State())
	}
}

// A second window with the same chats does not touch them.
func TestOurClientRunsOnce(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	first := linkProbe(t, s, file)
	second := startProbe(t, s, file)
	second.wait("trouble Whatsblood is open already")
	second.wait("stopped")
	if err := s.SendText("still here"); err != nil {
		t.Fatal(err)
	}
	first.wait("message " + minaLID.String())
}

// What is written without a connection survives a crash, and goes out later.
func TestOurClientKeepsWhatIsWrittenOffline(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	linkProbe(t, s, file).kill()
	gone, err := NewServer(Options{Root: testRoot})
	if err != nil {
		t.Fatal(err)
	}
	gone.Close()
	offline := startProbe(t, gone, file)
	offline.say("send " + minaLID.String() + " LATER written in the dark")
	offline.wait("message " + minaLID.String() + " me LATER Ticks.Waiting")
	offline.kill()
	startProbe(t, s, file).wait("ticked LATER Ticks.Sent")
	if got := s.State().Received; !slices.Equal(got, []string{"written in the dark"}) {
		t.Errorf("Mina has read %q", got)
	}
}

// After days offline everything comes at once, and the client crashes in the
// middle of it. In the end each message is there once, in its chat.
func TestOurClientCatchesUp(t *testing.T) {
	const count = 3000
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	chats, err := s.PileUp(count, 60, 1_800_000_000)
	if err != nil {
		t.Fatal(err)
	}
	all := s.Waiting()
	first := startProbe(t, s, file)
	first.wait("catching up")
	// The client saves first and confirms then.
	waitFor(t, s, "some to be confirmed", func(State) bool { return s.Waiting() < all })
	first.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	if left := s.Waiting(); left == 0 || left == all {
		t.Errorf("the crash was not in the middle: %d of %d are left", left, all)
	}
	second := startProbe(t, s, file)
	steps := 0
	for line := second.next(); line != "link Link.Connected"; line = second.next() {
		if strings.HasPrefix(line, "catching up") {
			steps++
		}
	}
	if steps == 0 || steps > count/20 {
		t.Errorf("saved in %d steps", steps)
	}
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(map[string]int)
	for line := range strings.Lines(string(data)) {
		if strings.HasPrefix(line, "message ") {
			seen[strings.TrimSpace(line)]++
		}
	}
	for i, chat := range chats {
		line := fmt.Sprintf("message %s %s PILE%06d Ticks.Incoming pile %d", chat, chat, i, i)
		if seen[line] != 1 {
			t.Fatalf("%q is there %d times", line, seen[line])
		}
	}
	if len(seen) != count {
		t.Errorf("%d messages are saved", len(seen))
	}
}

// Cards, places, names in a text, and messages that go by themselves.
func TestOurClientReadsWhatComesBesideAText(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep"))
	chat := minaLID.String()
	send := func(how func(*waE2E.Message) error, m *waE2E.Message) string {
		t.Helper()
		if err := how(m); err != nil {
			t.Fatal(err)
		}
		sent := s.State().Sent
		return sent[len(sent)-1]
	}
	key := func(id string) *waCommon.MessageKey {
		return &waCommon.MessageKey{RemoteJID: &chat, FromMe: new(false), ID: &id}
	}
	info := &waE2E.ContextInfo{MentionedJID: []string{minaLID.String()}, ForwardingScore: new(uint32(2)), IsForwarded: new(true), Expiration: new(uint32(86400))}
	named := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: new("Ask @" + minaLID.User + " first"), ContextInfo: info}}

	first := send(s.SendFromPhone, &waE2E.Message{EphemeralMessage: &waE2E.FutureProofMessage{Message: named}})
	// Nobody has heard of Mina before, so the number stands there.
	p.wait("message " + chat + " me " + first + " Ticks.Sent Ask @+15550100002 first (names " + chat + ") (forwarded 2) (lives 86400)")
	card := send(s.Send, &waE2E.Message{ContactMessage: &waE2E.ContactMessage{DisplayName: new("Ada"),
		Vcard: new("BEGIN:VCARD\nVERSION:3.0\nFN:Ada\nitem1.TEL;waid=15550100007:+1 555 010 0007\nEND:VCARD")}})
	p.wait("message " + chat + " " + chat + " " + card + " Ticks.Incoming <cards Ada +1 555 010 0007>")
	place := send(s.Send, &waE2E.Message{LocationMessage: &waE2E.LocationMessage{DegreesLatitude: new(45.5149), DegreesLongitude: new(-25.3672), Name: new("Castle")}})
	p.wait("message " + chat + " " + chat + " " + place + " Ticks.Incoming <place Castle 45514900 -25367200>")
	live := send(s.Send, &waE2E.Message{LiveLocationMessage: &waE2E.LiveLocationMessage{DegreesLatitude: new(0.0), DegreesLongitude: new(1e-6)}})
	p.wait("message " + chat + " " + chat + " " + live + " Ticks.Incoming <live place  0 1>")
	send(s.Send, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Type: waE2E.ProtocolMessage_EPHEMERAL_SETTING.Enum(), EphemeralExpiration: new(uint32(604800))}})
	p.wait("vanishing " + chat + " 604800")
	send(s.Send, &waE2E.Message{KeepInChatMessage: &waE2E.KeepInChatMessage{Key: key(first), KeepType: waE2E.KeepType_KEEP_FOR_ALL.Enum(), TimestampMS: new(int64(1))}})
	p.wait("until " + first + " 0")
	waitFor(t, s, "all receipts", func(st State) bool { return len(st.Delivered) == 6 })
	if st := s.State(); len(st.Retried) != 0 {
		t.Errorf("the client could not read %q", st.Retried)
	}
	p.quit()
}

// Every kind of message that a chat can hold, made by the original code.
func TestOurClientReadsAllKinds(t *testing.T) {
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep")
	p := linkProbe(t, s, file)
	send := func(how func(*waE2E.Message) error, m *waE2E.Message) string {
		t.Helper()
		if err := how(m); err != nil {
			t.Fatal(err)
		}
		sent := s.State().Sent
		return sent[len(sent)-1]
	}
	key := func(id string, mine bool) *waCommon.MessageKey {
		chat := minaLID.String()
		return &waCommon.MessageKey{RemoteJID: &chat, FromMe: &mine, ID: &id}
	}
	first := send(s.Send, &waE2E.Message{Conversation: new("Are you there?")})
	p.wait("message " + minaLID.String() + " " + minaLID.String() + " " + first)
	mine := send(s.SendFromPhone, &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: new("Only at night"),
		ContextInfo: &waE2E.ContextInfo{StanzaID: &first, Participant: new(minaLID.String()), QuotedMessage: &waE2E.Message{Conversation: new("Are you there?")}}}})
	// Each in a step of its own. What I write gives the chat no other name.
	p.wait("message " + minaLID.String() + " me " + mine)
	send(s.Send, &waE2E.Message{ReactionMessage: &waE2E.ReactionMessage{Key: key(mine, false), Text: new("🦇"), SenderTimestampMS: new(int64(1))}})
	send(s.Send, edit(first, "Are you awake?"))
	// Mina may not change or delete what I wrote.
	send(s.Send, edit(mine, "Never"))
	send(s.Send, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Key: key(mine, true), Type: waE2E.ProtocolMessage_REVOKE.Enum()}})
	send(s.Send, &waE2E.Message{ImageMessage: &waE2E.ImageMessage{Caption: new("my cellar")}})
	send(s.SendFromPhone, &waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Key: key(mine, true), Type: waE2E.ProtocolMessage_REVOKE.Enum()}})
	p.wait("deleted " + mine)

	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); !strings.HasPrefix(line, "key ") {
			got = append(got, line)
		}
	}
	chat := minaLID.String()
	want := []string{
		"message " + chat + " " + chat + " " + first + " Ticks.Incoming Are you there?",
		"message " + chat + " me " + mine + " Ticks.Sent Only at night (to " + first + " of ~Mina: Are you there?)",
		"reacted " + mine + " " + chat + " 🦇",
		"edited " + first + " Are you awake?",
		"message " + chat + " " + chat + " FAKE" + got[len(got)-2][strings.Index(got[len(got)-2], "FAKE")+4:][:6] + " Ticks.Incoming <photo my cellar 0 FileState.Failed small 0>",
		"deleted " + mine,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
	waitFor(t, s, "all receipts", func(st State) bool { return len(st.Delivered) == 8 })
	if st := s.State(); len(st.Retried) != 0 {
		t.Errorf("the client could not read %q", st.Retried)
	}
}
