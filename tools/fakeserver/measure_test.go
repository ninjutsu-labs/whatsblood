package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// memory reads the highest memory use of a running process.
func memory(t *testing.T, pid int) string {
	t.Helper()
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Skip("this system does not tell the memory of a process")
	}
	for line := range strings.Lines(string(data)) {
		if rest, ok := strings.CutPrefix(line, "VmHWM:"); ok {
			return strings.TrimSpace(rest)
		}
	}
	return "unknown"
}

// WB_MEASURE=20000 go test -run Measure -v . tells how long it takes to
// catch up with so many messages, with the real store.
func TestMeasureCatchingUp(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	chats, err := s.PileUp(count, 300, 1_800_000_000)
	if err != nil {
		t.Fatal(err)
	}
	begin := time.Now()
	p := startProbe(t, s, file)
	var login time.Duration
	steps := 0
	for line := p.next(); line != "link Link.Connected"; line = p.next() {
		if strings.HasPrefix(line, "catching up") {
			if steps == 0 {
				login = time.Since(begin)
			}
			steps++
		}
	}
	t.Logf("%d messages in %v, the first after %v, in %d steps, highest memory %s",
		count, time.Since(begin).Round(time.Millisecond), login.Round(time.Millisecond), steps, memory(t, p.cmd.Process.Pid))
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	p.kill()

	// Another program reads the file: each message is there once, and in the order of time.
	db, err := sql.Open("sqlite", "file:"+file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rows, err := db.Query("SELECT chat, text FROM msg ORDER BY n")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	i := 0
	for ; rows.Next(); i++ {
		var chat, text string
		if err = rows.Scan(&chat, &text); err != nil {
			t.Fatal(err)
		}
		if i >= count || text != fmt.Sprintf("pile %d", i) || chat != chats[i].String() {
			t.Fatalf("row %d is %q in %s", i, text, chat)
		}
	}
	if err = rows.Err(); err != nil || i != count {
		t.Errorf("%d of %d messages are there, %v", i, count, err)
	}
}

// WB_MEASURE_KEYS=5000 go test -run MeasureNewKey -v . tells how much longer a
// start takes when the secrets of so many sessions get a new key.
func TestMeasureNewKey(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_KEYS"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	if _, err = s.PileUp(count, count, 1_800_000_000); err != nil {
		t.Fatal(err)
	}
	start := func(name string) {
		begin := time.Now()
		p := startProbe(t, s, file)
		p.waitLong("link Link.Connected", time.Minute)
		t.Logf("%s: connected after %v, highest memory %s", name, time.Since(begin).Round(time.Millisecond), memory(t, p.cmd.Process.Pid))
		waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
		p.kill()
		waitFor(t, s, "the client to be gone", inPhase("closed"))
	}
	start("all messages")
	start("nothing new")
	ageKey(t, file)
	start("new key")
	start("nothing new")
}
