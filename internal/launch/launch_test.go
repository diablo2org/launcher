package launch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/spec"
)

func TestParseGatewayList(t *testing.T) {
	// As found on a real 1.13c install.
	l := ParseGatewayList([]string{"9999", "01", "192.168.0.31", "-12", "Build"})

	if l.Header != "9999" || l.Selected != 1 || len(l.Gateways) != 1 {
		t.Fatalf("got %+v", l)
	}
	if g := l.Gateways[0]; g.Host != "192.168.0.31" || g.Timezone != -12 || g.Name != "Build" {
		t.Errorf("gateway = %+v", g)
	}

	// Round trip.
	if got := l.Values(); !reflect.DeepEqual(got, []string{"9999", "01", "192.168.0.31", "-12", "Build"}) {
		t.Errorf("Values = %q", got)
	}

	// Junk and a trailing partial entry don't break it.
	if l := ParseGatewayList([]string{"1001", "02", "a.net", "0", "A", "b.net"}); len(l.Gateways) != 1 {
		t.Errorf("partial entry parsed: %+v", l)
	}
	if l := ParseGatewayList(nil); l.Header != DefaultGatewayHeader || len(l.Gateways) != 0 {
		t.Errorf("empty = %+v", l)
	}
}

func TestMerge(t *testing.T) {
	existing := ParseGatewayList([]string{
		"9999", "01",
		"192.168.0.31", "-12", "Build",
		"PLAY.slashdiablo.net", "0", "Old Slash entry",
	})

	merged := Merge(existing, []spec.Gateway{{Name: "SlashDiablo", Host: "play.slashdiablo.net"}})

	want := []string{
		"9999", "02",
		"192.168.0.31", "-12", "Build",
		"play.slashdiablo.net", "0", "SlashDiablo",
	}
	if got := merged.Values(); !reflect.DeepEqual(got, want) {
		t.Errorf("merged = %q\nwant %q", got, want)
	}
}

func profile() *spec.Profile {
	return &spec.Profile{
		ID:       "slashdiablo",
		Name:     "SlashDiablo",
		Game:     spec.Game{Version: "1.13c", BaseArchives: "link"},
		Gateways: []spec.Gateway{{Name: "SlashDiablo", Host: "play.slashdiablo.net", Realm: "Slash Diablo"}},
		Components: []spec.Component{
			{ID: "maphack", Kind: "bh"},
			{ID: "d2gl", Kind: "d2gl", Flags: []string{"-3dfx"}},
		},
		Launch: spec.Launch{
			DefaultFlags: []string{"-skiptobnet"},
			AllowedFlags: []string{"-w", "-3dfx", "-ns"},
			MaxInstances: 4,
		},
	}
}

func TestBoxes(t *testing.T) {
	c := Choices{
		Components: map[string]string{"d2gl": "1.3.3"},
		Flags:      []string{"-w", "-3dfx"},
		Instances:  3,
		SplitD2GL:  true,
	}

	boxes, err := Boxes(`C:\D2\slashdiablo`, profile(), c)
	if err != nil {
		t.Fatal(err)
	}

	if len(boxes) != 3 {
		t.Fatalf("got %d boxes", len(boxes))
	}
	if boxes[0].Exe != filepath.Join(`C:\D2\slashdiablo`, "Game.exe") || boxes[0].Dir != `C:\D2\slashdiablo` {
		t.Errorf("box = %+v", boxes[0])
	}

	// Defaults, then component flags, then the player's, without the
	// duplicate -3dfx; then the d2gl profile per box.
	// -w is dropped with d2gl, which runs windowed through its own fullscreen setting.
	if want := []string{"-skiptobnet", "-3dfx", "-config", "main"}; !reflect.DeepEqual(boxes[0].Args, want) {
		t.Errorf("box 1 args = %q, want %q", boxes[0].Args, want)
	}
	if want := []string{"-skiptobnet", "-3dfx", "-config", "loader"}; !reflect.DeepEqual(boxes[2].Args, want) {
		t.Errorf("box 3 args = %q, want %q", boxes[2].Args, want)
	}
}

func TestBoxesRules(t *testing.T) {
	p := profile()

	if _, err := Boxes("x", p, Choices{Flags: []string{"-direct"}}); err == nil {
		t.Error("a flag outside allowedFlags was accepted")
	}

	if _, err := Boxes("x", p, Choices{Instances: 5}); err == nil {
		t.Error("more boxes than maxInstances were accepted")
	}

	// Split profiles only apply while d2gl is on.
	boxes, _ := Boxes("x", p, Choices{Instances: 2, SplitD2GL: true})
	for _, b := range boxes {
		if strings.Contains(strings.Join(b.Args, " "), "-config") {
			t.Errorf("-config passed without d2gl: %q", b.Args)
		}
	}
}

type fakeRegistry struct {
	gateways []string
	strings  map[string]string
}

func (f *fakeRegistry) GatewayList() ([]string, error)     { return f.gateways, nil }
func (f *fakeRegistry) SetGatewayList(v []string) error    { f.gateways = v; return nil }
func (f *fakeRegistry) String(name string) (string, error) { return f.strings[name], nil }
func (f *fakeRegistry) SetString(name, value string) error { f.strings[name] = value; return nil }

func TestLaunch(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	reg := &fakeRegistry{strings: map[string]string{}}
	var started []Box
	var slept []time.Duration

	l := New(reg, func(b Box) error { started = append(started, b); return nil })
	l.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }

	if err := l.Launch(context.Background(), base, server, profile(), Choices{Instances: 2}, 3*time.Second); err != nil {
		t.Fatal(err)
	}

	if len(started) != 2 || len(slept) != 1 || slept[0] != 3*time.Second {
		t.Errorf("started %d boxes with waits %v", len(started), slept)
	}

	if !reflect.DeepEqual(reg.gateways, []string{"1001", "01", "play.slashdiablo.net", "0", "SlashDiablo"}) {
		t.Errorf("gateways = %q", reg.gateways)
	}
	if reg.strings["BNETIP"] != "play.slashdiablo.net" || reg.strings["Preferred Realm"] != "Slash Diablo" {
		t.Errorf("strings = %v", reg.strings)
	}
	if want := filepath.Join(base, "Save") + string(filepath.Separator); reg.strings["Save Path"] != want {
		t.Errorf("Save Path = %q, want the shared %q", reg.strings["Save Path"], want)
	}

	// Isolated saves go in the server folder.
	p := profile()
	p.Game.Saves = "isolated"
	l.Launch(context.Background(), base, server, p, Choices{}, 0)
	if want := filepath.Join(server, "Save") + string(filepath.Separator); reg.strings["Save Path"] != want {
		t.Errorf("Save Path = %q, want %q", reg.strings["Save Path"], want)
	}

	// A shared server launched next doesn't keep the isolated folder.
	l.Launch(context.Background(), base, server, profile(), Choices{}, 0)
	if want := filepath.Join(base, "Save") + string(filepath.Separator); reg.strings["Save Path"] != want {
		t.Errorf("Save Path = %q after an isolated server, want the shared %q", reg.strings["Save Path"], want)
	}
}

func TestLaunchKeepsPlayersSavePath(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	own := `D:\My Saves\`
	reg := &fakeRegistry{strings: map[string]string{"Save Path": own}}
	l := New(reg, func(Box) error { return nil })

	if err := l.Launch(context.Background(), base, server, profile(), Choices{}, 0); err != nil {
		t.Fatal(err)
	}
	if reg.strings["Save Path"] != own {
		t.Errorf("Save Path = %q, want the player's own %q kept", reg.strings["Save Path"], own)
	}
}

func TestLaunchServerSetsItsOwnGateway(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	reg := &fakeRegistry{strings: map[string]string{}}
	l := New(reg, func(Box) error { return nil })

	p := profile()
	off := false
	p.Launch.SetGateways = &off
	if err := l.Launch(context.Background(), base, server, p, Choices{}, 0); err != nil {
		t.Fatal(err)
	}

	if reg.gateways != nil {
		t.Errorf("gateways written: %q", reg.gateways)
	}
	if _, ok := reg.strings["BNETIP"]; ok {
		t.Error("BNETIP written")
	}
	if _, ok := reg.strings["Preferred Realm"]; ok {
		t.Error("Preferred Realm written")
	}
}

func TestIsolatedSavePath(t *testing.T) {
	base := filepath.Join("C:", "Games", "Diablo II")
	for path, want := range map[string]bool{
		filepath.Join(base, "slashdiablo", "Save") + string(filepath.Separator): true,
		filepath.Join(base, "SlashDiablo", "save"):                              true,
		filepath.Join(base, "Save"):                                             false,
		filepath.Join(base, "slashdiablo", "Saves"):                             false,
		filepath.Join("D:", "slashdiablo", "Save"):                              false,
		filepath.Join(base, "a b", "Save"):                                      false,
	} {
		if got := isolatedSavePath(base, path); got != want {
			t.Errorf("isolatedSavePath(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestLaunchNotInstalled(t *testing.T) {
	reg := &fakeRegistry{strings: map[string]string{}}
	l := New(reg, func(Box) error { t.Error("started a box"); return nil })

	if err := l.Launch(context.Background(), t.TempDir(), t.TempDir(), profile(), Choices{}, 0); err == nil {
		t.Error("launched with no Game.exe")
	}

	if reg.gateways != nil {
		t.Error("registry written for a launch that never happened")
	}
}

// committingRegistry counts commits, as a Wine prefix's registry would
// flush them.
type committingRegistry struct {
	fakeRegistry
	commits int
	game    string
}

func (c *committingRegistry) Commit() error { c.commits++; return nil }

func (c *committingRegistry) SetGame(exe, version string) error {
	c.game = exe + " " + version
	return nil
}

// winePaths stands in for wine.WinPath and wine.UnixPath, which this
// package can't import.
var winePaths = Paths{
	ToGame: func(p string) string { return "Z:" + strings.ReplaceAll(filepath.ToSlash(p), "/", `\`) },
	FromGame: func(p string) (string, bool) {
		if !strings.HasPrefix(p, "Z:") {
			return "", false
		}
		return filepath.FromSlash(strings.TrimSuffix(strings.ReplaceAll(p[2:], `\`, "/"), "/")), true
	},
	Sep: `\`,
}

func TestLaunchMappedPaths(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("the stand-in mapping is for host paths with forward slashes")
	}
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	reg := &committingRegistry{fakeRegistry: fakeRegistry{strings: map[string]string{}}}
	var started []Box
	l := NewWithPaths(reg, func(b Box) error { started = append(started, b); return nil }, winePaths)

	p := profile()
	p.Game.Saves = "isolated"
	if err := l.Launch(context.Background(), base, server, p, Choices{}, 0); err != nil {
		t.Fatal(err)
	}
	want := winePaths.ToGame(filepath.Join(server, "Save")) + `\`
	if reg.strings["Save Path"] != want {
		t.Errorf("Save Path = %q, want %q", reg.strings["Save Path"], want)
	}
	if reg.commits != 1 {
		t.Errorf("committed %d times, want once per launch", reg.commits)
	}
	if reg.game != "Game.exe 1.13c" {
		t.Errorf("SetGame got %q", reg.game)
	}
	// The box itself still runs from host paths.
	if started[0].Exe != filepath.Join(server, "Game.exe") || started[0].Dir != server {
		t.Errorf("box %+v", started[0])
	}

	// The isolated Z: path is recognised, so a shared server replaces it.
	if err := l.Launch(context.Background(), base, server, profile(), Choices{}, 0); err != nil {
		t.Fatal(err)
	}
	if want := winePaths.ToGame(filepath.Join(base, "Save")) + `\`; reg.strings["Save Path"] != want {
		t.Errorf("Save Path = %q after an isolated server, want %q", reg.strings["Save Path"], want)
	}

	// A path the player chose on another drive stays.
	reg.strings["Save Path"] = `D:\Saves\`
	l.Launch(context.Background(), base, server, profile(), Choices{}, 0)
	if reg.strings["Save Path"] != `D:\Saves\` {
		t.Errorf("Save Path = %q, want the player's D: path kept", reg.strings["Save Path"])
	}
}

func TestBoxesMarkD2GL(t *testing.T) {
	p := profile()
	p.Components = append(p.Components, spec.Component{ID: "d2gl", Kind: "d2gl", Flags: []string{"-3dfx"}})

	off, err := Boxes("/srv", p, Choices{})
	if err != nil || off[0].D2GL {
		t.Errorf("d2gl off: %+v, %v", off, err)
	}
	on, err := Boxes("/srv", p, Choices{Components: map[string]string{"d2gl": "1.3.3"}})
	if err != nil || !on[0].D2GL {
		t.Errorf("d2gl on: %+v, %v", on, err)
	}
}

func TestLaunchEnvPerBox(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "hellforged")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	var started []Box
	l := New(&fakeRegistry{strings: map[string]string{}}, func(b Box) error { started = append(started, b); return nil })
	l.sleep = func(context.Context, time.Duration) error { return nil }

	p := profile()
	p.Launch.MaxInstances = 3
	asked := 0
	var exited []int
	c := Choices{Instances: 3, Env: func(_ context.Context, box int) ([]string, func(), error) {
		asked++
		if box == 2 {
			return nil, nil, errors.New("logged out")
		}
		return []string{"D2UP_TICKET=t" + strconv.Itoa(box)}, func() { exited = append(exited, box) }, nil
	}}

	err := l.Launch(context.Background(), base, server, p, c, 0)
	if err == nil || !strings.Contains(err.Error(), "box 3") {
		t.Fatalf("err = %v, want box 3's login failure", err)
	}
	// Each box gets its own ticket, fetched just before it starts; a failed
	// login stops the boxes after it.
	if asked != 3 || len(started) != 2 || started[0].Env[0] != "D2UP_TICKET=t0" || started[1].Env[0] != "D2UP_TICKET=t1" {
		t.Errorf("asked %d, started %+v", asked, started)
	}

	// The starter is given what to call when the box exits.
	if started[1].Exited(); len(exited) != 1 || exited[0] != 1 {
		t.Errorf("exited = %v, want box 1 alone", exited)
	}
	// A box that can't be started has exited.
	exited = nil
	l.start = func(Box) error { return errors.New("no such file") }
	if err := l.Launch(context.Background(), base, server, p, c, 0); err == nil || len(exited) != 1 || exited[0] != 0 {
		t.Errorf("err = %v, exited = %v, want box 0", err, exited)
	}
}

func TestWithoutD2UP(t *testing.T) {
	got := WithoutD2UP([]string{"PATH=/bin", "D2UP_TICKET=old", "d2up_realm=x", "HOME=/h"})
	if !reflect.DeepEqual(got, []string{"PATH=/bin", "HOME=/h"}) {
		t.Errorf("WithoutD2UP = %v", got)
	}
}

func TestMissingBoxes(t *testing.T) {
	tests := []struct {
		name     string
		n, limit int
		running  []int
		started  map[int]int
		want     []int
	}{
		{"none running", 4, 4, nil, nil, []int{0, 1, 2, 3}},
		{"a loader died", 4, 4, []int{10, 11, 13}, map[int]int{10: 0, 11: 1, 12: 2, 13: 3}, []int{2}},
		{"the main box died", 4, 4, []int{11, 12, 13}, map[int]int{10: 0, 11: 1, 12: 2, 13: 3}, []int{0}},
		{"unknown boxes take the lowest", 4, 4, []int{50, 51}, nil, []int{2, 3}},
		{"known and unknown", 4, 4, []int{11, 50}, map[int]int{11: 1}, []int{2, 3}},
		{"known index past the count", 2, 4, []int{13}, map[int]int{13: 3}, []int{0}},
		{"known index past the limit", 2, 2, []int{13}, map[int]int{13: 3}, []int{1}},
		{"all running at the limit", 4, 4, []int{10, 11, 12, 13}, map[int]int{10: 0, 11: 1, 12: 2, 13: 3}, nil},
		{"all chosen running: one more", 2, 4, []int{10, 11}, map[int]int{10: 0, 11: 1}, []int{2}},
		{"all chosen running, unknown: one more", 2, 4, []int{50, 51}, nil, []int{2}},
		{"one more takes the lowest free", 1, 4, []int{10, 12}, map[int]int{10: 0, 12: 2}, []int{1}},
		{"one more after the extra", 2, 4, []int{10, 11, 12}, map[int]int{10: 0, 11: 1, 12: 2}, []int{3}},
		{"more running than chosen", 2, 4, []int{50, 51, 52}, nil, []int{3}},
		{"more running than the limit", 2, 3, []int{50, 51, 52, 53}, nil, nil},
		{"one box at the limit", 1, 1, []int{10}, map[int]int{10: 0}, nil},
	}
	for _, tt := range tests {
		if got := missingBoxes(tt.n, tt.limit, tt.running, tt.started); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: missingBoxes = %v, want %v", tt.name, got, tt.want)
		}
	}
}

type fakeProcesses struct {
	pids       []int
	unreadable []int
	err        error
}

func (f *fakeProcesses) Running(string) (Running, error) {
	return Running{Mine: f.pids, Unreadable: f.unreadable}, f.err
}

func TestLaunchTopsUp(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	p := profile()
	p.Launch.MaxInstances = 4
	c := Choices{Instances: 3, SplitD2GL: true, Components: map[string]string{"d2gl": "1"}}

	reg := &fakeRegistry{strings: map[string]string{}}
	procs := &fakeProcesses{}
	var started []Box
	var slept int
	pid := 100
	l := New(reg, func(b Box) error {
		started = append(started, b)
		pid++
		b.Started(pid)
		return nil
	})
	l.sleep = func(context.Context, time.Duration) error { slept++; return nil }
	l.SetProcesses(procs)

	if err := l.Launch(context.Background(), base, server, p, c, time.Second); err != nil {
		t.Fatal(err)
	}
	if len(started) != 3 || slept != 2 {
		t.Fatalf("started %d boxes with %d waits", len(started), slept)
	}

	// The main box (pid 101) closed: only it starts again, as main.
	procs.pids = []int{102, 103}
	started, slept = nil, 0
	var asked []int
	c.Env = func(_ context.Context, box int) ([]string, func(), error) {
		asked = append(asked, box)
		return nil, nil, nil
	}
	if err := l.Launch(context.Background(), base, server, p, c, time.Second); err != nil {
		t.Fatal(err)
	}
	if len(started) != 1 || slept != 0 || !strings.Contains(strings.Join(started[0].Args, " "), "-config main") {
		t.Fatalf("started %+v with %d waits", started, slept)
	}
	if !reflect.DeepEqual(asked, []int{0}) {
		t.Errorf("logged in boxes %v, want [0]", asked)
	}

	// All 3 chosen running: one more starts, as a loader, box 4.
	procs.pids = []int{102, 103, 104}
	started, slept, asked = nil, 0, nil
	if err := l.Launch(context.Background(), base, server, p, c, time.Second); err != nil {
		t.Fatal(err)
	}
	if len(started) != 1 || slept != 0 || !strings.Contains(strings.Join(started[0].Args, " "), "-config loader") {
		t.Fatalf("started %+v with %d waits", started, slept)
	}
	if !reflect.DeepEqual(asked, []int{3}) {
		t.Errorf("logged in boxes %v, want [3]", asked)
	}

	// All 4 the profile allows running: nothing starts and the registry is
	// left alone.
	procs.pids = []int{102, 103, 104, 105}
	started = nil
	reg.strings = map[string]string{}
	err := l.Launch(context.Background(), base, server, p, c, time.Second)
	var all *AllRunningError
	if !errors.As(err, &all) || err.Error() != "All 4 boxes are running." {
		t.Fatalf("err = %v, want all running", err)
	}
	if len(started) != 0 || len(reg.strings) != 0 {
		t.Errorf("started %d boxes, wrote %v", len(started), reg.strings)
	}

	// Can't tell: every box starts, as before.
	procs.err = ErrRunningUnknown
	if err := l.Launch(context.Background(), base, server, p, c, time.Second); err != nil || len(started) != 3 {
		t.Errorf("err %v, started %d boxes", err, len(started))
	}
}

// A server that allows one box says so plainly once it's running.
func TestLaunchOneBoxRunning(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	p := profile()
	p.Launch.MaxInstances = 1
	l := New(&fakeRegistry{strings: map[string]string{}}, func(Box) error { t.Error("started a box"); return nil })
	l.SetProcesses(&fakeProcesses{pids: []int{7}})

	err := l.Launch(context.Background(), base, server, p, Choices{Instances: 1}, 0)
	if err == nil || err.Error() != "The game is already running." {
		t.Errorf("err = %v, want already running", err)
	}
}

// IIIIIII: Windows wouldn't give the path of the box the launcher had just
// started, so Play took it for none and started all 4. A box it started
// counts even unreadable; an unreadable one it didn't start may be another
// server's and doesn't.
func TestLaunchCountsUnreadableBoxesItStarted(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "slashdiablo")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	p := profile()
	p.Launch.MaxInstances = 4
	procs := &fakeProcesses{}
	var started int
	pid := 200
	l := New(&fakeRegistry{strings: map[string]string{}}, func(b Box) error {
		started++
		pid++
		b.Started(pid)
		return nil
	})
	l.sleep = func(context.Context, time.Duration) error { return nil }
	l.SetProcesses(procs)

	if err := l.Launch(context.Background(), base, server, p, Choices{Instances: 1}, 0); err != nil {
		t.Fatal(err)
	}

	procs.unreadable = []int{201, 999}
	started = 0
	if err := l.Launch(context.Background(), base, server, p, Choices{Instances: 4}, 0); err != nil {
		t.Fatal(err)
	}
	if started != 3 {
		t.Errorf("started %d boxes, want 3", started)
	}
}

func TestLaunchWatch(t *testing.T) {
	base := t.TempDir()
	server := filepath.Join(base, "hellforged")
	os.MkdirAll(server, 0o755)
	os.WriteFile(filepath.Join(server, "Game.exe"), []byte("exe"), 0o644)

	var started []Box
	l := New(&fakeRegistry{strings: map[string]string{}}, func(b Box) error { started = append(started, b); return nil })
	l.sleep = func(context.Context, time.Duration) error { return nil }

	p := profile()
	p.Launch.MaxInstances = 2
	var events []string
	c := Choices{Instances: 2, Watch: func(box int) (func(uint32), func()) {
		events = append(events, "watch "+strconv.Itoa(box))
		return func(code uint32) { events = append(events, fmt.Sprintf("ended %d 0x%X", box, code)) },
			func() { events = append(events, "abandon "+strconv.Itoa(box)) }
	}}

	if err := l.Launch(context.Background(), base, server, p, c, 0); err != nil {
		t.Fatal(err)
	}
	// Each box is watched before it starts, and the starter gets what to
	// call with its exit code.
	started[1].Ended(0xC0000005)
	if want := []string{"watch 0", "watch 1", "ended 1 0xC0000005"}; !reflect.DeepEqual(events, want) {
		t.Errorf("events = %v, want %v", events, want)
	}

	// A box that never ran is abandoned; one that closed as it started
	// isn't, as its starter reports its exit.
	events = nil
	l.start = func(Box) error { return errors.New("no such file") }
	if err := l.Launch(context.Background(), base, server, p, c, 0); err == nil || !reflect.DeepEqual(events, []string{"watch 0", "abandon 0"}) {
		t.Errorf("err = %v, events = %v", err, events)
	}
	events = nil
	l.start = func(Box) error { return &StartupError{Code: 0xC0000005} }
	if err := l.Launch(context.Background(), base, server, p, c, 0); err == nil || !reflect.DeepEqual(events, []string{"watch 0"}) {
		t.Errorf("err = %v, events = %v", err, events)
	}
}
