package crash

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// testdata/Crash.txt and testdata/D2261201.txt are synthetic: written for
// these tests from the format strings in 1.14d's Game.exe (its ErrorManager
// and stack crawl) and the frames of a real crash's stack, not copied from a
// player's machine. The names and paths in them are made up.

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestParse(t *testing.T) {
	info := Parse(fixture(t, "Crash.txt"))

	if !strings.HasPrefix(info.Summary, "ACCESS_VIOLATION (The instruction at 0x00666F1C") {
		t.Errorf("summary = %q", info.Summary)
	}
	wantFrames := []string{
		"Game.exe+0x266f1c", "Game.exe+0x273a83", "Game.exe+0x273f5d",
		"glide3x.dll+0x27bd5", "Game.exe+0x24250c", "Game.exe+0x2681c0", "KERNEL32.DLL+0x1fa29",
	}
	if !reflect.DeepEqual(info.Frames, wantFrames) {
		t.Errorf("frames = %q\nwant     %q", info.Frames, wantFrames)
	}
	if info.Addresses[0] != "0x00666F1C" || len(info.Addresses) != len(wantFrames) {
		t.Errorf("addresses = %q", info.Addresses)
	}
	if !strings.HasPrefix(info.Registers, "eax=0x00000040 ebx=0x0b5c2e00 ecx=0x00000000") || !strings.Contains(info.Registers, "eip=0x00666f1c") {
		t.Errorf("registers = %q", info.Registers)
	}
	if got, want := info.Fault(), "access violation at Game.exe+0x266f1c (The instruction at 0x00666F1C referenced memory at 0x00000040. The memory could not be read.)"; got != want {
		t.Errorf("fault = %q\nwant    %q", got, want)
	}
}

func TestParseWithoutBlocks(t *testing.T) {
	// No summary or Assertion block: the frames before the threads, an
	// address outside any known module kept as it is.
	info := Parse("DBG-ADDR<00401000>(\"\")\nDBG-ADDR<12345678>(\"\")\nThreads:\nDBG-ADDR<00402000>(\"\")\n")
	if !reflect.DeepEqual(info.Frames, []string{"Game.exe+0x1000", "0x12345678"}) || info.Summary != "" || info.Fault() != "" {
		t.Errorf("info = %+v", info)
	}
	if info := Parse(""); info.Frames != nil || info.Registers != "" {
		t.Errorf("empty: %+v", info)
	}
}

func TestScrub(t *testing.T) {
	in := strings.Join([]string{
		`<Process.Path> C:\Users\Sean Smith\Games\Diablo II\hellforged\Game.exe`,
		`D2UP_TICKET=abc handed over`,
		`refresh token r1`,
		`Authorization: Bearer x`,
		`Cookie: a=b`,
		`password=hunter2`,
		`json "c:\\users\\sean\\x"`,
		`forward C:/Users/sean/x`,
		`wine Z:\home\sean\Games\x and /Users/sean/Library and drive_c/users/sean/Temp`,
		`Computer name: SEANS-PC`,
		`Local IP: 192.168.1.20`,
		`elsewhere D:\Profiles\sean\x`,
		`key ABCD-EFGH-JKLM-NPQR-TVWX-YZ23-4`,
		`fine line`,
	}, "\n")
	got := Scrub(in, `D:\Profiles\sean`)

	for _, gone := range []string{"Sean", "sean", "abc", "r1", "hunter2", "Bearer", "a=b", "SEANS-PC", "192.168"} {
		if strings.Contains(got, gone) {
			t.Errorf("%q left in:\n%s", gone, got)
		}
	}
	for _, want := range []string{
		`C:\Users\<user>\Games\Diablo II\hellforged\Game.exe`,
		`"c:\\users\\<user>\\x"`,
		`C:/Users/<user>/x`,
		`Z:\home\<user>\Games`, `/Users/<user>/Library`, `drive_c/users/<user>/Temp`,
		`Computer name: <computer>`, `Local IP: <ip>`, `<home>\x`, "fine line",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing from:\n%s", want, got)
		}
	}
}

// game sets up a server folder and a temp folder, and a crash folder in the
// temp folder as the game's crash handler writes it.
type game struct {
	server, temp, folder string
	start                time.Time
}

func newGame(t *testing.T) *game {
	t.Helper()
	root := t.TempDir()
	g := &game{server: filepath.Join(root, "Diablo II", "hellforged"), temp: filepath.Join(root, "Temp")}
	os.MkdirAll(g.server, 0o755)
	os.MkdirAll(g.temp, 0o755)
	g.start = time.Now().Add(-time.Minute)
	return g
}

func (g *game) crashFolder(t *testing.T, at time.Time) {
	t.Helper()
	g.folder = filepath.Join(g.temp, "BlizzardError", at.Format("2006-01-02 15.04.05"))
	os.MkdirAll(g.folder, 0o755)
	write(t, filepath.Join(g.folder, "Crash.txt"), fixture(t, "Crash.txt"), at)
	write(t, filepath.Join(g.folder, "D2261201.txt"), fixture(t, "D2261201.txt"), at)
	write(t, filepath.Join(g.folder, "Minidump.dmp"), "MDMP\x93\xa7\x00\x00binary", at)
}

func write(t *testing.T, p, data string, mod time.Time) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
}

func (g *game) run(code uint32, known bool) Run {
	return Run{ServerDir: g.server, Start: g.start, End: time.Now(), Code: code, CodeKnown: known, TempDirs: []string{g.temp}, Patterns: []string{"logs/*.log"}}
}

func TestFindCrashFolder(t *testing.T) {
	g := newGame(t)
	during := time.Now().Add(-10 * time.Second)
	before := g.start.Add(-time.Hour)
	g.crashFolder(t, during)

	// The server folder: the game's log and d2gl.log from this run, an old
	// log from before it, the server's own log by its pattern, a DLL the
	// frames name.
	write(t, filepath.Join(g.server, "D2261201.txt"), fixture(t, "D2261201.txt")+"19:14:38.000    more after the copy\n", during)
	write(t, filepath.Join(g.server, "d2gl.log"), "== D2GL v1.3.3 logging started. ==\n[19:02:12][INFO] Renderer Api: Glide\n", during)
	write(t, filepath.Join(g.server, "old.log"), "from last week\n", before)
	write(t, filepath.Join(g.server, "logs", "Hellforged.log"), "hf: started for C:\\Users\\Sean\\x\n", during)
	write(t, filepath.Join(g.server, "notes.txt"), "not a log\n", during)
	write(t, filepath.Join(g.server, "glide3x.dll"), "d2gl glide", before)

	// Under Wine the exit code says nothing: the folder alone is the crash.
	rep := Find(g.run(0, false))
	if rep == nil {
		t.Fatal("no crash found")
	}
	if len(rep.ID) != 32 {
		t.Errorf("id = %q", rep.ID)
	}
	if !strings.HasPrefix(rep.Fault, "access violation at Game.exe+0x266f1c (The instruction at 0x00666F1C") {
		t.Errorf("fault = %q", rep.Fault)
	}
	if rep.Frames[0] != "Game.exe+0x266f1c" || rep.BlizzardFrames[0] != "0x00666F1C" || !strings.HasPrefix(rep.Registers, "eax=") {
		t.Errorf("frames %q, blizzard %q, registers %q", rep.Frames, rep.BlizzardFrames, rep.Registers)
	}
	sum := sha256.Sum256([]byte("d2gl glide"))
	if !reflect.DeepEqual(rep.Modules, map[string]string{"glide3x.dll": hex.EncodeToString(sum[:])}) {
		t.Errorf("modules = %v", rep.Modules)
	}
	if rep.Time != during.Unix() {
		t.Errorf("time = %d, want %d", rep.Time, during.Unix())
	}

	var names []string
	for n := range rep.Files {
		names = append(names, n)
	}
	want := []string{"Crash.txt", "D2261201.txt", "d2gl.log", "logs/Hellforged.log"}
	if !sameSet(names, want) {
		t.Errorf("files = %q, want %q", names, want)
	}
	// The server folder's log, not the crash folder's copy; scrubbed.
	if d2 := rep.Files["D2261201.txt"]; !strings.Contains(d2, "more after the copy") || strings.Contains(d2, "D2UP_TICKET") || strings.Contains(d2, "Sean") {
		t.Errorf("D2 log = %q", d2)
	}
	if c := rep.Files["Crash.txt"]; strings.Contains(c, "Sean") || !strings.Contains(c, `C:\Users\<user>\Games`) {
		t.Errorf("Crash.txt not scrubbed:\n%s", c)
	}

	// Found again, it has the same id, so it is sent once.
	if again := Find(g.run(0, false)); again == nil || again.ID != rep.ID {
		t.Errorf("second find: %+v", again)
	}
}

func TestFindIgnores(t *testing.T) {
	g := newGame(t)

	// A clean exit with no crash folder, and the codes that aren't crashes.
	for _, code := range []uint32{0, 1, 0xFFFFFFFF, 0xC000013A} {
		if rep := Find(g.run(code, true)); rep != nil {
			t.Errorf("exit 0x%X: %+v", code, rep)
		}
	}
	// Wine's exit code is never taken as a crash.
	if rep := Find(g.run(0xC0000005, false)); rep != nil {
		t.Errorf("wine exit: %+v", rep)
	}

	// A crash folder from before the run.
	g.crashFolder(t, g.start.Add(-time.Hour))
	if rep := Find(g.run(0, true)); rep != nil {
		t.Errorf("old crash folder taken: %+v", rep)
	}

	// One from another server's game.
	other := newGame(t)
	other.server = filepath.Join(filepath.Dir(other.server), "slashdiablo")
	os.MkdirAll(other.server, 0o755)
	other.crashFolder(t, time.Now().Add(-5*time.Second))
	if rep := Find(other.run(0, true)); rep != nil {
		t.Errorf("another server's crash taken: %+v", rep)
	}
}

func TestFindByExitCode(t *testing.T) {
	g := newGame(t)
	write(t, filepath.Join(g.server, "D2261201.txt"), "19:14:37.090    Unrecoverable internal error 6f8a1c00\n", time.Now())

	// No crash folder: the exit code is the crash, and the game's log gives
	// the fault.
	rep := Find(g.run(0xC0000005, true))
	if rep == nil || rep.Fault != "Unrecoverable internal error 6f8a1c00" || len(rep.ID) != 32 || rep.Frames != nil {
		t.Fatalf("report = %+v", rep)
	}

	// Nothing else to go on: the code itself.
	os.Remove(filepath.Join(g.server, "D2261201.txt"))
	rep = Find(g.run(0xC0000409, true))
	if rep == nil || rep.Fault != "the game exited with 0xC0000409 (stack buffer overrun)" {
		t.Fatalf("report = %+v", rep)
	}
	if again := Find(g.run(0xC0000409, true)); again.ID == rep.ID {
		t.Error("two crashes known only by their codes share an id")
	}
}

func TestCaps(t *testing.T) {
	g := newGame(t)
	now := time.Now()
	big := strings.Repeat("old line\n", 20000) + "the newest line\n"
	write(t, filepath.Join(g.server, "d2gl.log"), big, now)
	for _, n := range []string{"a.log", "b.log", "c.log", "d.log", "e.log", "f.log", "g.log"} {
		write(t, filepath.Join(g.server, n), strings.Repeat("x", 100)+"\n", now)
	}

	rep := Find(g.run(0xC0000005, true))
	if rep == nil {
		t.Fatal("no crash")
	}
	// A log keeps its end, at most MaxFile.
	if l := rep.Files["d2gl.log"]; len(l) > MaxFile || !strings.HasSuffix(l, "the newest line\n") {
		t.Errorf("d2gl.log: %d bytes, ends %q", len(l), l[len(l)-20:])
	}
	if len(rep.Files) != maxServerFiles {
		t.Errorf("%d server files, want %d", len(rep.Files), maxServerFiles)
	}

	// Encode fits the limit by leaving files out, least useful last.
	data, err := rep.Encode(1 << 20)
	if err != nil || len(data) > 1<<20 {
		t.Fatalf("Encode: %d bytes, %v", len(data), err)
	}
	small, err := rep.Encode(4 << 10)
	if err != nil || len(small) > 4<<10 {
		t.Fatalf("Encode small: %d bytes, %v", len(small), err)
	}
	var back Report
	if err := json.Unmarshal(small, &back); err != nil || back.Fault == "" || len(back.Files) >= len(rep.Files) {
		t.Errorf("small report: %+v, %v", back, err)
	}
	if _, err := rep.Encode(50); err != ErrTooLarge {
		t.Errorf("Encode(50) = %v", err)
	}
}

func TestCrashTxtKeepsItsHead(t *testing.T) {
	g := newGame(t)
	g.crashFolder(t, time.Now())
	text := fixture(t, "Crash.txt") + strings.Repeat("Stack bytes:\n 01020304\n", 10000)
	write(t, filepath.Join(g.folder, "Crash.txt"), text, time.Now())

	rep := Find(g.run(0, false))
	c := rep.Files["Crash.txt"]
	if len(c) > MaxFile+16 || !strings.Contains(c, "<Inspector.Summary:>") || !strings.HasSuffix(c, "[cut]\n") {
		t.Errorf("Crash.txt: %d bytes", len(c))
	}
}

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	m := map[string]bool{}
	for _, s := range a {
		m[s] = true
	}
	for _, s := range b {
		if !m[s] {
			return false
		}
	}
	return true
}

func TestJournal(t *testing.T) {
	j := OpenJournal(filepath.Join(t.TempDir(), "crash"))

	if j.Sent("0123456789abcdef") {
		t.Error("sent before marking")
	}
	if err := j.MarkSent("0123456789abcdef"); err != nil || !j.Sent("0123456789abcdef") {
		t.Errorf("MarkSent: %v", err)
	}

	key, err := j.AddPending(Pending{Server: "hellforged", ServerDir: "/x/hellforged", Start: time.Unix(100, 0)})
	if err != nil {
		t.Fatal(err)
	}
	if p := j.Pendings(); len(p) != 1 || p[0].Key != key || p[0].Server != "hellforged" || !p[0].Start.Equal(time.Unix(100, 0)) {
		t.Errorf("pendings = %+v", p)
	}
	j.RemovePending(key)
	if p := j.Pendings(); len(p) != 0 {
		t.Errorf("after remove: %+v", p)
	}

	for i := 0; i < keepQueued+3; i++ {
		id := strings.Repeat("a", 15) + string("0123456789abcdef"[i])
		if err := j.Queue(Queued{ID: id, Server: "hellforged", Body: json.RawMessage(`{}`), Queued: time.Now().Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	q := j.Queued()
	if len(q) != keepQueued || q[0].ID != strings.Repeat("a", 15)+"3" {
		t.Errorf("queue kept %d, oldest %q", len(q), q[0].ID)
	}
	j.Unqueue(q[0].ID)
	if len(j.Queued()) != keepQueued-1 {
		t.Error("unqueue")
	}
	if err := j.Queue(Queued{ID: "../x"}); err == nil {
		t.Error("a bad id was queued")
	}
	// A report waiting over a week is dropped.
	j.Queue(Queued{ID: strings.Repeat("b", 16), Body: json.RawMessage(`{}`), Queued: time.Now().Add(-8 * 24 * time.Hour)})
	for _, q := range j.Queued() {
		if q.ID == strings.Repeat("b", 16) {
			t.Error("a stale report kept")
		}
	}
}
