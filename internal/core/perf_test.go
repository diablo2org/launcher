package core

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/perflog"
	"github.com/diablo2org/launcher/internal/store"
)

// perfSite is an authd that takes performance logs, and the PC they're on.
type perfSite struct {
	t *testing.T
	h *harness

	mu     sync.Mutex
	logs   []string
	auths  []string
	status int
	tokens int
	// during, when set, runs while a log is being received.
	during func()

	folder  string
	playing atomic.Bool
}

func (ps *perfSite) Playing([]string) (bool, error) { return ps.playing.Load(), nil }

func withPerfLogs(t *testing.T) *perfSite {
	t.Helper()
	h := newHarness(t)
	game := withD2R(t, h)
	ps := &perfSite{t: t, h: h, status: http.StatusOK, folder: filepath.Join(t.TempDir(), "perf-logs")}
	os.MkdirAll(ps.folder, 0o755)

	h.site.mu.Lock()
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"account":"dc42","ticket":"t1","name":"Sean","tunnel":"dc42.1.mac"}`)
	}
	h.site.handlers["/auth/download-token"] = func(w http.ResponseWriter, r *http.Request) {
		ps.mu.Lock()
		ps.tokens++
		ps.mu.Unlock()
		io.WriteString(w, `{"token":"dl","channels":[],"expires_in":14400}`)
	}
	h.site.handlers["/auth/perf"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		ps.mu.Lock()
		status, during := ps.status, ps.during
		ps.auths = append(ps.auths, r.Header.Get("Authorization"))
		ps.mu.Unlock()
		if during != nil {
			during()
		}
		if status != http.StatusOK {
			http.Error(w, `{"error":"no"}`, status)
			return
		}
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Errorf("not gzip: %v", err)
			return
		}
		text, _ := io.ReadAll(zr)
		ps.mu.Lock()
		ps.logs = append(ps.logs, string(text))
		ps.mu.Unlock()
		io.WriteString(w, `{"id":"x","status":"stored"}`)
	}
	h.site.mu.Unlock()

	ctx := context.Background()
	for _, id := range []string{"slash", "slash-d2r"} {
		if err := h.m.Update(ctx, id, false, nil); err != nil {
			t.Fatal(err)
		}
	}
	mod := filepath.Join(h.base, "slash", "data", "slash.mpq")
	os.MkdirAll(filepath.Dir(mod), 0o755)
	os.WriteFile(mod, []byte("mpq"), 0o644)
	if err := h.m.SetD2RPath(game); err != nil {
		t.Fatal(err)
	}
	ps.logIn("dc42")
	ps.reopen()
	return ps
}

// logIn is the login the mod server holds for both.
func (ps *perfSite) logIn(account string) {
	ps.t.Helper()
	if err := ps.h.store.SetLogin("slash", &store.Login{Account: account, Refresh: "r1", Service: ps.h.site.url("/auth")}); err != nil {
		ps.t.Fatal(err)
	}
}

// reopen has the manager forget all it holds in memory about performance
// logs, as closing and opening the launcher does.
func (ps *perfSite) reopen() {
	m := ps.h.m
	m.perf = perfLogs{}
	m.launcher.SetWatcher(ps)
	s := m.perfState()
	s.folder = func() string { return ps.folder }
	s.scrubber = func() *perflog.Scrubber { return perflog.NewScrubber(`C:\Users\Max`, "Max") }
	s.settle = time.Hour // the tests send themselves
	s.watch = 5 * time.Millisecond
}

// play starts the client, as process pid, and returns what ends it.
func (ps *perfSite) play(pid int) func() {
	ps.t.Helper()
	ps.h.started = nil
	if err := ps.h.m.Play(context.Background(), "slash-d2r"); err != nil {
		ps.t.Fatal(err)
	}
	box := ps.h.started[0]
	box.Started(pid)
	return func() {
		if box.Ended != nil {
			box.Ended(0)
		}
	}
}

// send is one round of RunPerfLogs, once the hold after Play is over.
func (ps *perfSite) send() time.Duration {
	s := ps.h.m.perfState()
	s.mu.Lock()
	s.hold = time.Time{}
	s.mu.Unlock()
	return ps.h.m.sendPerfLogs(context.Background())
}

// began is when the test's nth session began: 10 minutes apart, yesterday.
func (ps *perfSite) began(n int) time.Time {
	return time.Now().Truncate(time.Second).Add(-24*time.Hour + time.Duration(n%100)*10*time.Minute)
}

// session is the nth, played and over after 5 minutes. The run is what the
// launcher noted, moved to its time.
func (ps *perfSite) session(n int) {
	ps.t.Helper()
	before := len(ps.runs())
	ps.play(n)()
	if runs := ps.runs(); len(runs) > before {
		ps.h.m.perfState().journal.Update(runs[len(runs)-1].Key, func(r *perflog.Run) {
			r.Start = ps.began(n)
			r.End = r.Start.Add(5 * time.Minute)
		})
	}
}

// log is what the client left of the nth session: named after a process of
// its own, which the launcher never sees.
func (ps *perfSite) log(n int, ending string) string {
	ps.t.Helper()
	return ps.logAt(ps.began(n).Add(2*time.Second), n, ending)
}

func (ps *perfSite) logAt(at time.Time, n int, ending string) string {
	ps.t.Helper()
	p := filepath.Join(ps.folder, fmt.Sprintf("%s-%d.txt%s", at.UTC().Format("20060102-150405"), 7000+n, ending))
	text := fmt.Sprintf("\n[    0.000 s] run: d2r-client 0.1.0 commit abc, C:\\Users\\Max\\AppData\\Local\\d2r-client\\app\\d2r-client.exe (perf-log 1217; beta 0.1.90), run id 0123456789abcdef\n[    1.000 s] note: session %d\n[    2.000 s] note: the ticket\n", n)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		ps.t.Fatal(err)
	}
	if err := os.Chtimes(p, at.Add(4*time.Minute), at.Add(4*time.Minute)); err != nil {
		ps.t.Fatal(err)
	}
	return p
}

func (ps *perfSite) set(status int) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.status = status
}

func (ps *perfSite) want(logs, asked int) {
	ps.t.Helper()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if len(ps.logs) != logs || len(ps.auths) != asked {
		ps.t.Fatalf("%d logs taken of %d sent, want %d of %d", len(ps.logs), len(ps.auths), logs, asked)
	}
}

func (ps *perfSite) runs() []perflog.Run { return ps.h.m.perfState().journal.Runs() }

func TestPerfLogSentOnce(t *testing.T) {
	ps := withPerfLogs(t)
	ps.session(100)
	file := ps.log(100, "")
	// Logs of clients this launcher didn't start are nobody's.
	ps.log(101, "")

	if wait := ps.send(); wait != 0 {
		t.Errorf("again in %v", wait)
	}
	ps.want(1, 1)
	if ps.auths[0] != "Bearer dl" {
		t.Errorf("authorization = %q", ps.auths[0])
	}
	got := ps.logs[0]
	if !strings.Contains(got, "session 100") || strings.Contains(got, "Max") || strings.Contains(got, "ticket") || !strings.Contains(got, "beta 0.1.90") {
		t.Errorf("sent %q", got)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error("the player's log is gone")
	}

	// Not again, nor by the next launcher.
	ps.send()
	ps.reopen()
	ps.send()
	ps.want(1, 1)
	if !ps.h.m.perfState().journal.Sent(filepath.Base(file)) {
		t.Error("not remembered")
	}
}

func TestPerfLogMissedByTheLauncher(t *testing.T) {
	ps := withPerfLogs(t)
	ps.play(100)
	now := time.Now()
	os.Chtimes(ps.logAt(now, 100, ".part"), now, now)

	// The launcher was closed while the client ran, and opened again.
	ps.reopen()
	ps.playing.Store(true)
	if wait := ps.send(); wait != perfPlaying {
		t.Errorf("while playing: again in %v", wait)
	}
	ps.want(0, 0)
	// It crashed since, and left its unfinished log.
	ps.playing.Store(false)
	ps.send()
	ps.want(1, 1)
}

func TestPerfLogSetting(t *testing.T) {
	ps := withPerfLogs(t)
	if !ps.h.m.PerfLogs() {
		t.Fatal("not on by default")
	}
	// Turned off with one waiting: it's never sent.
	ps.session(100)
	ps.log(100, "")
	if err := ps.h.m.SetPerfLogs(false); err != nil {
		t.Fatal(err)
	}
	// Played while it's off: nothing is noted, nor sent once it's on.
	ps.session(101)
	ps.log(101, "")
	ps.send()
	if err := ps.h.m.SetPerfLogs(true); err != nil {
		t.Fatal(err)
	}
	ps.send()
	ps.want(0, 0)

	// Crash reports are a switch of their own.
	if err := ps.h.m.SetCrashReports(false); err != nil {
		t.Fatal(err)
	}
	ps.session(102)
	ps.log(102, "")
	ps.send()
	ps.want(1, 1)

	if st, _ := ps.h.store.Load(); st.PerfLogsOff || !st.CrashReportsOff {
		t.Errorf("state = %+v", st)
	}
}

func TestPerfLogOffline(t *testing.T) {
	ps := withPerfLogs(t)
	ps.session(100)
	ps.session(101)
	ps.log(100, "")
	ps.log(101, "")

	h := ps.h
	h.site.mu.Lock()
	token := h.site.handlers["/auth/download-token"]
	asked := 0
	h.site.handlers["/auth/download-token"] = func(w http.ResponseWriter, r *http.Request) {
		asked++
		panic(http.ErrAbortHandler) // the connection drops
	}
	h.site.mu.Unlock()
	if wait := ps.send(); wait != 5*time.Minute {
		t.Errorf("offline: again in %v", wait)
	}
	if wait := ps.send(); wait != 10*time.Minute {
		t.Errorf("still offline: again in %v", wait)
	}
	if asked != 2 {
		t.Errorf("asked %d times in two rounds", asked)
	}
	ps.want(0, 0)

	h.site.mu.Lock()
	h.site.handlers["/auth/download-token"] = token
	h.site.mu.Unlock()
	if wait := ps.send(); wait != 0 {
		t.Errorf("online: again in %v", wait)
	}
	ps.want(2, 2)
}

func TestPerfLogOnlyToItsServer(t *testing.T) {
	ps := withPerfLogs(t)
	ctx := context.Background()

	// Game.exe on the same service has no such log.
	ps.h.started = nil
	if err := ps.h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if runs := ps.runs(); len(runs) != 0 {
		t.Errorf("Game.exe noted: %+v", runs)
	}

	// Another player logged in since: not in their name.
	ps.session(100)
	ps.log(100, "")
	ps.logIn("dc43")
	if wait := ps.send(); wait != time.Hour {
		t.Errorf("another player: again in %v", wait)
	}
	ps.want(0, 0)
	ps.logIn("dc42")
	ps.send()
	ps.want(1, 1)

	// The server moved to another login service since: the log stays.
	ps.session(101)
	ps.log(101, "")
	run := ps.runs()[0]
	ps.h.m.perfState().journal.Update(run.Key, func(r *perflog.Run) { r.Service = "https://elsewhere.test/auth" })
	ps.send()
	ps.want(1, 1)
	if runs := ps.runs(); len(runs) != 0 {
		t.Errorf("still waiting: %+v", runs)
	}

	// A client of another server beside it: neither log can be told apart.
	ps.play(102)
	now := time.Now()
	os.Chtimes(ps.logAt(now, 102, ""), now, now)
	p2, err := ps.h.m.Profile(ctx, "slash-d2r")
	if err != nil {
		t.Fatal(err)
	}
	started, _ := ps.h.m.perfRun(p2, "other-d2r", "dc42", `C:\D2\other-d2r\d2r-client.exe`)
	started(1)
	ps.send()
	ps.want(1, 1)

	// The log of a server without authd is never offered.
	p, err := ps.h.m.Profile(ctx, "slash-d2r")
	if err != nil {
		t.Fatal(err)
	}
	other := *p
	other.Auth = nil
	started, _ = ps.h.m.perfRun(&other, "slash-d2r", "dc42", "d2r-client.exe")
	started(1)
	if runs := ps.runs(); len(runs) != 0 {
		t.Errorf("a run on a server without authd waits: %+v", runs)
	}
}

func TestPerfLogRefusals(t *testing.T) {
	cases := []struct {
		status   int
		min, max time.Duration
		kept     bool // the log waits
		asks     bool // a later round asks the server again at once
	}{
		{http.StatusNotFound, 23 * time.Hour, perfRefused, true, false},
		{http.StatusNotImplemented, 23 * time.Hour, perfRefused, true, false},
		{http.StatusTooManyRequests, time.Minute, 72 * time.Minute, true, false},
		{http.StatusServiceUnavailable, 5 * time.Minute, 5 * time.Minute, true, true},
		{http.StatusUnauthorized, 5 * time.Minute, 5 * time.Minute, true, true},
		{http.StatusBadRequest, 0, 0, false, false},
		{http.StatusRequestEntityTooLarge, 0, 0, false, false},
	}
	for _, c := range cases {
		t.Run(fmt.Sprint(c.status), func(t *testing.T) {
			ps := withPerfLogs(t)
			ps.session(100)
			ps.log(100, "")
			ps.set(c.status)
			if wait := ps.send(); wait < c.min || wait > c.max {
				t.Errorf("again in %v", wait)
			}
			ps.want(0, 1)
			if kept := len(ps.runs()) == 1; kept != c.kept {
				t.Errorf("kept = %v", kept)
			}

			// The next launcher knows too, and doesn't even fetch a token.
			ps.reopen()
			ps.set(http.StatusOK)
			tokens := ps.tokens
			ps.send()
			if c.asks {
				ps.want(1, 2)
				return
			}
			ps.want(0, 1)
			if ps.tokens != tokens {
				t.Error("asked for a token")
			}
			if c.kept {
				// And sends it once that's over.
				ps.h.m.perfState().journal.Pause(ps.h.site.url("/auth"), time.Now().Add(-time.Second))
				ps.send()
				ps.want(1, 2)
			}
		})
	}
}

func TestPerfLogGivenUpOn(t *testing.T) {
	ps := withPerfLogs(t)

	// Too large, and not a log: never sent, and not looked at again.
	ps.session(100)
	big := ps.log(100, "")
	if err := os.Truncate(big, perflog.MaxText+1); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(big, ps.began(100).Add(4*time.Minute), ps.began(100).Add(4*time.Minute))
	ps.session(101)
	bad := ps.log(101, "")
	fi, _ := os.Stat(bad)
	os.WriteFile(bad, []byte("something else\n"), 0o644)
	os.Chtimes(bad, fi.ModTime(), fi.ModTime())
	if wait := ps.send(); wait != 0 {
		t.Errorf("again in %v", wait)
	}
	ps.want(0, 0)

	// One the server fails on is tried a few times, not for ever.
	ps.session(102)
	ps.log(102, "")
	ps.set(http.StatusBadGateway)
	for range perfTries + 3 {
		ps.send()
	}
	ps.want(0, perfTries)

	// One that waited for weeks is forgotten, as is a run without a log.
	ps.session(103)
	ps.log(103, "")
	ps.h.m.perfState().journal.Update(ps.runs()[0].Key, func(r *perflog.Run) { r.Start = time.Now().Add(-perfWait - time.Hour) })
	ps.session(104)
	ps.set(http.StatusOK)
	ps.send()
	ps.want(0, perfTries)
	if runs := ps.runs(); len(runs) != 0 {
		t.Errorf("still waiting: %+v", runs)
	}
}

func TestPerfLogGivesWayToTheGame(t *testing.T) {
	ps := withPerfLogs(t)
	ps.session(100)
	ps.log(100, "")

	// Just after Play nothing is sent.
	if wait := ps.h.m.sendPerfLogs(context.Background()); wait <= 0 || wait > perfHold {
		t.Errorf("after Play: again in %v", wait)
	}
	ps.want(0, 0)

	// A game that starts while a log is on its way stops it, and it isn't
	// counted as a failure.
	for what, start := range map[string]func(){
		"seen running": func() { ps.playing.Store(true) },
		"Play":         func() { ps.h.m.holdPerfLogs("Game.exe") },
	} {
		ps.mu.Lock()
		n := len(ps.auths)
		ps.during = func() { start(); time.Sleep(200 * time.Millisecond) }
		ps.mu.Unlock()
		began := time.Now()
		if wait := ps.send(); wait != perfPlaying || time.Since(began) > 190*time.Millisecond {
			t.Errorf("%s: again in %v, after %v", what, wait, time.Since(began))
		}
		time.Sleep(250 * time.Millisecond)
		if runs := ps.runs(); len(runs) != 1 || runs[0].Tries != 0 {
			t.Errorf("%s: runs = %+v", what, runs)
		}
		// The server may have taken it all the same: it knows a log it
		// already has.
		ps.mu.Lock()
		if len(ps.auths) != n+1 {
			t.Errorf("%s: %d sends", what, len(ps.auths)-n)
		}
		ps.mu.Unlock()
		ps.playing.Store(false)
	}
}

func TestRunPerfLogs(t *testing.T) {
	ps := withPerfLogs(t)
	ps.h.m.perfState().settle = 0
	ctx, stop := context.WithCancel(context.Background())
	stopped := make(chan struct{})
	go func() { ps.h.m.RunPerfLogs(ctx); close(stopped) }()

	end := ps.play(100)
	now := time.Now()
	os.Chtimes(ps.logAt(now, 100, ""), now, now)
	s := ps.h.m.perfState()
	s.mu.Lock()
	s.hold = time.Time{}
	s.mu.Unlock()
	end()
	for range 200 {
		ps.mu.Lock()
		n := len(ps.logs)
		ps.mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	ps.want(1, 1)
	stop()
	select {
	case <-stopped:
	case <-time.After(time.Second):
		t.Fatal("still running")
	}

	// Nothing of the login or the log's text is in the journal.
	data, _ := os.ReadFile(filepath.Join(ps.h.store.Dir(), "perf", "journal.json"))
	if !json.Valid(data) || bytes.Contains(data, []byte("r1")) || bytes.Contains(data, []byte("note")) {
		t.Errorf("journal = %s", data)
	}
}
