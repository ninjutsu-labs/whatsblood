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

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store"
	waLog "go.mau.fi/whatsmeow/util/log"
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
// from a person, a group and the own phone, every kind that we can read, and a
// line that breaks now and then.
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
	x := extras{t: t, s: s, mina: whatsmeow.NewClient(&store.Device{ID: &s.mina.pn, LID: s.mina.lid}, waLog.Noop)}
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
		if sent%5 == 0 {
			x.send(sent / 5)
		}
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
	x.check(db)
	if info, err := os.Stat(filepath.Join(keysOf(file), "log")); err == nil {
		t.Logf("the log has %d kB", info.Size()>>10)
	}
}

// extras are the messages of a person that are more than a text. Their words
// do not begin with "new", so they do not count as one.
type extras struct {
	t    *testing.T
	s    *Server
	mina *whatsmeow.Client
	// How many there are of each.
	cards, places, polls, votes, pictures, edited, deleted, reacted int
}

func (x *extras) one(m *waE2E.Message) string {
	x.t.Helper()
	if err := x.s.Send(m); err != nil {
		x.t.Fatal(err)
	}
	sent := x.s.State().Sent
	return sent[len(sent)-1]
}

func (x *extras) send(n int) {
	x.t.Helper()
	words := &waE2E.Message{Conversation: proto.String(fmt.Sprintf("extra %d", n))}
	switch n % 8 {
	case 0:
		x.one(&waE2E.Message{ContactMessage: &waE2E.ContactMessage{DisplayName: proto.String("Ben"), Vcard: proto.String("BEGIN:VCARD\nVERSION:3.0\nFN:Ben\nTEL:+15550100003\nEND:VCARD")}})
		x.cards++
	case 1:
		x.one(&waE2E.Message{LocationMessage: &waE2E.LocationMessage{DegreesLatitude: proto.Float64(48.2), DegreesLongitude: proto.Float64(16.4), Name: proto.String("Cellar")}})
		x.places++
	case 2, 3:
		poll := x.mina.BuildPollCreation("When?", []string{"now", "later"}, 1)
		id := x.one(poll)
		x.polls++
		for _, answer := range []string{"now", "later"}[:n%8-1] {
			x.one(vote(x.t, x.s.mina, poll, id, minaLID, true, answer))
		}
		x.votes++
	case 4:
		file, err := x.s.Upload(noise(3000, byte(n)), whatsmeow.MediaImage)
		if err != nil {
			x.t.Fatal(err)
		}
		x.one(file.Image("extra"))
		x.pictures++
	case 5:
		x.one(x.mina.BuildEdit(minaLID, x.one(words), &waE2E.Message{Conversation: proto.String("extra and better")}))
		x.edited++
	case 6:
		x.one(x.mina.BuildRevoke(minaLID, minaLID, x.one(words)))
		x.deleted++
	case 7:
		x.one(x.mina.BuildReaction(minaLID, minaLID, x.one(words), "👍"))
		x.reacted++
	}
}

// check compares what was sent with what is in the store.
func (x *extras) check(db *sql.DB) {
	x.t.Helper()
	for _, c := range []struct {
		name, what string
		want       int
	}{
		{"cards", "msg WHERE kind = 9", x.cards}, {"places", "msg WHERE kind = 10", x.places}, {"polls", "msg WHERE kind = 8", x.polls}, {"votes", "vote", x.votes},
		{"pictures", "msg WHERE kind = 1", x.pictures}, {"edited", "msg WHERE text = 'extra and better'", x.edited}, {"deleted", "msg WHERE kind = 5", x.deleted},
		{"reactions", "reaction", x.reacted},
	} {
		var got int
		if err := db.QueryRow("SELECT count(*) FROM " + c.what).Scan(&got); err != nil || got != c.want {
			x.t.Errorf("%d %s are there, and %d were sent, %v", got, c.name, c.want, err)
		}
	}
	x.t.Logf("more than texts: %d cards, %d places, %d polls with %d votes, %d pictures, %d edited, %d deleted, %d reactions", x.cards, x.places, x.polls, x.votes, x.pictures, x.edited, x.deleted, x.reacted)
}
