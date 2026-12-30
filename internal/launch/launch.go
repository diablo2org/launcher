package launch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/diablo2org/launcher/internal/spec"
)

// Choices are the player's per-server selections that affect how the game
// starts.
type Choices struct {
	// Components maps each turned-on component to its version.
	Components map[string]string
	// Flags are the flags the player turned on, through flag settings or the
	// advanced page. Only flags in the profile's allowedFlags are used.
	Flags []string
	// Instances is how many boxes to start.
	Instances int
	// SplitD2GL launches the first box with the d2gl "main" profile and the
	// rest with "loader", so each can keep its own resolution.
	SplitD2GL bool
	// Env, when set, gives each box its extra environment just before it
	// starts, such as a single-use login ticket, which must not be fetched
	// early or shared between boxes. The func it returns, when set, is called
	// once the box has exited or couldn't be started, possibly more than once.
	Env func(ctx context.Context, box int) ([]string, func(), error)
	// Watch, when set, is told just before each box starts. It returns the
	// func to call with the box's exit code once it has exited, which a
	// starter that can tell does, and the func Launch calls instead when the
	// box couldn't be started at all.
	Watch func(box int) (ended func(code uint32), abandon func())
}

// Box is one game process to start.
type Box struct {
	Exe  string
	Args []string
	Dir  string
	// D2GL is set when the d2gl renderer is on, which a starter running the
	// game under Wine needs to know.
	D2GL bool
	// Env is added to the game's environment. It may hold a login ticket, so
	// it is never logged.
	Env []string
	// Drop names variables of the launcher's own environment the game
	// doesn't get, besides the Game.exe login variables no game inherits.
	Drop []string
	// Stdin, when set, is written to the game's standard input, which is
	// then closed. It may hold a login ticket, so it is never logged.
	Stdin string
	// Output, when set, is the file the game's standard output and error go
	// to, replaced on each start.
	Output string
	// NoConsole starts a console program without a console window of its
	// own, for a game that opens its own window.
	NoConsole bool
	// Resurrected is set for a D2R client (docs/SPEC.md section 7.3) rather
	// than Diablo II's Game.exe: a starter running it under Wine gives it
	// none of Game.exe's flags or DLL overrides.
	Resurrected bool
	// Prefix, when set, is the Wine prefix or bottle a starter running the
	// box under Wine starts it in, with the Wine that prefix needs, rather
	// than its own: the one Battle.net runs D2R in, for a D2R client on
	// macOS.
	Prefix string
	// Started, when set, is told the process id once the box has started,
	// before the Starter returns. A starter that can't tell leaves it be.
	Started func(pid int)
	// Exited, when set, is called once the box has exited, by a starter that
	// can tell.
	Exited func()
	// Ended, when set, is called with the box's exit code once it has
	// exited, by a starter that can tell. Under Wine the code is Wine's,
	// which keeps only the low byte of the game's.
	Ended func(code uint32)
}

// d2glProfile is the d2gl config a box uses when profiles are split. d2gl
// reads "-config <name>" and then uses d2gl_<name>.ini.
func d2glProfile(box int) string {
	if box == 0 {
		return "main"
	}

	return "loader"
}

// WindowedFlag is the game's windowed-mode switch.
const WindowedFlag = "-w"

// Boxes works out exactly what to start. Flags come from the profile's
// defaults, the turned-on components and the player's allowed choices, in that
// order, without duplicates.
func Boxes(serverDir string, p *spec.Profile, c Choices) ([]Box, error) {
	instances := c.Instances
	if instances < 1 {
		instances = 1
	}

	max := p.Launch.MaxInstances
	if max < 1 {
		max = 1
	}
	if instances > max {
		return nil, fmt.Errorf("%s allows at most %d boxes", p.Name, max)
	}

	allowed := make(map[string]bool, len(p.Launch.AllowedFlags))
	for _, f := range p.Launch.AllowedFlags {
		allowed[f] = true
	}

	var flags []string
	seen := map[string]bool{}
	add := func(f string) {
		if !seen[f] {
			seen[f] = true
			flags = append(flags, f)
		}
	}

	for _, f := range p.Launch.DefaultFlags {
		add(f)
	}

	d2gl := false
	for _, comp := range p.Components {
		if _, on := c.Components[comp.ID]; !on {
			continue
		}
		if comp.Kind == "d2gl" {
			d2gl = true
		}
		for _, f := range comp.Flags {
			add(f)
		}
	}

	for _, f := range c.Flags {
		if !allowed[f] {
			return nil, fmt.Errorf("flag %s is not allowed by %s", f, p.Name)
		}
		add(f)
	}

	if d2gl {
		// D2GL won't start with -w: it runs windowed through its own
		// fullscreen setting, which the launcher sets instead (core.Play).
		flags = slices.DeleteFunc(flags, func(f string) bool { return f == WindowedFlag })
	}

	exe := filepath.Join(serverDir, filepath.FromSlash(p.Launch.ExePath()))

	boxes := make([]Box, instances)
	for i := range boxes {
		args := append([]string{}, flags...)
		if d2gl && c.SplitD2GL {
			args = append(args, "-config", d2glProfile(i))
		}
		boxes[i] = Box{Exe: exe, Args: args, Dir: serverDir, D2GL: d2gl}
	}

	return boxes, nil
}

// Registry is the game's Battle.net settings in the registry. It's an
// interface so launches can be tested without touching the real registry.
type Registry interface {
	GatewayList() ([]string, error)
	SetGatewayList([]string) error
	// String reads a value under the game's own key; one not set is "".
	String(name string) (string, error)
	SetString(name, value string) error
}

// GameRegistry is a Registry told which game a launch is for, by its exe's
// file name and game.version: under Wine, an older game needs Wine to
// report an older Windows to it.
type GameRegistry interface {
	SetGame(exe, version string) error
}

// Committer is a Registry that holds its writes until Commit, such as one
// writing into a Wine prefix, where every write costs a process. Launch
// commits once the settings are all written, before starting any box.
type Committer interface {
	Commit() error
}

// Starter starts a game process.
type Starter func(Box) error

// Paths maps host paths to the paths the game sees, for registry values. On
// Windows they're the same; under Wine the game sees them on drive Z:.
type Paths struct {
	// ToGame is a host path as the game sees it.
	ToGame func(string) string
	// FromGame is the host path for one the game sees, or false if it has
	// none, such as a path on another Wine drive.
	FromGame func(string) (string, bool)
	// Sep is the game's path separator.
	Sep string
}

// HostPaths is the identity mapping, for the game running natively.
var HostPaths = Paths{
	ToGame:   func(p string) string { return p },
	FromGame: func(p string) (string, bool) { return p, true },
	Sep:      string(filepath.Separator),
}

// Processes finds the game processes already running.
type Processes interface {
	// Running returns the processes running exe. It returns
	// ErrRunningUnknown, or any other error, when it can't tell.
	Running(exe string) (Running, error)
}

// Running is the game processes Play found: those whose path is exe, and
// those with exe's file name whose path Windows wouldn't give, which may be
// this server's boxes or another server's.
type Running struct {
	Mine       []int
	Unreadable []int
}

// ErrRunningUnknown is a Processes that can't see the game's processes, such
// as under Wine, so Play starts every box as it always has.
var ErrRunningUnknown = errors.New("can't tell which boxes are running")

// AllRunningError is a Play with as many boxes running as the server allows,
// so nothing was started.
type AllRunningError struct {
	// Running is how many were found; Limit is the most the server allows.
	Running, Limit int
}

func (e *AllRunningError) Error() string {
	if e.Limit <= 1 {
		return "The game is already running."
	}
	return fmt.Sprintf("All %d boxes are running.", e.Limit)
}

// Launcher starts servers one at a time. Battle.net settings are global, so
// two servers launching together could each pick up the other's gateway.
type Launcher struct {
	mu       sync.Mutex
	registry Registry
	start    Starter
	paths    Paths
	sleep    func(context.Context, time.Duration) error
	procs    Processes
	closer   Closer
	watcher  Watcher
	// started maps each game exe (exeKey) to the boxes this launcher
	// started from it: process id to box index.
	started map[string]map[int]int
}

// New returns a launcher using the given registry and process starter, for
// the game running natively.
func New(r Registry, start Starter) *Launcher {
	return NewWithPaths(r, start, HostPaths)
}

// NewWithPaths returns a launcher whose registry values hold paths as
// mapped by paths, such as for the game running under Wine.
func NewWithPaths(r Registry, start Starter, paths Paths) *Launcher {
	return &Launcher{registry: r, start: start, paths: paths, sleep: sleepCtx, started: map[string]map[int]int{}}
}

// Paths is how the game sees the host's paths.
func (l *Launcher) Paths() Paths {
	return l.paths
}

// SetProcesses lets Play see the boxes already running, so it starts only
// the ones missing. Without it every Play starts every box.
func (l *Launcher) SetProcesses(p Processes) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.procs = p
}

// exeKey is how a game exe is compared: Windows paths ignore case.
func exeKey(exe string) string {
	return strings.ToLower(filepath.Clean(exe))
}

// missingBoxes is the box indices, in order, to start given the ids of the
// processes running and the box index of those this launcher started: enough
// that n run, or with n or more running one more, never past limit boxes.
// Boxes running that it didn't start are taken to be the lowest free
// indices, so the main box first, and new boxes take the lowest left.
func missingBoxes(n, limit int, running []int, started map[int]int) []int {
	if limit < n {
		limit = n
	}
	want := n - len(running)
	if want < 1 {
		want = 1
	}

	taken := make([]bool, limit)
	unknown := 0
	for _, pid := range running {
		i, ok := started[pid]
		if !ok || i < 0 || i >= limit || taken[i] {
			unknown++
			continue
		}
		taken[i] = true
	}

	var missing []int
	for i := range taken {
		if len(missing) == want {
			break
		}
		if taken[i] {
			continue
		}
		if unknown > 0 {
			unknown--
			continue
		}
		missing = append(missing, i)
	}
	return missing
}

// toStart is the boxes to start, by index, of the n the player chose and the
// server's limit: the missing ones, or one more when all n run, or all n when
// the running ones can't be told. It forgets started processes that have
// since closed. l.mu is held.
func (l *Launcher) toStart(exe string, n, limit int) ([]int, error) {
	all := make([]int, n)
	for i := range all {
		all[i] = i
	}
	if l.procs == nil {
		return all, nil
	}

	found, err := l.procs.Running(exe)
	if err != nil {
		if !errors.Is(err, ErrRunningUnknown) {
			slog.Warn("can't see the running boxes, starting them all", "err", err)
		}
		return all, nil
	}

	key := exeKey(exe)
	// A box this launcher started is still one of this server's, even when
	// Windows won't say where its exe is (IIIIIII's Game.exe under Program
	// Files). Unreadable ones it didn't start may be another server's, so
	// they don't count.
	running := append([]int{}, found.Mine...)
	for _, pid := range found.Unreadable {
		if _, ok := l.started[key][pid]; ok {
			running = append(running, pid)
		}
	}
	live := make(map[int]bool, len(running))
	for _, pid := range running {
		live[pid] = true
	}
	for pid := range l.started[key] {
		if !live[pid] {
			delete(l.started[key], pid)
		}
	}

	missing := missingBoxes(n, limit, running, l.started[key])
	if len(missing) == 0 {
		return nil, &AllRunningError{Running: len(running), Limit: limit}
	}
	slog.Info("play", "exe", exe, "chosen", n, "limit", limit, "running", len(running), "unreadable", len(found.Unreadable), "known", len(l.started[key]), "starting", missing)
	return missing, nil
}

// track remembers which box a started process is. l.mu is held.
func (l *Launcher) track(exe string, box, pid int) {
	key := exeKey(exe)
	if l.started[key] == nil {
		l.started[key] = map[int]int{}
	}
	l.started[key][pid] = box
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Launch points Battle.net at the server and starts its boxes, waiting delay
// between each so the game's own startup reads of the registry don't overlap.
// Boxes still running from before aren't started again: only the missing
// ones are. With all the chosen boxes running it starts one more, up to the
// profile's limit, and with that many running it's an AllRunningError.
func (l *Launcher) Launch(ctx context.Context, base, serverDir string, p *spec.Profile, c Choices, delay time.Duration) error {
	chosen, err := Boxes(serverDir, p, c)
	if err != nil {
		return err
	}
	// Every box the profile allows, so one past the chosen count gets its
	// own index (a loader's d2gl profile, its own login and crash watch).
	all := c
	all.Instances = p.Launch.InstanceLimit()
	boxes, err := Boxes(serverDir, p, all)
	if err != nil {
		return err
	}

	if _, err := os.Stat(boxes[0].Exe); err != nil {
		return fmt.Errorf("%s is not installed: %w", p.Name, err)
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	indices, err := l.toStart(boxes[0].Exe, len(chosen), len(boxes))
	if err != nil {
		return err
	}

	if err := l.configure(base, serverDir, p); err != nil {
		return fmt.Errorf("setting up Battle.net: %w", err)
	}
	if g, ok := l.registry.(GameRegistry); ok {
		if err := g.SetGame(filepath.Base(boxes[0].Exe), p.Game.Version); err != nil {
			return fmt.Errorf("setting up the game: %w", err)
		}
	}
	if c, ok := l.registry.(Committer); ok {
		if err := c.Commit(); err != nil {
			return fmt.Errorf("saving the game's settings: %w", err)
		}
	}

	for n, i := range indices {
		b := boxes[i]
		if n > 0 {
			if err := l.sleep(ctx, delay); err != nil {
				return err
			}
		}
		b.Started = func(pid int) { l.track(b.Exe, i, pid) }

		if c.Env != nil {
			env, exited, err := c.Env(ctx, i)
			if err != nil {
				return fmt.Errorf("logging in box %d: %w", i+1, err)
			}
			b.Env, b.Exited = env, exited
		}

		var abandon func()
		if c.Watch != nil {
			b.Ended, abandon = c.Watch(i)
		}

		slog.Info("starting box", "box", i+1, "exe", b.Exe, "args", b.Args)
		if err := l.start(b); err != nil {
			if b.Exited != nil {
				b.Exited()
			}
			// A box that closed as it started has run, and its starter
			// reports its exit; any other error means it never ran.
			var startup *StartupError
			if abandon != nil && !errors.As(err, &startup) {
				abandon()
			}
			return fmt.Errorf("starting box %d: %w", i+1, err)
		}
	}

	return nil
}

// StartAlone starts one box of exe that needs no registry values, such as a
// D2R client (docs/SPEC.md section 7.3), unless limit boxes of it already run.
// prepare makes the box just before it starts, once it's sure to, so a
// single-use login it fetches is never wasted on a box that isn't started.
// Like Launch, it holds the launch lock, so it never starts at the same time
// as another server's boxes.
func (l *Launcher) StartAlone(ctx context.Context, exe string, limit int, prepare func(ctx context.Context) (Box, error)) error {
	if _, err := os.Stat(exe); err != nil {
		return fmt.Errorf("%s is not installed: %w", filepath.Base(exe), err)
	}
	if limit < 1 {
		limit = 1
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	indices, err := l.toStart(exe, 1, limit)
	if err != nil {
		return err
	}
	i := indices[0]

	b, err := prepare(ctx)
	if err != nil {
		return err
	}
	b.Exe = exe
	told := b.Started
	b.Started = func(pid int) {
		l.track(exe, i, pid)
		if told != nil {
			told(pid)
		}
	}

	slog.Info("starting box", "box", i+1, "exe", b.Exe, "args", b.Args)
	if err := l.start(b); err != nil {
		if b.Exited != nil {
			b.Exited()
		}
		return fmt.Errorf("starting %s: %w", filepath.Base(exe), err)
	}
	return nil
}

// configure writes the registry values listed in docs/SPEC.md section 8.
func (l *Launcher) configure(base, serverDir string, p *spec.Profile) error {
	if p.Launch.SetsGateways() {
		if err := l.setGateways(p.Gateways); err != nil {
			return err
		}
	}

	return l.setSavePath(base, serverDir, p)
}

func (l *Launcher) setGateways(gateways []spec.Gateway) error {
	existing, err := l.registry.GatewayList()
	if err != nil {
		return err
	}

	list := Merge(ParseGatewayList(existing), gateways)
	if err := l.registry.SetGatewayList(list.Values()); err != nil {
		return err
	}

	first := gateways[0]
	if err := l.registry.SetString("BNETIP", first.Host); err != nil {
		return err
	}

	if first.Realm != "" {
		return l.registry.SetString("Preferred Realm", first.Realm)
	}

	return nil
}

// setSavePath points the game at the server's saves. An isolated server
// always writes its own folder. A shared server writes the base's Save
// folder only when Save Path is unset or still holds an isolated server's
// folder, so an isolated path never carries over to the next server and a
// Save Path the player chose is kept.
func (l *Launcher) setSavePath(base, serverDir string, p *spec.Profile) error {
	save := filepath.Join(base, "Save")

	if p.Game.Saves == "isolated" {
		save = filepath.Join(serverDir, "Save")
	} else {
		current, err := l.registry.String("Save Path")
		if err != nil {
			return err
		}
		if current != "" {
			// A path the player chose stays, including one with no host
			// path, such as on another Wine drive.
			host, ok := l.paths.FromGame(current)
			if !ok || !isolatedSavePath(base, host) {
				return nil
			}
		}
	}

	if err := os.MkdirAll(save, 0o755); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}

	value := l.paths.ToGame(save)
	if !strings.HasSuffix(value, l.paths.Sep) {
		value += l.paths.Sep
	}
	return l.registry.SetString("Save Path", value)
}

// WithoutD2UP is environ with every D2UP_ variable taken out, so a stale
// login in the launcher's own environment never reaches a game.
func WithoutD2UP(environ []string) []string {
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		if !strings.HasPrefix(strings.ToUpper(kv), "D2UP_") {
			out = append(out, kv)
		}
	}
	return out
}

// Without is environ without the variables named in drop, compared without
// case as Windows does.
func Without(environ, drop []string) []string {
	if len(drop) == 0 {
		return environ
	}
	out := make([]string, 0, len(environ))
	for _, kv := range environ {
		name, _, _ := strings.Cut(kv, "=")
		if !slices.ContainsFunc(drop, func(d string) bool { return strings.EqualFold(d, name) }) {
			out = append(out, kv)
		}
	}
	return out
}

// serverID is the profile spec's id pattern.
var serverID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,31}$`)

// isolatedSavePath reports whether path is <base>\<server id>\Save, the
// folder the launcher writes for an isolated server.
func isolatedSavePath(base, path string) bool {
	path = filepath.Clean(path)
	server := filepath.Dir(path)

	return strings.EqualFold(filepath.Base(path), "Save") &&
		strings.EqualFold(filepath.Dir(server), filepath.Clean(base)) &&
		serverID.MatchString(strings.ToLower(filepath.Base(server)))
}
