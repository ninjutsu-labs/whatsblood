package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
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
}

func startProbe(t *testing.T, s *Server, file string) *probe {
	t.Helper()
	if _, err := exec.LookPath("blood"); err != nil {
		t.Skip("Blood is not installed, so our own client is not tested")
	}
	path, err := buildProbe()
	if err != nil {
		t.Fatal(err)
	}
	root := s.RootKey()
	p := &probe{t: t, lines: make(chan string, 1000)}
	p.cmd = exec.Command(path, "--url", s.URL(), "--root", hex.EncodeToString(root[:]), "--file", file)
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
	t.Cleanup(p.kill)
	return p
}

// kill ends the client as a crash would.
func (p *probe) kill() {
	_ = p.cmd.Process.Kill()
	_ = p.cmd.Wait()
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
	timeout := time.After(waitTime)
	for {
		select {
		case line, open := <-p.lines:
			if !open {
				p.t.Fatalf("the client ended before it said %q", start)
			}
			if strings.HasPrefix(line, start) {
				return line
			}
			p.t.Logf("client: %.100s", line)
		case <-timeout:
			p.t.Fatalf("timed out waiting for %q", start)
		}
	}
}

func linkProbe(t *testing.T, s *Server, file string) *probe {
	t.Helper()
	p := startProbe(t, s, file)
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

	// The client sleeps now. A command has to wake it at once.
	time.Sleep(300 * time.Millisecond)
	begin := time.Now()
	p.say("send " + strings.Fields(line)[1] + " MINE1 Hello back")
	waitFor(t, s, "the answer", func(st State) bool { return slices.Equal(st.Received, []string{"Hello back"}) })
	if took := time.Since(begin); took > time.Second {
		t.Errorf("the answer took %s", took)
	}
	p.say("quit")
	waitFor(t, s, "the goodbye", inPhase("closed"))
	if err := p.cmd.Wait(); err != nil {
		t.Errorf("the client ended with %v", err)
	}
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
		return len(s.waiting) == 0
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
	// It shows a new code. The keys are gone and the chat is still there.
	p.wait("codes https")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "key ") || !slices.Equal(saved(t, file), []string{"before"}) {
		t.Errorf("the file holds %q", data)
	}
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
