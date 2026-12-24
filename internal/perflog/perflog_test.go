package perflog

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func unpack(t *testing.T, gz []byte) string {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func write(t *testing.T, dir, name, text string, at time.Time) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, at, at); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFind(t *testing.T) {
	const client = `C:\D2\hellforged-d2r\d2r-client.exe`
	start := time.Date(2026, 12, 24, 10, 0, 0, 600e6, time.Local)
	end := start.Add(time.Hour)
	run := Run{Client: client, Start: start, End: end}
	name := func(at time.Time, pid int) string { return fmt.Sprintf("%s-%d.txt", at.UTC().Format(stamp), pid) }
	log := func(program string) string {
		return "\n[    0.000 s] run: d2r-client 0.1.0 commit unknown (not a CI build), " + program + " (perf-log 1217; x, beta 0.1.90), run id 0123456789abcdef\n"
	}
	const again = `%USERPROFILE%\AppData\Local\d2r-client\app\d2r-client.exe`
	own := log(again)
	type file struct {
		name, text string
		at         time.Time
	}

	cases := []struct {
		what  string
		files []file
		want  string
		err   error
	}{
		{"nothing", nil, "", nil},
		// Its process is one of its own, not the one the launcher started.
		{"its own", []file{{name(start.Add(3*time.Second), 9), own, end}}, name(start.Add(3*time.Second), 9), nil},
		{"named in the second it began", []file{{name(start, 9), own, end}}, name(start, 9), nil},
		{"run in place", []file{{name(start, 9), log(`c:\d2\Hellforged-D2R\d2r-client.exe`), end}}, name(start, 9), nil},
		{"another program", []file{{name(start, 9), log(`C:\D2\other-d2r\d2r-client.exe`), end}}, "", ErrOther},
		{"no program", []file{{name(start, 9), "hello\n", end}}, "", ErrOther},
		{"before", []file{{name(start.Add(-time.Second), 9), own, end}}, "", nil},
		{"later", []file{{name(start.Add(3*time.Minute), 9), own, end}}, "", nil},
		{"written on after the run", []file{{name(start, 9), own, end.Add(time.Minute)}}, "", ErrOther},
		{"not written since", []file{{name(start, 9), own, start.Add(-time.Hour)}}, "", ErrOther},
		{"unfinished", []file{{name(start, 9) + ".part", own, end}}, name(start, 9) + ".part", nil},
		{"both", []file{{name(start, 9) + ".part", own, end}, {name(start, 9), own, end}}, name(start, 9), nil},
		{"two", []file{{name(start, 9), own, end}, {name(start.Add(time.Minute), 10), own, end}}, "", ErrAmbiguous},
		{"other names", []file{{"perf-log.txt", own, end}, {"x-9.txt", own, end}, {"99999999-999999-9.txt", own, end}, {name(start, 9) + ".bak", own, end}}, "", nil},
	}
	for _, c := range cases {
		t.Run(c.what, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.files {
				write(t, dir, f.name, f.text, f.at)
			}
			got, err := Find(dir, run)
			if c.want != "" {
				c.want = filepath.Join(dir, c.want)
			}
			if got != c.want || !errors.Is(err, c.err) {
				t.Errorf("Find = %q, %v; want %q, %v", got, err, c.want, c.err)
			}
		})
	}
	if got, err := Find(filepath.Join(t.TempDir(), "none"), run); got != "" || err != nil {
		t.Errorf("no folder: %q, %v", got, err)
	}

	dir := t.TempDir()
	write(t, dir, name(start.Add(time.Minute), 9), own, end)
	// A run that ended at once bounds the name too.
	if got, _ := Find(dir, Run{Client: client, Start: start, End: start.Add(10 * time.Second)}); got != "" {
		t.Errorf("a log begun after the run ended = %q", got)
	}
	// One whose end nobody saw.
	if got, err := Find(dir, Run{Client: client, Start: start}); got == "" || err != nil {
		t.Errorf("a run without an end: %q, %v", got, err)
	}
	if got, err := Find(dir, Run{Client: client, Start: start, End: end, Mixed: true}); got != "" || !errors.Is(err, ErrAmbiguous) {
		t.Errorf("a run beside another server's: %q, %v", got, err)
	}
}

// Two servers' clients started together can't be told apart, whichever of
// their logs is to be sent.
func TestMixedRuns(t *testing.T) {
	t0 := time.Now()
	cases := []struct {
		what string
		a, b Run
		want bool
	}{
		{"together", Run{Server: "a", Start: t0}, Run{Server: "b", Start: t0.Add(time.Minute), NoSend: true}, true},
		{"the other not sent, first", Run{Server: "b", Start: t0, NoSend: true}, Run{Server: "a", Start: t0.Add(time.Minute)}, true},
		{"long after the other began", Run{Server: "a", Start: t0}, Run{Server: "b", Start: t0.Add(time.Hour)}, false},
		{"after the other ended", Run{Server: "a", Start: t0, End: t0.Add(5 * time.Second)}, Run{Server: "b", Start: t0.Add(10 * time.Second)}, false},
		{"the same server", Run{Server: "a", Start: t0}, Run{Server: "a", Start: t0.Add(time.Minute)}, false},
	}
	for _, c := range cases {
		j := OpenJournal(t.TempDir())
		j.Add(c.a)
		j.Add(c.b)
		for _, r := range j.read().Runs {
			if r.Mixed != c.want {
				t.Errorf("%s: %s mixed = %v", c.what, r.Server, r.Mixed)
			}
		}
	}

	// One noted only for that goes once it no longer matters.
	j := OpenJournal(t.TempDir())
	j.Add(Run{Server: "b", Start: t0, NoSend: true})
	if len(j.Runs()) != 0 {
		t.Error("offered to be sent")
	}
	j.Add(Run{Server: "a", Start: t0.Add(time.Hour)})
	if n := len(j.read().Runs); n != 1 {
		t.Errorf("%d kept", n)
	}
}

const runLine = `[    0.000 s] run: d2r-client 0.1.0 commit abc123, C:\Users\Max Muster\d2r\d2r-client.exe (perf-log 1217; the program's fixed crate version, beta 0.1.90), run id 0123456789abcdef` + "\n"

func TestScrubber(t *testing.T) {
	s := NewScrubber(`C:\Users\Max Muster`, "Max", "Max Muster", "beta", "x", "")
	cases := []struct{ in, want string }{
		// The folder and the client's own words around it stay readable.
		{runLine, `[    0.000 s] run: d2r-client 0.1.0 commit abc123, C:\Users\<user>\d2r\d2r-client.exe (perf-log 1217; the program's fixed crate version, beta 0.1.90), run id 0123456789abcdef` + "\n"},
		{`[ 1.0 s] note: c:/users/max muster/x and C:\\Users\\Max Muster\\x`, `[ 1.0 s] note: c:/users/<user>/x and C:\\Users\\<user>\\x`},
		{`[ 1.0 s] note: hello max, Maximum MAX.`, `[ 1.0 s] note: hello <user>, Maximum <user>.`},
		// A player called Max keeps his frame times.
		{`[ 1.0 s] 1.00 s: 60 frames, frame ms avg 1.0, max 2.0; act 1 area 1, x`, `[ 1.0 s] 1.00 s: 60 frames, frame ms avg 1.0, max 2.0; act 1 area 1, x`},
		// The display's refresh rate is no refresh token.
		{`[ 1.0 s] display: adapter X (Dx12, a, driver 1 ), refresh 60.00 Hz`, `[ 1.0 s] display: adapter X (Dx12, a, driver 1 ), refresh 60.00 Hz`},
		{`[ 1.0 s] note: Ticket abc`, ""},
		{`[ 1.0 s] note: D2R_TUNNEL_TOKEN`, ""},
		{`[ 1.0 s] note: password x`, ""},
		{`[ 1.0 s] note: Authorization: x`, ""},
		{`[ 1.0 s] slow frame 9 ms; loaded: C:\Users\Max Muster\token.sprite`, ""},
	}
	for _, c := range cases {
		got, ok := s.Line(c.in)
		if ok != (c.want != "") || (ok && got != c.want) {
			t.Errorf("Line(%q) = %q, %v; want %q", c.in, got, ok, c.want)
		}
	}

	// A profile outside C:\Users, and a name that is itself a dropped word.
	s = NewScrubber(`D:\Profiles\tokenmaster`, "tokenmaster")
	if got, ok := s.Line(`[ 1.0 s] note: d:\profiles\Tokenmaster\a, tokenmaster`); !ok || got != `[ 1.0 s] note: <home>\a, <user>` {
		t.Errorf("Line = %q, %v", got, ok)
	}
}

func TestPack(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	ctx := context.Background()
	s := NewScrubber(`C:\Users\Max Muster`, "Max")

	p := write(t, dir, "a.txt", "\n"+runLine+"[ 1.0 s] note: ticket\r\n[ 2.0 s] note: kept\r\n"+strings.Repeat("y", 2*maxLine)+"\n[ 3.0 s] note: too\n[ 4.0 s] no", now)
	before, _ := os.ReadFile(p)
	gz, err := Pack(ctx, p, s)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := s.Line(runLine)
	if got := unpack(t, gz); got != want+"[ 2.0 s] note: kept\r\n[ 3.0 s] note: too\n" {
		t.Errorf("packed %q", got)
	}
	if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
		t.Error("the player's file was changed")
	}

	for what, text := range map[string]string{"empty": "", "another file": "hello\n" + runLine, "cut in its first line": strings.TrimSpace(runLine)} {
		if _, err := Pack(ctx, write(t, dir, "b.txt", text, now), s); !errors.Is(err, ErrNotLog) {
			t.Errorf("%s: %v", what, err)
		}
	}

	// Too large as it is, and too large once packed.
	big := write(t, dir, "c.txt", runLine, now)
	if err := os.Truncate(big, MaxText+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(ctx, big, s); !errors.Is(err, ErrTooBig) {
		t.Errorf("a file over the limit: %v", err)
	}
	var noise strings.Builder
	noise.WriteString(runLine)
	r := rand.New(rand.NewSource(1))
	for noise.Len() < 12<<20 {
		fmt.Fprintf(&noise, "%x%x%x%x\n", r.Uint64(), r.Uint64(), r.Uint64(), r.Uint64())
	}
	if _, err := Pack(ctx, write(t, dir, "d.txt", noise.String(), now), s); !errors.Is(err, ErrTooBig) {
		t.Errorf("a log that doesn't pack: %v", err)
	}

	stopped, stop := context.WithCancel(ctx)
	stop()
	if _, err := Pack(stopped, p, s); !errors.Is(err, context.Canceled) {
		t.Errorf("stopped: %v", err)
	}
}

func TestJournal(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "perf")
	j := OpenJournal(dir)
	if len(j.Runs()) != 0 || j.Sent("a") {
		t.Error("a new journal isn't empty")
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("written with nothing to keep")
	}

	k1, err := j.Add(Run{Server: "s", Account: "1"})
	k2, err2 := j.Add(Run{Server: "s", Account: "2"})
	if err != nil || err2 != nil || k1 == k2 || k1 == 0 {
		t.Fatal(k1, k2, err, err2)
	}
	j.Update(k2, func(r *Run) { r.Tries = 3 })
	j.Done(k1, "a.txt")

	// All of it is there for the next launcher.
	j = OpenJournal(dir)
	if runs := j.Runs(); len(runs) != 1 || runs[0].Account != "2" || runs[0].Tries != 3 || !j.Sent("a.txt") {
		t.Errorf("runs = %+v", runs)
	}
	j.Pause("https://a", time.Now().Add(time.Hour))
	if time.Until(j.PausedUntil("https://a")) < 59*time.Minute || !j.PausedUntil("https://b").IsZero() {
		t.Error("the pause isn't kept, or is every server's")
	}

	for i := range keepRuns + 5 {
		j.Add(Run{Account: fmt.Sprint(100 + i)})
		j.Done(-1, fmt.Sprint("log", i))
	}
	if runs := j.Runs(); len(runs) != keepRuns || runs[0].Account != "105" {
		t.Errorf("%d runs kept, from %s", len(runs), runs[0].Account)
	}
	for i := range keepSent {
		j.Done(-1, fmt.Sprint("more", i))
	}
	if n := len(j.read().Sent); n != keepSent {
		t.Errorf("%d sent kept", n)
	}
	if !j.Sent(fmt.Sprint("more", keepSent-1)) {
		t.Error("the newest was dropped")
	}

	// A broken journal starts again rather than stopping anything.
	os.WriteFile(j.file, []byte("{"), 0o600)
	if _, err := j.Add(Run{Account: "7"}); err != nil || len(j.Runs()) != 1 {
		t.Error("a broken journal", err)
	}
}

// BenchmarkPack is a 20 MB log, the client's largest.
func BenchmarkPack(b *testing.B) {
	line := `[   21.672 s] slow frame 75.7 ms (target 16.7): between 0.4, world 60.0; loaded: other threads: game storage read data/hd/global/ui/automap/tiles.sprite 19.0 ms [automap]` + "\n"
	p := filepath.Join(b.TempDir(), "a.txt")
	os.WriteFile(p, []byte(runLine+strings.Repeat(line, 20<<20/len(line))), 0o644)
	s := NewScrubber(`C:\Users\Max Muster`, "Max")
	for b.Loop() {
		if _, err := Pack(context.Background(), p, s); err != nil {
			b.Fatal(err)
		}
	}
}
