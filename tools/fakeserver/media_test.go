package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

// noise is a file that looks like no other.
func noise(size int, seed byte) []byte {
	out := make([]byte, size)
	_, _ = rand.NewChaCha8([32]byte{seed}).Read(out) // it never fails
	return out
}

// sendImage has Mina send a picture, and gives the id of the message.
func sendImage(t *testing.T, s *Server, p *probe, plain []byte) string {
	t.Helper()
	file, err := s.Upload(plain, whatsmeow.MediaImage)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Send(file.Image("look")); err != nil {
		t.Fatal(err)
	}
	line := p.wait("message " + minaLID.String())
	if !strings.HasSuffix(line, "<photo look "+strconv.Itoa(len(plain))+" FileState.Remote small 5>") {
		t.Errorf("got %q", line)
	}
	return strings.Fields(line)[3]
}

// fetched waits until the file is here, and looks whether it is the right one.
func fetched(t *testing.T, p *probe, id string, plain []byte) string {
	t.Helper()
	path := strings.TrimPrefix(p.wait("file "+id+" FileState.Ready"), "file "+id+" FileState.Ready ")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Errorf("%s has %d other bytes", path, len(got))
	}
	return path
}

func sum(data []byte) []byte {
	all := sha256.Sum256(data)
	return all[:]
}

func TestOurClientGetsFiles(t *testing.T) {
	s := startServer(t, NoFault)
	keep := filepath.Join(t.TempDir(), "keep.db")
	p := linkProbe(t, s, keep, "--read-only")
	plain := noise(700_001, 1)
	id := sendImage(t, s, p, plain)
	p.say("fetch " + minaLID.String() + " " + id)
	p.wait("file " + id + " FileState.Loading")
	path := fetched(t, p, id, plain)
	if filepath.Ext(path) != ".jpg" {
		t.Errorf("the file is %s", path)
	}
	about, err := os.Stat(path)
	if err != nil || about.Mode().Perm() != 0o600 {
		t.Errorf("everybody can read the file: %v, %v", about.Mode(), err)
	}
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 1 {
		t.Errorf("there is more than the file: %v, %v", left, err)
	}
	// The line breaks in the middle, and it goes on there.
	s.SpoilFiles(FileShort)
	plain = noise(900_000, 2)
	id = sendImage(t, s, p, plain)
	p.say("fetch " + minaLID.String() + " " + id)
	fetched(t, p, id, plain)
	if got := s.State().Resumed; got != 1 {
		t.Errorf("%d downloads went on where they had stopped", got)
	}
	// What is here of it already is spoiled, so it comes once more as a whole.
	half := func(plain []byte) {
		t.Helper()
		name := hex.EncodeToString(sum(plain)) + ".part"
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), name), noise(500, 9), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := s.State().Fetched
	plain = noise(2000, 7)
	half(plain)
	id = sendImage(t, s, p, plain)
	p.say("fetch " + minaLID.String() + " " + id)
	fetched(t, p, id, plain)
	if got := s.State().Fetched; got != before+2 {
		t.Errorf("%d downloads, not two", got-before)
	}
	// The server sends all of it although only the rest was asked for.
	before = s.State().Fetched
	s.SpoilFiles(FileWhole)
	plain = noise(2000, 8)
	half(plain)
	id = sendImage(t, s, p, plain)
	p.say("fetch " + minaLID.String() + " " + id)
	fetched(t, p, id, plain)
	if got := s.State().Fetched; got != before+1 {
		t.Errorf("%d downloads, not one", got-before)
	}
	// Our phone uploads it again.
	plain = noise(30, 3)
	id = sendImage(t, s, p, plain)
	s.Forget()
	p.say("fetch " + minaLID.String() + " " + id)
	fetched(t, p, id, plain)
	// It is never the right one.
	s.SpoilFiles(FileBroken)
	id = sendImage(t, s, p, noise(1000, 4))
	p.say("fetch " + minaLID.String() + " " + id)
	p.wait("file " + id + " FileState.Failed")
	if left, err := os.ReadDir(filepath.Dir(path)); err != nil || len(left) != 5 {
		t.Errorf("a bad file stays: %v, %v", left, err)
	}
	// Nobody in the address book is called Mina, so nothing of hers comes by itself.
	before = s.State().Fetched
	id = sendImage(t, s, p, noise(1000, 5))
	p.say("visible " + minaLID.String() + " " + id)
	plain = noise(1000, 6)
	id = sendImage(t, s, p, plain)
	p.say("fetch " + minaLID.String() + " " + id)
	fetched(t, p, id, plain)
	if got := s.State().Fetched; got != before+1 {
		t.Errorf("%d files were fetched, not one", got-before)
	}
}

// The file goes with its message, and so does the key for it. One that another
// message shows stays, and so does everything that is not in our folder.
func TestFilesGoWithTheirMessage(t *testing.T) {
	s := startServer(t, NoFault)
	keep := filepath.Join(t.TempDir(), "keep.db")
	x := stateOf{t, s, linkProbe(t, s, keep, "--read-only")}
	x.do(s.ChangeState(chats, time.Now(), false, archiveEntry(groupJID, true)))
	x.do(s.ShareStateKeys())
	waitFor(t, s, "the state", func(st State) bool { return st.StateAsked >= 5 })
	get := func(plain []byte) (string, string) {
		id := sendImage(t, s, x.p, plain)
		x.p.say("fetch " + minaLID.String() + " " + id)
		return id, fetched(t, x.p, id, plain)
	}
	db, err := sql.Open("sqlite", "file:"+keep+"?mode=ro")
	x.do(err)
	defer func() { _ = db.Close() }()
	keys := func() int {
		n := -1
		_ = db.QueryRow("SELECT count(*) FROM secret WHERE key LIKE 'file/%'").Scan(&n)
		return n
	}
	left := func(what string, files, want int, dir string) {
		t.Helper()
		waitFor(t, s, what, func(State) bool {
			all, err := os.ReadDir(dir)
			return err == nil && len(all) == files && keys() == want
		})
	}
	first, path := get(noise(5000, 1))
	dir := filepath.Dir(path)
	second, same := get(noise(5000, 1))
	if same != path {
		t.Errorf("one picture is two files: %s and %s", path, same)
	}
	third, _ := get(noise(5000, 2))
	// Never fetched, so there is only its key. And half of a file from a broken line.
	sendImage(t, s, x.p, noise(5000, 3))
	x.do(os.WriteFile(filepath.Join(dir, hex.EncodeToString(sum(noise(5000, 3)))+".part"), noise(500, 9), 0o600))
	theirs := filepath.Join(t.TempDir(), "mine.jpg")
	x.do(os.WriteFile(theirs, noise(10, 1), 0o600))
	left("three files", 3, 4, dir)

	x.change(actions, forMeEntry(minaPN, first))
	x.p.wait("gone " + first)
	left("the key of the first", 3, 3, dir)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("the second message has lost its picture: %v", err)
	}
	x.change(actions, forMeEntry(minaPN, second))
	left("the file of the first two", 2, 2, dir)
	// A writer deletes it for everybody.
	x.do(s.Send(&waE2E.Message{ProtocolMessage: &waE2E.ProtocolMessage{Key: &waCommon.MessageKey{RemoteJID: proto.String(minaLID.String()), FromMe: proto.Bool(true), ID: &third},
		Type: waE2E.ProtocolMessage_REVOKE.Enum()}}))
	left("the third", 1, 1, dir)
	// Something in the place of a file that cannot be deleted. All others go, and
	// the pages are emptied.
	stuck, path := get(noise(5000, 6))
	x.do(os.Remove(path))
	x.do(os.MkdirAll(filepath.Join(path, "x"), 0o700))
	x.change(actions, forMeEntry(minaPN, stuck))
	x.p.wait("gone " + stuck)
	next, _ := get(noise(5000, 7))
	x.change(actions, forMeEntry(minaPN, next))
	waitFor(t, s, "only the stuck one to be left", func(State) bool {
		n, other := -1, -1
		_ = db.QueryRow("SELECT (SELECT count(*) FROM gone WHERE stuck > 0), (SELECT count(*) FROM gone WHERE stuck = 0)").Scan(&n, &other)
		return n == 1 && other == 0
	})
	left("the one after it", 2, 2, dir)
	x.do(os.RemoveAll(path))
	// Cut off before it has deleted anything. The other one shows a file from
	// somewhere else, as one that a person has sent.
	fourth, path := get(noise(5000, 4))
	fifth := sendImage(t, s, x.p, noise(5000, 5))
	x.crash()
	rw, err := sql.Open("sqlite", "file:"+keep)
	x.do(err)
	_, err = rw.Exec("UPDATE msg SET path = ? WHERE id = ?", theirs, fifth)
	x.do(err)
	_, err = rw.Exec("INSERT INTO gone(chat, id, who, path) SELECT chat, id, '', path FROM msg WHERE id IN (?, ?)", fourth, fifth)
	x.do(err)
	_, err = rw.Exec("DELETE FROM msg WHERE id IN (?, ?)", fourth, fifth)
	x.do(err)
	x.do(rw.Close())
	// There is no network, and it does not wait for one.
	away, err := NewServer(Options{Root: testRoot})
	x.do(err)
	away.Close()
	x.p = startProbe(t, away, keep, "--read-only")
	left("what a crash has left", 1, 1, dir)
	x.p.kill()
	x.p = startProbe(t, s, keep, "--read-only")
	x.p.wait("link Link.Connected")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
	x.change(actions, clearEntry(minaPN, time.Now().Add(time.Minute), false))
	left("the rest", 0, 0, dir)
	if _, err := os.Stat(theirs); err != nil {
		t.Errorf("a file of somebody else is gone: %v", err)
	}
	waitFor(t, s, "the end of it", func(State) bool {
		n := -1
		_ = db.QueryRow("SELECT (SELECT count(*) FROM gone) + (SELECT count(*) FROM fill)").Scan(&n)
		return n == 0
	})
}

// WB_MEASURE_FILE=1000: a file of so many megabytes.
// Who is in the address book is a friend: small pictures come when they are on
// the screen. For these nobody asks the phone, and a wrong size does not help.
func TestPicturesOfFriendsComeByThemselves(t *testing.T) {
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"), "--read-only")
	x := stateOf{t, s, p}
	if err := s.SendText("hello"); err != nil {
		t.Fatal(err)
	}
	p.wait("message")
	x.do(s.ChangeState(people, time.Now(), false, contactEntry(minaPN, minaLID, "Mina from work")))
	x.do(s.ShareStateKeys())
	p.wait("renamed")
	see := func(id string) { p.say("visible " + minaLID.String() + " " + id) }
	plain := noise(1000, 1)
	id := sendImage(t, s, p, plain)
	see(id)
	fetched(t, p, id, plain)

	id = sendImage(t, s, p, noise(1000, 2))
	s.Forget()
	see(id)
	p.wait("file " + id + " FileState.Failed")
	if slices.Contains(s.State().Kinds, "receipt server-error") {
		t.Error("the phone was asked for a picture that nobody has clicked")
	}

	// It says that it is small, and is not.
	big, err := s.Upload(noise(20<<20, 3), whatsmeow.MediaImage)
	x.do(err)
	big.size = 1000
	x.do(s.Send(big.Image("small, I promise")))
	id = strings.Fields(p.wait("message"))[3]
	see(id)
	p.wait("file " + id + " FileState.Remote")
}

func TestMeasureFile(t *testing.T) {
	size, err := strconv.Atoi(os.Getenv("WB_MEASURE_FILE"))
	if err != nil {
		t.Skip("only when asked for")
	}
	s := startServer(t, NoFault)
	p := linkProbe(t, s, filepath.Join(t.TempDir(), "keep.db"))
	file, err := s.Upload(noise(size<<20, 7), whatsmeow.MediaDocument)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Send(file.Document("big.pdf")); err != nil {
		t.Fatal(err)
	}
	id := strings.Fields(p.wait("message"))[3]
	t.Logf("highest memory before: %s", memory(t, p.cmd.Process.Pid))
	begin := time.Now()
	p.say("fetch " + minaLID.String() + " " + id)
	p.waitLong("file "+id+" FileState.Ready", 10*time.Minute)
	t.Logf("%d MB are here after %v, highest memory %s", size, time.Since(begin).Round(time.Millisecond), memory(t, p.cmd.Process.Pid))
}
