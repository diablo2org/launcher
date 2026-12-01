package core

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/crash"
	"github.com/diablo2org/launcher/internal/fetch"
	"github.com/diablo2org/launcher/internal/launch"
	"github.com/diablo2org/launcher/internal/store"
)

// crashSite is an authd that takes crash reports.
type crashSite struct {
	mu      sync.Mutex
	reports []crash.Report
	auths   []string
	status  int
	got     chan struct{}
}

func withCrashes(t *testing.T, h *harness) *crashSite {
	t.Helper()
	valid := withAuthd(t, h)
	valid["r1"] = true
	cs := &crashSite{status: http.StatusOK, got: make(chan struct{}, 10)}
	h.site.mu.Lock()
	h.site.handlers["/auth/download-token"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) != "r1" {
			http.Error(w, `{"error":"no"}`, http.StatusUnauthorized)
			return
		}
		io.WriteString(w, `{"token":"dl-token","channels":["beta"],"expires_in":14400}`)
	}
	h.site.handlers["/auth/crash"] = func(w http.ResponseWriter, r *http.Request) {
		var rep crash.Report
		body, _ := io.ReadAll(r.Body)
		cs.mu.Lock()
		status := cs.status
		cs.auths = append(cs.auths, r.Header.Get("Authorization"))
		if status == http.StatusOK && json.Unmarshal(body, &rep) == nil {
			cs.reports = append(cs.reports, rep)
		}
		cs.mu.Unlock()
		defer func() { cs.got <- struct{}{} }()
		if status != http.StatusOK {
			http.Error(w, `{"error":"later"}`, status)
			return
		}
		io.WriteString(w, `{"id":"`+rep.ID+`","status":"stored"}`)
	}
	h.site.mu.Unlock()

	// Logged in, as LogIn leaves it.
	if err := h.store.SetLogin("slash", &store.Login{Account: "dc42", Refresh: "r1", Service: h.site.url("/auth")}); err != nil {
		t.Fatal(err)
	}
	return cs
}

func (cs *crashSite) wait(t *testing.T) {
	t.Helper()
	select {
	case <-cs.got:
	case <-time.After(5 * time.Second):
		t.Fatal("no crash report arrived")
	}
}

func (cs *crashSite) count() int {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return len(cs.auths)
}

// crashTemp points the manager's crash reporting at a temp folder of its
// own, and returns a func that writes a crash folder there as the game's
// crash handler does.
func crashTemp(t *testing.T, m *Manager) func(at time.Time) {
	t.Helper()
	temp := t.TempDir()
	cs := m.crashState()
	cs.tempDirs = func() []string { return []string{temp} }
	cs.settle = 0

	fixture, err := os.ReadFile(filepath.Join("..", "crash", "testdata", "Crash.txt"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(fixture), `\hellforged\`, `\slash\`)
	return func(at time.Time) {
		dir := filepath.Join(temp, "BlizzardError", at.Format("2006-01-02 15.04.05"))
		os.MkdirAll(dir, 0o755)
		p := filepath.Join(dir, "Crash.txt")
		os.WriteFile(p, []byte(text), 0o644)
		os.Chtimes(p, at, at)
	}
}

func TestCrashReportAfterExit(t *testing.T) {
	h := newHarness(t)
	site := withCrashes(t, h)
	ctx := context.Background()
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	writeCrash := crashTemp(t, h.m)

	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	box := h.started[0]
	if box.Ended == nil {
		t.Fatal("the box isn't watched")
	}
	if p := h.m.crashState().journal.Pendings(); len(p) != 1 || p[0].Server != "slash" {
		t.Fatalf("pending = %+v", p)
	}

	writeCrash(time.Now())
	box.Ended(0xC0000005)
	site.wait(t)

	site.mu.Lock()
	rep, auth := site.reports[0], site.auths[0]
	site.mu.Unlock()
	if auth != "Bearer dl-token" {
		t.Errorf("Authorization = %q", auth)
	}
	if rep.Version != "1" || rep.Channel != "beta" || len(rep.ID) != 32 || rep.Time == 0 {
		t.Errorf("report = %+v", rep)
	}
	if !strings.HasPrefix(rep.Fault, "access violation at Game.exe+0x266f1c") || rep.Frames[0] != "Game.exe+0x266f1c" {
		t.Errorf("fault %q, frames %q", rep.Fault, rep.Frames)
	}
	if c := rep.Files["Crash.txt"]; !strings.Contains(c, `C:\Users\<user>\Games\Diablo II\slash\Game.exe`) || strings.Contains(c, "Sean") {
		t.Errorf("Crash.txt = %q", c)
	}

	// Once the box's end is dealt with, it's no longer pending.
	waitFor(t, func() bool { return len(h.m.crashState().journal.Pendings()) == 0 })

	// The same crash, seen again by another box, isn't sent twice.
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	h.started[0].Ended(0xC0000005)
	waitFor(t, func() bool { return len(h.m.crashState().journal.Pendings()) == 0 })
	if n := site.count(); n != 1 {
		t.Errorf("%d reports sent, want 1", n)
	}

	// A clean exit sends nothing.
	h.started = nil
	h.m.Play(ctx, "slash")
	h.started[0].Ended(0)
	waitFor(t, func() bool { return len(h.m.crashState().journal.Pendings()) == 0 })
	if n := site.count(); n != 1 {
		t.Errorf("%d reports sent after a clean exit, want 1", n)
	}
}

func TestCrashReportAtNextStart(t *testing.T) {
	h := newHarness(t)
	site := withCrashes(t, h)
	ctx := context.Background()
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	writeCrash := crashTemp(t, h.m)

	// The game crashes after the launcher was closed: the box's exit is
	// never seen.
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	writeCrash(time.Now())

	// The authd is busy at the next start: the report waits.
	site.mu.Lock()
	site.status = http.StatusTooManyRequests
	site.mu.Unlock()
	next := restart(t, h)
	next.crashState().tempDirs = h.m.crashState().tempDirs
	next.ResumeCrashReports(ctx)
	if n := site.count(); n != 1 {
		t.Fatalf("%d tries, want 1", n)
	}
	if q := next.crashState().journal.Queued(); len(q) != 1 {
		t.Fatalf("queued = %+v", q)
	}
	// The pending box is kept, as the game may still be running.
	if p := next.crashState().journal.Pendings(); len(p) != 1 {
		t.Errorf("pending = %+v", p)
	}

	// The next start sends it, once.
	site.mu.Lock()
	site.status = http.StatusOK
	site.mu.Unlock()
	again := restart(t, h)
	again.crashState().tempDirs = h.m.crashState().tempDirs
	again.ResumeCrashReports(ctx)
	site.mu.Lock()
	sent := len(site.reports)
	site.mu.Unlock()
	if sent != 1 {
		t.Errorf("%d reports stored, want 1", sent)
	}
	if q := again.crashState().journal.Queued(); len(q) != 0 {
		t.Errorf("still queued: %+v", q)
	}
	again.ResumeCrashReports(ctx)
	if n := site.count(); n != 2 {
		t.Errorf("%d tries in all, want 2", n)
	}
}

func TestCrashReportsOff(t *testing.T) {
	h := newHarness(t)
	withCrashes(t, h)
	ctx := context.Background()
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	if !h.m.CrashReports() {
		t.Fatal("crash reports are off by default")
	}
	if err := h.m.SetCrashReports(false); err != nil {
		t.Fatal(err)
	}
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if h.started[0].Ended != nil {
		t.Error("a box is watched with crash reports off")
	}
	if st, _ := h.store.Load(); !st.CrashReportsOff {
		t.Error("the setting wasn't saved")
	}
}

func TestNoCrashWatchWithoutAuthd(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if h.started[0].Ended != nil {
		t.Error("a server without authd is watched")
	}
	if _, err := os.Stat(filepath.Join(h.store.Dir(), "crash")); !os.IsNotExist(err) {
		t.Errorf("crash folder written: %v", err)
	}
	h.m.ResumeCrashReports(ctx)
	if _, err := os.Stat(filepath.Join(h.store.Dir(), "crash")); !os.IsNotExist(err) {
		t.Errorf("crash folder written at start: %v", err)
	}
}

// restart is a new manager on the harness's store, as the next launcher
// start would have.
func restart(t *testing.T, h *harness) *Manager {
	t.Helper()
	l := launch.New(&fakeRegistry{values: map[string]string{}}, func(b launch.Box) error { return nil })
	m, err := New(h.store, DirListing(h.listing), l, fetch.WithHTTPClient(h.site.srv.Client()))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
