// Package vcredist installs Microsoft's Visual C++ Redistributable (x86),
// which some servers' DLLs need and Windows doesn't come with. Only Windows
// has it to install; under Wine, Wine brings its own.
package vcredist

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/diablo2org/launcher/internal/fetch"
)

// URL is Microsoft's permanent link to the newest x86 installer. The game is
// 32-bit, so it's the x86 one on 64-bit Windows too.
const URL = "https://aka.ms/vc14/vc_redist.x86.exe"

// hosts are where URL may lead: Microsoft's short links and its downloads.
var hosts = []string{"aka.ms", "download.visualstudio.microsoft.com", "download.microsoft.com"}

// maxSize is well above the installer's size (7 to 14 MB so far).
const maxSize = 64 << 20

// ErrCancelled is the player's No to Windows' permission prompt, or a
// cancelled installer.
var ErrCancelled = errors.New("the Visual C++ Redistributable wasn't installed: permission was refused or the installer was cancelled")

// Install downloads the installer from Microsoft, checks that Microsoft
// signed it, and runs it as administrator, for which Windows asks the player.
// It returns once the installer is done.
func Install(ctx context.Context, opts ...fetch.Option) error {
	if !Supported {
		return errors.New("the Visual C++ Redistributable is only for Windows")
	}

	dir, err := os.MkdirTemp("", "d2launcher-vcredist-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	exe := filepath.Join(dir, "vc_redist.x86.exe")
	if err := fetch.New(hosts, opts...).Unpinned(ctx, URL, exe, maxSize); err != nil {
		return fmt.Errorf("downloading the Visual C++ Redistributable from Microsoft: %w", err)
	}

	return runSigned(exe)
}

// exitError is what the installer's exit code means: nil when the
// redistributable is there now.
func exitError(code uint32) error {
	switch code {
	case 0,
		1638, // ERROR_PRODUCT_VERSION: a newer one is installed
		1641, // ERROR_SUCCESS_REBOOT_INITIATED
		3010: // ERROR_SUCCESS_REBOOT_REQUIRED
		return nil
	case 1223, 1602: // ERROR_CANCELLED, ERROR_INSTALL_USEREXIT
		return ErrCancelled
	case 1618: // ERROR_INSTALL_ALREADY_RUNNING
		return errors.New("Windows is busy with another installation: let it finish, then try again")
	}
	return fmt.Errorf("the Visual C++ Redistributable's installer failed (code %d)", code)
}
