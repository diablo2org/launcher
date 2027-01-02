//go:build windows

package vcredist

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/diablo2org/launcher/internal/fetch"
	"golang.org/x/sys/windows"
)

func signer(t *testing.T, exe string) (string, error) {
	t.Helper()
	name, _ := windows.UTF16PtrFromString(exe)
	f, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer windows.CloseHandle(f)
	return signedBy(exe, f)
}

// An unsigned file is never run.
func TestUnsignedIsRefused(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if who, err := signer(t, exe); err == nil {
		t.Errorf("an unsigned test program passed as signed by %q", who)
	}
	if err := runSigned(exe); err == nil {
		t.Error("an unsigned program was run")
	}
}

// Downloads the real installer and checks its signature; nothing is run.
// Only with VCREDIST_ONLINE=1.
func TestMicrosoftSigned(t *testing.T) {
	if os.Getenv("VCREDIST_ONLINE") == "" {
		t.Skip("VCREDIST_ONLINE isn't set")
	}
	exe := filepath.Join(t.TempDir(), "vc_redist.x86.exe")
	if err := fetch.New(hosts).Unpinned(context.Background(), URL, exe, maxSize); err != nil {
		t.Fatal(err)
	}
	if who, err := signer(t, exe); err != nil || who != "Microsoft Corporation" {
		t.Errorf("signed by %q, %v", who, err)
	}

	// One changed byte breaks the signature.
	b, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 1
	bad := filepath.Join(t.TempDir(), "changed.exe")
	if err := os.WriteFile(bad, b, 0o644); err != nil {
		t.Fatal(err)
	}
	if who, err := signer(t, bad); err == nil {
		t.Errorf("a changed installer passed as signed by %q", who)
	}
}
