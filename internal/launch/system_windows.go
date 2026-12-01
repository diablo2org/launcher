package launch

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	cmd.Env = append(WithoutD2UP(os.Environ()), b.Env...)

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
		exited <- uint32(cmd.ProcessState.ExitCode())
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

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return r, err
	}
	defer windows.CloseHandle(snap)

	e := windows.ProcessEntry32{Size: uint32(unsafe.Sizeof(windows.ProcessEntry32{}))}
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if !strings.EqualFold(windows.UTF16ToString(e.ExeFile[:]), name) {
			continue
		}
		path, perr := imagePath(e.ProcessID)
		switch {
		case perr != nil:
			slog.Info("a game process whose path can't be read", "pid", e.ProcessID, "name", name, "err", perr)
			r.Unreadable = append(r.Unreadable, int(e.ProcessID))
		case strings.EqualFold(filepath.Clean(path), want):
			r.Mine = append(r.Mine, int(e.ProcessID))
		default:
			slog.Info("a game process from another folder isn't counted", "pid", e.ProcessID, "path", path, "want", want)
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return Running{}, err
	}
	return r, nil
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
