package wine

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/diablo2org/launcher/internal/launch"
)

// ErrNotReady means Wine hasn't been set up yet, or needs setting up again,
// such as after an update: the setup screen does that.
var ErrNotReady = errors.New("Wine needs setting up before the game can start")

// Host runs the game under Wine: it holds the prefix once Wine is set up,
// and gives the launcher a registry, a starter and path mapping for it.
type Host struct {
	Setup Setup
	// TempDir holds files passed to Wine programs, such as .reg files.
	TempDir string
	// OnTrace, if set, hears SetTrace's choice, such as to give wine.log
	// room for a trace.
	OnTrace func(on bool)

	mu     sync.Mutex
	prefix *Prefix
	trace  bool
}

// SetTrace turns Wine trace on or off for the games started from now on:
// they run with TraceDebug rather than the prefix's own WINEDEBUG.
func (h *Host) SetTrace(on bool) {
	h.mu.Lock()
	h.trace = on
	h.mu.Unlock()

	if h.OnTrace != nil {
		h.OnTrace(on)
	}
}

// debug is WINEDEBUG for a game started now in p.
func (h *Host) debug(p *Prefix) string {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.trace {
		return TraceDebug
	}
	return p.Debug
}

// tracing reports whether Wine trace is on.
func (h *Host) tracing() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.trace
}

// Prefix is the ready prefix, or ErrNotReady.
func (h *Host) Prefix() (*Prefix, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.prefix == nil {
		return nil, ErrNotReady
	}
	return h.prefix, nil
}

// Ready reports whether the game can start now, checking for a prefix an
// earlier run set up. It doesn't download or create anything. The check
// runs Wine, so it's done without the lock, which launches need.
func (h *Host) Ready(ctx context.Context) bool {
	if _, err := h.Prefix(); err == nil {
		return true
	}

	p, err := h.Setup.Quick(ctx)
	if err != nil {
		return false
	}

	h.mu.Lock()
	defer h.mu.Unlock()
	if h.prefix == nil {
		h.prefix = p
	}
	return true
}

// Run sets Wine up, as Setup.Run, and keeps the prefix.
func (h *Host) Run(ctx context.Context, progress func(Progress)) error {
	p, err := h.Setup.Run(ctx, progress)
	if err != nil {
		return err
	}

	h.mu.Lock()
	h.prefix = p
	h.mu.Unlock()
	return nil
}

// Registry is the game's registry in the prefix.
func (h *Host) Registry() *Registry {
	return &Registry{Prefix: h.Prefix, TempDir: h.TempDir}
}

// Paths maps host paths to drive Z:, for registry values.
func Paths() launch.Paths {
	return launch.Paths{
		ToGame: WinPath,
		FromGame: func(p string) (string, bool) {
			host, err := UnixPath(p)
			return host, err == nil
		},
		Sep: `\`,
	}
}

// Start starts a box under Wine, from the box's folder, and lets it run.
//
// With d2gl on in DirectDraw mode, Wine's own ddraw must give way to the one
// d2gl ships; in Glide mode (-3dfx), the game loads d2gl's glide3x.dll
// itself. With d2gl off, the game runs windowed: full screen under Wine
// changes the display mode, which goes badly on macOS.
//
// A box's standard input and output file are handed to the Windows program
// as they are natively: Wine gives a console program started without a
// terminal the Unix ones as its own.
//
// A D2R client starts in its own Prefix, with the Wine that bottle needs
// (CrossOver, Whisky/GPTK or another 64-bit Wine), not the launcher's.
func (h *Host) Start(b launch.Box) error {
	args, overrides := startArgs(b)
	parent := launch.Without(launch.WithoutD2UP(os.Environ()), b.Drop)
	wine, extra, env, log, err := h.command(b, parent, overrides)
	if err != nil {
		return err
	}
	cmd := exec.Command(wine, append(append([]string{}, extra...), append([]string{b.Exe}, args...)...)...)
	cmd.Dir = b.Dir
	cmd.Env = append(env, b.Env...)
	cmd.Stdout, cmd.Stderr = log, log
	if b.Stdin != "" {
		// exec copies it into a pipe and closes the pipe after it.
		cmd.Stdin = strings.NewReader(b.Stdin)
	}
	if b.Output != "" {
		out, err := os.Create(b.Output)
		if err != nil {
			slog.Warn("the game's output can't be kept", "file", b.Output, "err", err)
		} else {
			// The game has its own handle once started, so its output
			// outlives the launcher; Wine's own errors go there too.
			defer out.Close()
			cmd.Stdout, cmd.Stderr = out, out
		}
	}
	cmd.WaitDelay = waitDelay
	detach(cmd)

	if err := cmd.Start(); err != nil {
		return err
	}
	if b.Started != nil {
		b.Started(cmd.Process.Pid)
	}
	// Reaped in the background, so it doesn't linger as a zombie until the
	// launcher exits.
	exited := make(chan uint32, 1)
	go func() {
		err := cmd.Wait()
		if errors.Is(err, exec.ErrWaitDelay) {
			err = nil
		}
		slog.Info("box exited", "exe", filepath.Base(b.Exe), "err", err)
		if b.Exited != nil {
			b.Exited()
		}
		// -1 is Wine ended by a signal: a failure, not a clean exit.
		code := uint32(cmd.ProcessState.ExitCode())
		if b.Ended != nil {
			b.Ended(code)
		}
		exited <- code
	}()
	// Wine passes on only the low byte of the game's exit code, so its
	// failures can't be told apart.
	return launch.WatchStart(exited, true)
}

// command is the wine to start a box with, extra arguments before the
// program, its environment and where Wine's output goes.
func (h *Host) command(b launch.Box, parent, overrides []string) (wine string, extra []string, env []string, log io.Writer, err error) {
	if b.Resurrected {
		return h.resurrectedCommand(b, parent)
	}
	p, err := h.Prefix()
	if err != nil {
		return "", nil, nil, nil, err
	}
	return p.Runtime.Wine, nil, Env(parent, p.Dir, h.debug(p), overrides...), p.log(), nil
}

// startArgs is a box's flags and extra DLL overrides under Wine.
// A D2R client gets its own arguments only.
func startArgs(b launch.Box) (args, overrides []string) {
	args = slices.Clone(b.Args)
	if b.Resurrected {
		return args, nil
	}
	switch {
	case b.D2GL && !hasFlag(args, "-3dfx"):
		overrides = append(overrides, "ddraw=n,b")
	case !b.D2GL && !hasFlag(args, "-w") && !hasFlag(args, "-3dfx"):
		// Not in Glide mode: a server can ship D2GL as its own glide3x.dll
		// without a component (RetroD2), and D2GL won't start with -w.
		args = append(args, "-w")
	}
	// DLLs the box ships itself must win over Wine's built-in ones, as they do
	// on Windows. 1.14d's Game.exe loads ".\\dbghelp.dll" for its crash
	// handler, which is how d2up's and Hellforged's game code gets in, and
	// imports ddraw.dll, which d2gl replaces (Hellforged checks it is its own
	// D2GL build even in Glide mode). Wine prefers its own copies of both.
	for _, dll := range []string{"dbghelp", "ddraw", "glide3x"} {
		if slices.Contains(overrides, dll+"=n,b") {
			continue
		}
		if hasFileFold(b.Dir, dll+".dll") {
			overrides = append(overrides, dll+"=n,b")
		}
	}
	return args, overrides
}

func hasFlag(args []string, flag string) bool {
	return slices.ContainsFunc(args, func(a string) bool { return strings.EqualFold(a, flag) })
}

// Quick is the prefix an earlier Run left ready for the current runtime, or
// ErrNotReady. It doesn't download or create anything.
func (s Setup) Quick(ctx context.Context) (*Prefix, error) {
	if NeedsRosetta(ctx) {
		return nil, ErrNeedsRosetta
	}

	if s.UseSystem {
		if rt, err := SystemWine(ctx); err == nil && !s.rejected(rt.Version) {
			if p := s.readyIn(rt, s.SystemPrefixDir()); p != nil {
				return p, nil
			}
		}
	}
	if rt, err := s.Manager.Installed(ctx); err == nil {
		if p := s.readyIn(rt, s.PrefixDir); p != nil {
			return p, nil
		}
	}
	return nil, ErrNotReady
}

// readyIn is the prefix in dir if rt last set it up, or nil.
func (s Setup) readyIn(rt *Runtime, dir string) *Prefix {
	data, err := os.ReadFile(filepath.Join(dir, marker))
	if err != nil || strings.TrimSpace(string(data)) != rt.Version {
		return nil
	}
	if _, err := os.Stat(filepath.Join(dir, "system.reg")); err != nil {
		return nil
	}
	return &Prefix{Dir: dir, Runtime: rt, Debug: s.Debug, Log: s.Log}
}

// hasFileFold reports whether dir holds a regular file called name, in any
// case: a manifest may ship DDRAW.DLL, and the Unix side is case-sensitive.
func hasFileFold(dir, name string) bool {
	if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && fi.Mode().IsRegular() {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if e.Type().IsRegular() && strings.EqualFold(e.Name(), name) {
			return true
		}
	}
	return false
}
