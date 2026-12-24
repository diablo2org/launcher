package launch

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

const (
	battleNetKey = `Software\Battle.net\Configuration`
	gatewayValue = "Diablo II Battle.net Gateways"
	diabloKey    = `Software\Blizzard Entertainment\Diablo II`
)

// SystemRegistry is the current user's real registry.
type SystemRegistry struct{}

// GatewayList reads the existing gateway list; none yet is an empty list.
func (SystemRegistry) GatewayList() ([]string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, battleNetKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer k.Close()

	values, _, err := k.GetStringsValue(gatewayValue)
	if errors.Is(err, registry.ErrNotExist) {
		return nil, nil
	}
	if errors.Is(err, registry.ErrUnexpectedType) {
		// Not the multi-string the game writes and reads, so the game can't
		// use it either: start afresh, and SetGatewayList rewrites it with
		// the right type.
		return nil, nil
	}

	return values, err
}

// SetGatewayList writes the gateway list.
func (SystemRegistry) SetGatewayList(values []string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, battleNetKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	return k.SetStringsValue(gatewayValue, values)
}

// String reads a value under the game's own key; one not set is "".
func (SystemRegistry) String(name string) (string, error) {
	k, err := registry.OpenKey(registry.CURRENT_USER, diabloKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer k.Close()

	value, _, err := k.GetStringValue(name)
	if errors.Is(err, registry.ErrNotExist) || errors.Is(err, registry.ErrUnexpectedType) {
		// A value of another type reads as unset; SetString replaces it.
		return "", nil
	}

	return value, err
}

// SetString writes a value under the game's own key.
func (SystemRegistry) SetString(name, value string) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, diabloKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	return k.SetStringValue(name, value)
}

// StartProcess starts a box and lets it run on its own.
func StartProcess(b Box) error {
	cmd := exec.Command(b.Exe, b.Args...)
	cmd.Dir = b.Dir
	// Every launch: an inherited D2UP_* login never reaches a game; the
	// box's own login, if any, comes last.
	cmd.Env = append(Without(WithoutD2UP(os.Environ()), b.Drop), b.Env...)
	if b.Stdin != "" {
		// exec copies it into a pipe and closes the pipe after it.
		cmd.Stdin = strings.NewReader(b.Stdin)
	}
	if b.Output != "" {
		out, err := os.Create(b.Output)
		if err != nil {
			slog.Warn("the game's output can't be kept", "file", b.Output, "err", err)
		} else {
			// The game has its own handle once started.
			defer out.Close()
			cmd.Stdout, cmd.Stderr = out, out
		}
	}
	if b.NoConsole {
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	}

	if err := cmd.Start(); err != nil {
		return err
	}
	if b.Started != nil {
		b.Started(cmd.Process.Pid)
	}

	// The launcher's error mode (Go sets SEM_FAILCRITICALERRORS) is
	// inherited, so a missing DLL ends the game at once with a status code
	// instead of a system box hidden behind the launcher.
	exited := make(chan uint32, 1)
	go func() {
		cmd.Wait()
		if b.Exited != nil {
			b.Exited()
		}
		code := uint32(cmd.ProcessState.ExitCode())
		if b.Ended != nil {
			b.Ended(code)
		}
		exited <- code
	}()
	return WatchStart(exited, false)
}

// SystemProcesses sees the processes running on this Windows.
type SystemProcesses struct{}

// Running returns the processes whose image is exe, compared without case,
// and apart from them those with its file name whose path can't be read.
func (SystemProcesses) Running(exe string) (Running, error) {
	var r Running
	want, err := filepath.Abs(exe)
	if err != nil {
		return r, err
	}
	name := filepath.Base(want)

	err = eachProcess(func(n string) bool { return strings.EqualFold(n, name) }, func(pid uint32) {
		path, perr := imagePath(pid)
		switch {
		case perr != nil:
			slog.Info("a game process whose path can't be read", "pid", pid, "name", name, "err", perr)
			r.Unreadable = append(r.Unreadable, int(pid))
		case strings.EqualFold(filepath.Clean(path), want):
			r.Mine = append(r.Mine, int(pid))
		default:
			slog.Info("a game process from another folder isn't counted", "pid", pid, "path", path, "want", want)
		}
	})
	if err != nil {
		return Running{}, err
	}
	return r, nil
}

// CloseGames ends, with TerminateProcess, every process named in
// GameNames, whatever its folder; a hung game too, as it needs no reply from
// the game. The launcher itself is never one.
func (SystemProcesses) CloseGames(ctx context.Context) (Closed, error) {
	var c Closed
	self := uint32(os.Getpid())

	err := eachProcess(IsGameName, func(pid uint32) {
		if pid == self {
			return
		}
		path, _ := imagePath(pid)
		if err := terminate(pid); err != nil {
			slog.Warn("close: can't end a game process", "pid", pid, "path", path, "err", err)
			c.Failed++
			return
		}
		slog.Info("close: ended a game process", "pid", pid, "path", path)
		c.Ended++
	})
	return c, err
}

// Playing reports whether a game, or a process with one of these file names,
// is running.
func (SystemProcesses) Playing(exes []string) (bool, error) {
	found := false
	err := eachProcess(func(name string) bool { return isOneOf(name, exes) }, func(uint32) { found = true })
	return found, err
}

// eachProcess calls fn with the id of every running process whose exe file
// name passes match.
func eachProcess(match func(name string) bool, fn func(pid uint32)) error {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(snap)

	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if match(windows.UTF16ToString(e.ExeFile[:])) {
			fn(e.ProcessID)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return err
	}
	return nil
}

// terminate ends a process at once, and waits briefly for it to go.
func terminate(pid uint32) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return fmt.Errorf("open: %w", err)
	}
	defer windows.CloseHandle(h)

	if err := windows.TerminateProcess(h, 1); err != nil {
		return fmt.Errorf("terminate: %w", err)
	}
	windows.WaitForSingleObject(h, 3000)
	return nil
}

// imagePath is the full path of a process's exe, or why Windows won't say.
func imagePath(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", fmt.Errorf("open: %w", err)
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, windows.MAX_LONG_PATH)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return "", fmt.Errorf("image name: %w", err)
	}
	return windows.UTF16ToString(buf[:size]), nil
}
