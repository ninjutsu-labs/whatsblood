package main

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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
	ageKey(t, file, 30*24*time.Hour)
	start("new key")
	start("nothing new")
	old := ageKey(t, file, 24*time.Hour-2*time.Second)
	p := startProbe(t, s, file)
	p.wait("link Link.Connected")
	for gone := false; !gone; time.Sleep(20 * time.Millisecond) {
		_, err := os.Stat(old)
		gone = os.IsNotExist(err)
	}
	time.Sleep(time.Second)
	log, err := os.ReadFile(filepath.Join(keysOf(file), "log"))
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.Lines(string(log)) {
		if strings.Contains(line, "the key for the keys") {
			t.Logf("while it runs: %s", line)
		}
	}
}

// WB_MEASURE_PAST=500000 WB_PARTS=10 go test -run MeasureHistory -v . tells how
// long it takes to read a history of so many messages, and how much memory.
// With WB_KILLS=5 the client is killed so often on the way.
func TestMeasureHistory(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_PAST"))
	if err != nil {
		t.Skip("only when asked for")
	}
	parts, kills := 1, 0
	if n, err := strconv.Atoi(os.Getenv("WB_PARTS")); err == nil {
		parts = n
	}
	if n, err := strconv.Atoi(os.Getenv("WB_KILLS")); err == nil {
		kills = n
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, file)
	t.Logf("highest memory before: %s", memory(t, p.cmd.Process.Pid))
	past := Past{Count: count, Chats: 300, Start: 1_600_000_000}
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	if err = s.SendPast(past, parts); err != nil {
		t.Fatal(err)
	}
	size := 0
	for _, f := range s.files {
		size += len(f.data)
	}
	begin := time.Now()
	p = startProbe(t, s, file)
	first := time.Duration(0)
	kill := time.NewTicker(4 * time.Second)
	defer kill.Stop()
	for over := false; !over; {
		select {
		case line, open := <-p.lines:
			if !open {
				t.Fatal("the client ended")
			}
			if strings.HasPrefix(line, "past") && first == 0 {
				first = time.Since(begin)
			}
			if strings.HasPrefix(line, "trouble") {
				t.Error(line)
			}
			over = line == "past 100"
		case <-kill.C:
			if kills > 0 {
				kills--
				p.kill()
				waitFor(t, s, "the client to be gone", inPhase("closed"))
				p = startProbe(t, s, file)
			}
		}
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d messages in %d parts, %d MB of files: %v, the first after %v, highest memory %s, %d MB of database", count, parts, size>>20,
		time.Since(begin).Round(time.Millisecond), first.Round(time.Millisecond), memory(t, p.cmd.Process.Pid), info.Size()>>20)
	p.quit()
	waitFor(t, s, "the goodbye", inPhase("closed"))
	checkPast(t, file, past)
}

// WB_MEASURE_GROUP=5000 go test -run MeasureGroup -v . tells how long it takes
// to catch up with so many messages of a group with 200 devices.
func TestMeasureGroup(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_GROUP"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	if err = s.StartGroup(100); err != nil {
		t.Fatal(err)
	}
	for i := range count {
		if err = s.SendToGroup(i/2%100, i%2 == 1, fmt.Sprintf("message %d", i), false); err != nil {
			t.Fatal(err)
		}
	}
	begin := time.Now()
	p := startProbe(t, s, file)
	p.waitLong("link Link.Connected", 5*time.Minute)
	t.Logf("%d messages in %v, highest memory %s", count, time.Since(begin).Round(time.Millisecond), memory(t, p.cmd.Process.Pid))
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
}

// WB_MEASURE_CROWDS=300: so many groups with 200 people each, told at the first
// login. A message that is sent right behind them waits until they are saved.
func TestMeasureCrowds(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_CROWDS"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	s.AddCrowds(count, 200)
	file := filepath.Join(t.TempDir(), "keep.db")
	begin := time.Now()
	p := linkProbe(t, s, file)
	t.Logf("the chats are there after %v", time.Since(begin).Round(time.Millisecond))
	waitFor(t, s, "the question about groups", func(st State) bool { return st.GroupsTold == 1 })
	if err = s.SendText("behind them"); err != nil {
		t.Fatal(err)
	}
	p.waitLong("message", time.Minute)
	t.Logf("%d groups are saved after %v, highest memory %s", count, time.Since(begin).Round(time.Millisecond), memory(t, p.cmd.Process.Pid))
	p.kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	begin = time.Now()
	p = startProbe(t, s, file)
	p.wait("link Link.Connected")
	t.Logf("the next start takes %v, highest memory %s", time.Since(begin).Round(time.Millisecond), memory(t, p.cmd.Process.Pid))
}

// WB_MEASURE_STATE=10000 go test -run MeasureState -v . tells how long a whole
// address book of so many people takes, and then one change in it.
func TestMeasureState(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_STATE"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"))
	x := stateOf{t, s, p}
	var all []StateEntry
	for i := range count {
		all = append(all, contactEntry(crowdPN(i), crowdLID(i), fmt.Sprintf("Person number %d", i)))
	}
	x.do(s.ChangeState(people, time.Now(), true, append(all, contactEntry(minaPN, minaLID, "Mina from work"))...))
	x.do(s.Snapshot(people))
	x.do(s.ChangeState(chats, time.Now(), false, pinEntry(minaPN, true)))
	x.do(s.SendText("hello"))
	p.wait("message")
	t.Logf("highest memory before: %s", memory(t, p.cmd.Process.Pid))
	begin := time.Now()
	x.do(s.ShareStateKeys())
	p.waitLong("state ", 5*time.Minute)
	t.Logf("%d people after %v, highest memory %s", count, time.Since(begin).Round(time.Millisecond), memory(t, p.cmd.Process.Pid))
	begin = time.Now()
	x.change(people, contactEntry(minaPN, minaLID, "Mina"))
	p.wait("renamed " + minaLID.String() + " Mina")
	t.Logf("one change after %v", time.Since(begin).Round(time.Millisecond))
}

// WB_MEASURE_CLEAR=20000 go test -run MeasureClear -v . tells how long it
// takes to clear a chat with so many messages, and how long new ones wait
// meanwhile. From 90,000 on it ends red: the count in the log then looks like
// the number of a phone. With WB_MEASURE_LATE=1 too, it tells how long an older
// message waits that comes in the middle of it.
func TestMeasureClear(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_CLEAR"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	file := filepath.Join(t.TempDir(), "keep.db")
	linkProbe(t, s, file).kill()
	waitFor(t, s, "the client to be gone", inPhase("closed"))
	where, err := s.PileUp(count, 1, 1_800_000_000)
	if err != nil {
		t.Fatal(err)
	}
	x := stateOf{t, s, startProbe(t, s, file)}
	x.p.waitLong("link Link.Connected", 5*time.Minute)
	s.NewStateKey()
	x.do(s.ShareStateKeys())
	waitFor(t, s, "all to be confirmed", func(State) bool { return s.Waiting() == 0 })
	begin := time.Now()
	x.change(actions, clearEntry(where[0], time.Unix(1_900_000_000, 0), false))
	x.p.waitLong("cleared", time.Minute)
	hidden := time.Since(begin)
	if os.Getenv("WB_MEASURE_LATE") != "" {
		// An older message of the same chat comes only now. It must not be taken for a part of what is cleared.
		begin = time.Now()
		x.do(s.SendLate("late", 1_700_000_000))
		x.p.waitLong("message", 5*time.Minute)
		t.Logf("an older message waits %v for the rest of %d messages to be cleared. Highest memory %s", time.Since(begin).Round(time.Millisecond), count, memory(t, x.p.cmd.Process.Pid))
		return
	}
	// New messages go on while the rest is cleared behind the scenes.
	db, err := sql.Open("sqlite", "file:"+file+"?mode=ro")
	x.do(err)
	defer func() { _ = db.Close() }()
	var took []time.Duration
	for left := 1; left > 0; {
		start := time.Now()
		x.do(s.SendText("new"))
		x.p.waitLong("message", time.Minute)
		took = append(took, time.Since(start))
		_ = db.QueryRow("SELECT (SELECT count(*) FROM clearing) + (SELECT count(*) FROM gone)").Scan(&left)
	}
	slices.Sort(took)
	ms := time.Millisecond
	t.Logf("%d messages are not seen any more after %v, and gone after %v. Meanwhile %d new ones, the middle %v, 95 %% within %v, the worst %v. Highest memory %s", count,
		hidden.Round(ms), time.Since(begin).Round(ms), len(took), took[len(took)/2].Round(ms), took[len(took)*95/100].Round(ms), took[len(took)-1].Round(ms), memory(t, x.p.cmd.Process.Pid))
}

// WB_MEASURE_STUCK=1 go test -run MeasureStuck -v . tells when a file server
// that stops in the middle is given up. Nothing else can be fetched meanwhile.
func TestMeasureStuck(t *testing.T) {
	if os.Getenv("WB_MEASURE_STUCK") == "" {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"))
	plain := noise(100_000, 1)
	id := sendImage(t, s, p, plain)
	s.SpoilFiles(FileStuck)
	begin := time.Now()
	p.say("fetch " + minaLID.String() + " " + id)
	p.waitLong("file "+id+" FileState.Ready", 3*time.Minute)
	t.Logf("here after %v", time.Since(begin).Round(time.Second))
}

// WB_MEASURE_RECEIPTS=1000 go test -run MeasureReceipts -v . tells how long it
// takes until everybody in a group of so many has a message, and has read it:
// all at once, and one after the other, which costs more for each.
func TestMeasureReceipts(t *testing.T) {
	count, err := strconv.Atoi(os.Getenv("WB_MEASURE_RECEIPTS"))
	if err != nil {
		t.Skip("only when asked for")
	}
	for _, how := range []struct{ watched, slowly bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		s := startServer(t, NoFault)
		s.AddCrowds(1, count)
		file := filepath.Join(t.TempDir(), "keep.db")
		x := stateOf{t, s, linkProbe(t, s, file, "--read-only")}
		waitFor(t, s, "the question about groups", func(st State) bool { return st.GroupsTold == 1 })
		x.do(s.SendText("mine"))
		id := strings.Fields(x.p.wait("message"))[3]
		x.crash()
		db, err := sql.Open("sqlite", "file:"+file)
		x.do(err)
		_, err = db.Exec("INSERT INTO chat(id, name, many) VALUES (?, 'Crowd', 1)", crowdJID(0).String())
		x.do(err)
		_, err = db.Exec("UPDATE msg SET sender = 'me', ticks = 2, chat = ? WHERE id = ?", crowdJID(0).String(), id)
		x.do(err)
		x.do(db.Close())
		x.p = startProbe(t, s, file, "--read-only")
		x.p.wait("link Link.Connected")
		if how.watched {
			x.p.say("receipts " + crowdJID(0).String() + " " + id)
			x.p.wait("receipts " + id)
		}
		for _, kind := range []string{"", "read"} {
			begin, busy := time.Now(), cpu(t, x.p.cmd.Process.Pid)
			for i := range count {
				x.do(s.SendCrowdReceipt(i, kind, id))
				if how.slowly {
					time.Sleep(10 * time.Millisecond)
				}
			}
			want := "ticked " + id + " Ticks.Delivered"
			if kind == "read" {
				want = "ticked " + id + " Ticks.Read"
			}
			x.p.waitLong(want, 5*time.Minute)
			t.Logf("%d people, watched %v, one by one %v, kind %q: all through after %v, %v of work. Highest memory %s", count, how.watched, how.slowly, kind,
				time.Since(begin).Round(time.Millisecond), cpu(t, x.p.cmd.Process.Pid)-busy, memory(t, x.p.cmd.Process.Pid))
		}
		x.p.kill()
	}
}

// cpu tells how long a process has worked so far.
func cpu(t *testing.T, pid int) time.Duration {
	t.Helper()
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		t.Fatal(err)
	}
	// After the name, which may have spaces in it.
	fields := strings.Fields(string(data[strings.LastIndexByte(string(data), ')')+1:]))
	user, _ := strconv.Atoi(fields[11])
	system, _ := strconv.Atoi(fields[12])
	return time.Duration(user+system) * 10 * time.Millisecond
}
