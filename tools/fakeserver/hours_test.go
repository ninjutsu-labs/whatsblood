package main

import (
	"database/sql"
	"fmt"
	mathrand "math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// used reads what a running process has used: memory now, the highest memory
// and the time of the processor.
func used(t *testing.T, pid int) string {
	t.Helper()
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		t.Skip("this system does not tell the memory of a process")
	}
	now := "unknown"
	for line := range strings.Lines(string(status)) {
		if rest, ok := strings.CutPrefix(line, "VmRSS:"); ok {
			now = strings.TrimSpace(rest)
		}
	}
	stat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	parts := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
	user, _ := strconv.Atoi(parts[11])
	system, _ := strconv.Atoi(parts[12])
	return fmt.Sprintf("memory %s, highest %s, processor %d s", now, memory(t, pid), (user+system)/100)
}

// WB_MINUTES=180 go test -timeout 4h -run HoursOfReading -v . lets a client
// that only reads run for so long, as the window runs it: old messages, new ones
// from a person, a group and the own phone, and a line that breaks now and then.
func TestMeasureHoursOfReading(t *testing.T) {
	minutes, err := strconv.Atoi(os.Getenv("WB_MINUTES"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file, "--read-only").quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	past := Past{Count: 50_000, Chats: 300, Start: 1_600_000_000}
	if err = s.SendPast(past, 3); err != nil {
		t.Fatal(err)
	}
	if err = s.StartGroup(50); err != nil {
		t.Fatal(err)
	}
	p := stays(t, s, file)
	connected := make(chan int, 1)
	go func() {
		n := 0
		for line := range p.lines {
			if line == "link Link.Connected" {
				n++
			}
			if strings.HasPrefix(line, "trouble") || strings.HasPrefix(line, "halted") || line == "stopped" {
				t.Error(line)
			}
		}
		connected <- n
	}()
	random := mathrand.New(mathrand.NewPCG(5, 7))
	begin := time.Now()
	nextCut, nextLook := begin.Add(2*time.Minute), begin.Add(time.Minute)
	sent, cuts := 0, 0
	for time.Since(begin) < time.Duration(minutes)*time.Minute {
		time.Sleep(time.Duration(random.IntN(400)) * time.Millisecond)
		text := fmt.Sprintf("new %d %s", sent, strings.Repeat("word ", random.IntN(30)))
		switch random.IntN(4) {
		case 0, 1:
			err = s.SendText(text)
		case 2:
			err = s.SendToGroup(random.IntN(49)+1, false, text, false)
		case 3:
			err = s.SendFromPhone(&waE2E.Message{Conversation: proto.String(text)})
		}
		if err != nil {
			t.Fatal(err)
		}
		sent++
		if now := time.Now(); now.After(nextCut) {
			s.lock.Lock()
			if s.online != nil {
				_ = s.online.frames.ws.CloseNow()
				cuts++
			}
			s.lock.Unlock()
			nextCut = now.Add(time.Duration(2+random.IntN(12)) * time.Minute)
		}
		if now := time.Now(); now.After(nextLook) {
			t.Logf("%4d min: %s, %d new messages, %d cuts", int(time.Since(begin).Minutes()), used(t, p.cmd.Process.Pid), sent, cuts)
			nextLook = now.Add(10 * time.Minute)
		}
	}
	// The pause after a cut is five minutes at most, and a little.
	end := time.Now().Add(8 * time.Minute)
	for s.Waiting() > 0 && time.Now().Before(end) {
		time.Sleep(time.Second)
	}
	t.Logf("the end: %s, %d new messages, %d cuts, %d wait", used(t, p.cmd.Process.Pid), sent, cuts, s.Waiting())
	if st := s.State(); len(st.Retried) != 0 || len(st.Received) != 0 {
		t.Errorf("asked again for %d messages, wrote %d", len(st.Retried), len(st.Received))
	}
	kinds := slices.Sorted(slices.Values(s.State().Kinds))
	t.Logf("it has said: %q", kinds)
	for _, kind := range kinds {
		if !slices.Contains(onlyReads, kind) {
			t.Errorf("%q is not on the list for reading", kind)
		}
	}
	p.say("quit")
	if n := <-connected; n < cuts {
		t.Errorf("connected %d times after %d cuts", n, cuts)
	}
	p.ends()

	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var all, different int
	if err = db.QueryRow("SELECT count(*), count(DISTINCT substr(text, 5, instr(substr(text, 5), ' '))) FROM msg WHERE text LIKE 'new %'").Scan(&all, &different); err != nil {
		t.Fatal(err)
	}
	if all != sent || different != sent {
		t.Errorf("%d new messages are there, %d different ones, and %d were sent", all, different, sent)
	}
	if info, err := os.Stat(filepath.Join(keysOf(file), "log")); err == nil {
		t.Logf("the log has %d kB", info.Size()>>10)
	}
}
