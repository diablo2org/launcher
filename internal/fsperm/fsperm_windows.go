//go:build windows

package fsperm

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// mu keeps to one permission prompt at a time: a second caller for the same
// folder finds it writable once the first is done.
var mu sync.Mutex

// EnsureWritable creates dir and any missing parents and checks the
// launcher can write in it. If Windows refuses, it asks the player once (UAC)
// to let the elevated step create dir and give their account full control of
// it. A No to that prompt is a CancelledError.
func EnsureWritable(dir string) error {
	dir = filepath.Clean(dir)
	err := tryWritable(dir)
	if err == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}

	mu.Lock()
	defer mu.Unlock()
	if err := tryWritable(dir); err == nil || !errors.Is(err, fs.ErrPermission) {
		return err
	}

	if err := checkTarget(dir, protectedFolders()); err != nil {
		return err
	}
	sid, err := currentSID()
	if err != nil {
		return fmt.Errorf("can't create %s: %w", dir, err)
	}
	if err := elevate(dir, sid); err != nil {
		return err
	}

	if err := tryWritable(dir); err != nil {
		return fmt.Errorf("%s still can't be written to after giving permission: %w", dir, err)
	}
	return nil
}

// tryWritable creates dir and writes a throwaway file in it, since an
// existing folder can be readable but not writable.
func tryWritable(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".launcher-write-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	f.Close()
	return os.Remove(name)
}

// currentSID is the SID of the account the launcher runs as. It is taken
// here, unelevated, because the elevated step may run as a different
// (administrator) account.
func currentSID() (string, error) {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// protectedFolders are Windows' own folders, from the system rather than the
// environment, which the elevated process doesn't share.
func protectedFolders() protected {
	known := func(ids ...*windows.KNOWNFOLDERID) []string {
		var out []string
		for _, id := range ids {
			if p, err := windows.KnownFolderPath(id, 0); err == nil && p != "" {
				out = append(out, filepath.Clean(p))
			}
		}
		return out
	}
	return protected{
		exact: known(windows.FOLDERID_ProgramFiles, windows.FOLDERID_ProgramFilesX86,
			windows.FOLDERID_ProgramFilesX64, windows.FOLDERID_ProgramData, windows.FOLDERID_UserProfiles),
		trees: known(windows.FOLDERID_Windows),
	}
}

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         uintptr
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     uintptr
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    uintptr
	dwHotKey     uint32
	hIcon        uintptr
	hProcess     windows.Handle
}

const (
	seeMaskNoCloseProcess = 0x00000040
	seeMaskNoAsync        = 0x00000100
	seeMaskFlagNoUI       = 0x00000400
)

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// elevate runs the launcher's exe as administrator with Flag, which shows
// the UAC prompt, and waits for it.
func elevate(dir, sid string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}

	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(windows.ComposeCommandLine([]string{Flag, dir, sid}))
	if err != nil {
		return err
	}

	// ShellExecuteEx wants COM set up on the calling thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE); err == nil || err == syscall.Errno(1) { // S_OK or S_FALSE
		defer windows.CoUninitialize()
	}

	info := shellExecuteInfo{
		fMask:        seeMaskNoCloseProcess | seeMaskNoAsync | seeMaskFlagNoUI,
		hwnd:         uintptr(windows.GetForegroundWindow()),
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        windows.SW_HIDE,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))

	if r, _, e := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if errors.Is(e, windows.ERROR_CANCELLED) {
			return &CancelledError{Dir: dir}
		}
		return fmt.Errorf("can't ask Windows for permission to create %s: %w", dir, e)
	}
	if info.hProcess == 0 {
		return fmt.Errorf("can't ask Windows for permission to create %s", dir)
	}
	defer windows.CloseHandle(info.hProcess)

	if _, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE); err != nil {
		return err
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &code); err != nil {
		return err
	}
	switch code {
	case exitOK:
		return nil
	case exitRefused:
		return fmt.Errorf("the launcher won't change the permissions of %s: pick another folder", dir)
	default:
		return fmt.Errorf("couldn't create %s or give you access to it (code %d): pick another folder", dir, code)
	}
}

// fileAllAccess is FILE_ALL_ACCESS, the "Full control" of a folder's
// Security tab.
const fileAllAccess = windows.STANDARD_RIGHTS_REQUIRED | windows.SYNCHRONIZE | 0x1FF

// RunElevated is the elevated step: args are the folder and the player's
// SID. It creates the folder and grants that account full control, inherited
// by everything inside, and returns the process's exit code. It does nothing
// else, and refuses any folder or account checkTarget or checkSID would.
func RunElevated(args []string) int {
	if len(args) != 2 {
		return exitRefused
	}
	dir, sidText := args[0], args[1]
	if filepath.Clean(dir) != dir || checkTarget(dir, protectedFolders()) != nil || checkSID(sidText) != nil {
		return exitRefused
	}
	sid, err := windows.StringToSid(sidText)
	if err != nil || !sid.IsValid() {
		return exitRefused
	}

	if err := os.MkdirAll(dir, 0o755); err != nil {
		return exitFailed
	}
	// Only a real folder, never a link or junction to somewhere else.
	if info, err := os.Lstat(dir); err != nil || !info.Mode().IsDir() {
		return exitRefused
	}

	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return exitFailed
	}
	old, _, err := sd.DACL()
	if err != nil {
		return exitFailed
	}
	acl, err := windows.ACLFromEntries([]windows.EXPLICIT_ACCESS{{
		AccessPermissions: fileAllAccess,
		AccessMode:        windows.GRANT_ACCESS,
		Inheritance:       windows.SUB_CONTAINERS_AND_OBJECTS_INHERIT,
		Trustee: windows.TRUSTEE{
			TrusteeForm:  windows.TRUSTEE_IS_SID,
			TrusteeType:  windows.TRUSTEE_IS_USER,
			TrusteeValue: windows.TrusteeValueFromSID(sid),
		},
	}}, old)
	if err != nil {
		return exitFailed
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION, nil, nil, acl, nil); err != nil {
		return exitFailed
	}

	return exitOK
}
