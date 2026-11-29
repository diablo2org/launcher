package launch

import (
	"errors"
	"os"
	"os/exec"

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

	// The launcher's error mode (Go sets SEM_FAILCRITICALERRORS) is
	// inherited, so a missing DLL ends the game at once with a status code
	// instead of a system box hidden behind the launcher.
	exited := make(chan uint32, 1)
	go func() {
		cmd.Wait()
		exited <- uint32(cmd.ProcessState.ExitCode())
	}()
	return WatchStart(exited, false)
}
