package wine

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/launch"
)

// fakeRuntime is a wine that records its arguments and, for wineboot,
// makes system.reg as the real one does.
func fakeRuntime(t *testing.T, version string) (*Runtime, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in wine is a shell script")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	wine := filepath.Join(dir, "wine")
	os.WriteFile(wine, []byte(`#!/bin/sh
echo "$*" >> "`+calls+`"
[ "$1" = wineboot ] && touch "$WINEPREFIX/system.reg"
case "$*" in *"/c ver"*) echo "Microsoft Windows 10.0.19045";; esac
exit 0
`), 0o755)
	server := filepath.Join(dir, "wineserver")
	os.WriteFile(server, []byte("#!/bin/sh\nexit 0\n"), 0o755)
	return &Runtime{Version: version, Wine: wine, Wineserver: server}, calls
}

func readCalls(path string) []string {
	data, _ := os.ReadFile(path)
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 1 && lines[0] == "" {
		return nil
	}
	return lines
}

func TestPrefixEnsure(t *testing.T) {
	rt, calls := fakeRuntime(t, "11.0_1")
	p := &Prefix{Dir: filepath.Join(t.TempDir(), "prefix"), Runtime: rt}
	ctx := context.Background()

	changed, err := p.Ensure(ctx)
	if err != nil || !changed {
		t.Fatalf("first Ensure: %v, %v", changed, err)
	}
	if got := readCalls(calls); len(got) != 1 || got[0] != "wineboot -i" {
		t.Errorf("first run calls %q", got)
	}
	if target, err := os.Readlink(filepath.Join(p.Dir, "dosdevices", "z:")); err != nil || target != "/" {
		t.Errorf("z: -> %q, %v", target, err)
	}

	// Ready: nothing runs.
	os.Remove(calls)
	if changed, err := p.Ensure(ctx); err != nil || changed || readCalls(calls) != nil {
		t.Errorf("second Ensure: %v, %v, calls %q", changed, err, readCalls(calls))
	}

	// A new runtime updates the prefix.
	rt.Version = "11.0_2"
	if changed, err := p.Ensure(ctx); err != nil || !changed {
		t.Fatalf("after an upgrade: %v, %v", changed, err)
	}
	if got := readCalls(calls); len(got) != 1 || got[0] != "wineboot -u" {
		t.Errorf("upgrade calls %q", got)
	}

	// A missing Z: drive is put back.
	z := filepath.Join(p.Dir, "dosdevices", "z:")
	os.Remove(z)
	os.Symlink("/tmp", z)
	if _, err := p.Ensure(ctx); err != nil {
		t.Fatal(err)
	}
	if target, _ := os.Readlink(z); target != "/" {
		t.Errorf("z: -> %q after repair", target)
	}

	if err := p.Check32(ctx); err != nil {
		t.Errorf("Check32: %v", err)
	}
	if v, err := p.WindowsVersion(ctx); err != nil || v != "Microsoft Windows 10.0.19045" {
		t.Errorf("WindowsVersion = %q, %v", v, err)
	}
}

func TestSetupRechecksAfterFailure(t *testing.T) {
	rt, calls := fakeRuntime(t, "11.0_1")
	// A wine that can't run 32-bit programs.
	os.WriteFile(rt.Wine, []byte(`#!/bin/sh
echo "$*" >> "`+calls+`"
[ "$1" = wineboot ] && touch "$WINEPREFIX/system.reg"
case "$*" in *syswow64*) exit 1;; esac
exit 0
`), 0o755)

	s := Setup{PrefixDir: filepath.Join(t.TempDir(), "prefix")}
	_, err := s.ready(context.Background(), rt, s.PrefixDir, func(Progress) {})
	if !errors.Is(err, ErrNo32Bit) {
		t.Fatalf("a wine without 32-bit support: %v", err)
	}
	// The next try checks again rather than trusting the prefix.
	if _, err := s.ready(context.Background(), rt, s.PrefixDir, func(Progress) {}); err == nil {
		t.Fatal("accepted on the second try")
	}
}

func TestCheck32CutShort(t *testing.T) {
	rt, calls := fakeRuntime(t, "11.0_1")
	// A wine whose 32-bit check hangs.
	os.WriteFile(rt.Wine, []byte(`#!/bin/sh
echo "$*" >> "`+calls+`"
[ "$1" = wineboot ] && touch "$WINEPREFIX/system.reg"
case "$*" in *syswow64*) exec sleep 30;; esac
exit 0
`), 0o755)
	defer func(d time.Duration) { checkTimeout = d }(checkTimeout)
	checkTimeout = 200 * time.Millisecond

	rt.Version = "system wine-9.0"
	s := Setup{PrefixDir: filepath.Join(t.TempDir(), "prefix")}
	_, err := s.trySystem(context.Background(), rt, func(Progress) {})
	if err == nil || errors.Is(err, ErrNo32Bit) {
		t.Fatalf("a timed-out check: %v, want an error that isn't ErrNo32Bit", err)
	}
	if s.rejected(rt.Version) {
		t.Error("a timed-out check rejected the system's Wine")
	}

	// Nor when the player cancels.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := &Prefix{Dir: s.SystemPrefixDir(), Runtime: rt}
	if err := p.Check32(ctx); err == nil || errors.Is(err, ErrNo32Bit) {
		t.Errorf("a cancelled check: %v", err)
	}

	// A Wine that runs the check and fails it is rejected.
	os.WriteFile(rt.Wine, []byte(`#!/bin/sh
[ "$1" = wineboot ] && touch "$WINEPREFIX/system.reg"
case "$*" in *syswow64*) exit 1;; esac
exit 0
`), 0o755)
	if _, err := s.trySystem(context.Background(), rt, func(Progress) {}); !errors.Is(err, ErrNo32Bit) {
		t.Fatalf("a failed check: %v", err)
	}
	if !s.rejected(rt.Version) {
		t.Error("a Wine without 32-bit support wasn't rejected")
	}
}

func TestSystemWineRejection(t *testing.T) {
	s := Setup{PrefixDir: filepath.Join(t.TempDir(), "prefix")}
	if s.SystemPrefixDir() == s.PrefixDir {
		t.Fatal("system Wine shares the launcher's prefix")
	}
	if s.rejected("system wine-9.0") {
		t.Fatal("rejected before any try")
	}
	s.reject("system wine-9.0")
	if !s.rejected("system wine-9.0") {
		t.Error("rejection not remembered")
	}
	// A different version, such as after the player updates Wine, is tried.
	if s.rejected("system wine-10.0") {
		t.Error("another version rejected")
	}
}

func TestQuick(t *testing.T) {
	rt, _ := fakeRuntime(t, "11.0_1")
	root := t.TempDir()
	s := Setup{PrefixDir: filepath.Join(root, "prefix")}

	if _, err := s.Quick(context.Background()); !errors.Is(err, ErrNotReady) {
		t.Fatalf("nothing set up: %v", err)
	}

	// A prefix set up by rt is ready for rt, and not for another version.
	p := &Prefix{Dir: s.PrefixDir, Runtime: rt}
	if _, err := p.Ensure(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := s.readyIn(rt, s.PrefixDir); got == nil || got.Dir != s.PrefixDir {
		t.Errorf("readyIn = %+v", got)
	}
	other := *rt
	other.Version = "11.0_2"
	if s.readyIn(&other, s.PrefixDir) != nil {
		t.Error("ready for a runtime that didn't set it up")
	}
	if s.readyIn(rt, s.SystemPrefixDir()) != nil {
		t.Error("the system prefix is ready without being set up")
	}
}

// Wine trace changes WINEDEBUG for the games started after it is turned on,
// and tells OnTrace, which gives wine.log room for it.
func TestHostTrace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in wine is a shell script")
	}
	dir := t.TempDir()
	wine := filepath.Join(dir, "wine")
	os.WriteFile(wine, []byte("#!/bin/sh\necho \"WINEDEBUG=$WINEDEBUG\"\nexit 0\n"), 0o755)

	var out safeBuffer
	var heard []bool
	h := &Host{OnTrace: func(on bool) { heard = append(heard, on) }}
	h.prefix = &Prefix{Dir: filepath.Join(dir, "prefix"), Runtime: &Runtime{Wine: wine}, Log: &out}

	start := func() string {
		t.Helper()
		ended := make(chan struct{})
		out.Reset()
		err := h.Start(launch.Box{Exe: "Game.exe", Args: []string{"-w"}, Dir: dir, Ended: func(uint32) { close(ended) }})
		if err != nil {
			t.Fatal(err)
		}
		select {
		case <-ended:
		case <-time.After(10 * time.Second):
			t.Fatal("the box never ended")
		}
		return strings.TrimSpace(out.String())
	}

	if got := start(); got != "WINEDEBUG="+DefaultDebug {
		t.Errorf("trace off by default: %q", got)
	}
	h.SetTrace(true)
	if got := start(); got != "WINEDEBUG="+TraceDebug {
		t.Errorf("trace on: %q", got)
	}
	h.SetTrace(false)
	if got := start(); got != "WINEDEBUG="+DefaultDebug {
		t.Errorf("trace off again: %q", got)
	}
	if !slices.Equal(heard, []bool{true, false}) {
		t.Errorf("OnTrace heard %v", heard)
	}
}

// A D2R client under Wine gets its login on standard input, its output in
// its own file, and none of the variables the box drops.
func TestHostStartClient(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in wine is a shell script")
	}
	dir := t.TempDir()
	wine := filepath.Join(dir, "wine")
	os.WriteFile(wine, []byte(`#!/bin/sh
echo "args=$*"
read account; read ticket
echo "login=$account/$ticket"
echo "game=$D2R_GAME tunnel=$D2R_TUNNEL_TOKEN password=$D2R_REALM_PASSWORD dlls=$WINEDLLOVERRIDES"
exit 0
`), 0o755)
	t.Setenv("D2R_REALM_PASSWORD", "inherited")
	t.Setenv("D2R_TUNNEL_TOKEN", "inherited")

	var winelog safeBuffer
	h := &Host{}
	h.prefix = &Prefix{Dir: filepath.Join(dir, "prefix"), Runtime: &Runtime{Wine: wine}, Log: &winelog}

	out := filepath.Join(dir, "d2r-client.log")
	os.WriteFile(out, []byte("the last start's\n"), 0o644)
	ended := make(chan struct{})
	pid := 0
	err := h.Start(launch.Box{
		Exe:         filepath.Join(dir, "d2r-client.exe"),
		Args:        []string{"realm", "--ticket-stdin"},
		Dir:         dir,
		Env:         []string{`D2R_GAME=Z:\games\D2R`},
		Drop:        []string{"D2R_REALM_PASSWORD", "D2R_TUNNEL_TOKEN"},
		Stdin:       "dc42\nt1\n",
		Output:      out,
		NoConsole:   true,
		Resurrected: true,
		Started:     func(p int) { pid = p },
		Ended:       func(uint32) { close(ended) },
	})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the client never ended")
	}

	data, _ := os.ReadFile(out)
	want := "args=" + filepath.Join(dir, "d2r-client.exe") + " realm --ticket-stdin\n" +
		"login=dc42/t1\n" +
		`game=Z:\games\D2R tunnel= password= dlls=` + baseOverrides + "\n"
	if string(data) != want {
		t.Errorf("d2r-client.log =\n%s\nwant\n%s", data, want)
	}
	if pid == 0 {
		t.Error("Started wasn't told the process id")
	}
	if winelog.String() != "" {
		t.Errorf("wine.log got the client's output: %q", winelog.String())
	}
}

// A D2R client takes its own arguments only: none of Game.exe's flags, and
// no DLL overrides for the DLLs in its folder.
func TestStartArgsClient(t *testing.T) {
	dir := t.TempDir()
	for _, dll := range []string{"dbghelp.dll", "ddraw.dll"} {
		os.WriteFile(filepath.Join(dir, dll), []byte("mz"), 0o644)
	}
	args, overrides := startArgs(launch.Box{Args: []string{"realm", "--ticket-stdin"}, Dir: dir, Resurrected: true})
	if !slices.Equal(args, []string{"realm", "--ticket-stdin"}) || len(overrides) != 0 {
		t.Errorf("args %q overrides %q", args, overrides)
	}
}

// safeBuffer is a buffer a Wine call's output can be written to while the
// test reads it.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (b *safeBuffer) Reset() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.buf.Reset()
}
