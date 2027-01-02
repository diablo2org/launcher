//go:build windows

package vcredist

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Supported is whether there is a redistributable to install here.
const Supported = true

// runtimeKey is where the x86 installer records itself, in the 32-bit view.
const runtimeKey = `SOFTWARE\Microsoft\VisualStudio\14.0\VC\Runtimes\X86`

// Missing reports whether the x86 redistributable isn't installed.
func Missing() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, runtimeKey, registry.QUERY_VALUE|registry.WOW64_32KEY)
	if err != nil {
		// Anything but "no such key" says nothing either way.
		return errors.Is(err, registry.ErrNotExist)
	}
	defer k.Close()

	installed, _, err := k.GetIntegerValue("Installed")
	return err != nil || installed == 0
}

// runSigned runs exe as administrator if Microsoft signed it, and waits.
func runSigned(exe string) error {
	// Held open without sharing writes or deletes until the installer is
	// done, so what runs as administrator is the file that was checked.
	name, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	f, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(f)

	signer, err := signedBy(exe, f)
	if err != nil {
		return fmt.Errorf("the downloaded Visual C++ Redistributable isn't signed properly, so it wasn't run: %w", err)
	}
	if signer != "Microsoft Corporation" {
		return fmt.Errorf("the downloaded Visual C++ Redistributable is signed by %q, not Microsoft, so it wasn't run", signer)
	}

	code, err := runElevated(exe, "/install /passive /norestart")
	if err != nil {
		return err
	}
	return exitError(code)
}

var (
	wintrust           = windows.NewLazySystemDLL("wintrust.dll")
	procProvData       = wintrust.NewProc("WTHelperProvDataFromStateData")
	procProvSigner     = wintrust.NewProc("WTHelperGetProvSignerFromChain")
	procProvCert       = wintrust.NewProc("WTHelperGetProvCertFromChain")
	procShellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
)

// providerCert is the start of CRYPT_PROVIDER_CERT.
type providerCert struct {
	size uint32
	cert *windows.CertContext
}

// signedBy checks exe's Authenticode signature, as Windows would, and returns
// the organisation in the certificate it was signed with. f is exe, open.
func signedBy(exe string, f windows.Handle) (string, error) {
	name, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return "", err
	}
	file := &windows.WinTrustFileInfo{FilePath: name, File: f}
	file.Size = uint32(unsafe.Sizeof(*file))
	data := &windows.WinTrustData{
		UIChoice:                        windows.WTD_UI_NONE,
		RevocationChecks:                windows.WTD_REVOKE_NONE,
		UnionChoice:                     windows.WTD_CHOICE_FILE,
		FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(file),
		StateAction:                     windows.WTD_STATEACTION_VERIFY,
	}
	data.Size = uint32(unsafe.Sizeof(*data))

	verr := windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	defer func() {
		data.StateAction = windows.WTD_STATEACTION_CLOSE
		windows.WinVerifyTrustEx(windows.InvalidHWND, &windows.WINTRUST_ACTION_GENERIC_VERIFY_V2, data)
	}()
	if verr != nil {
		return "", verr
	}

	// The certificate comes from the check that just passed, never from a
	// second reading of the file.
	prov, _, _ := procProvData.Call(uintptr(data.StateData))
	if prov == 0 {
		return "", errors.New("no signature details")
	}
	signer, _, _ := procProvSigner.Call(prov, 0, 0, 0)
	if signer == 0 {
		return "", errors.New("no signer")
	}
	p, _, _ := procProvCert.Call(signer, 0)
	if p == 0 {
		return "", errors.New("no signer certificate")
	}
	// p is the API's own memory, not Go's.
	cert := (*(**providerCert)(unsafe.Pointer(&p))).cert
	if cert == nil {
		return "", errors.New("no signer certificate")
	}

	oid := []byte("2.5.4.10\x00") // szOID_ORGANIZATION_NAME
	buf := make([]uint16, 256)
	n := windows.CertGetNameString(cert, windows.CERT_NAME_ATTR_TYPE, 0, unsafe.Pointer(&oid[0]), &buf[0], uint32(len(buf)))
	if n <= 1 {
		return "", errors.New("the signer's certificate names no organisation")
	}
	return windows.UTF16ToString(buf), nil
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

// runElevated runs exe as administrator, which shows Windows' permission
// prompt, and returns its exit code. A No is ErrCancelled.
func runElevated(exe, args string) (uint32, error) {
	verb, _ := windows.UTF16PtrFromString("runas")
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return 0, err
	}
	params, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return 0, err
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
		nShow:        windows.SW_SHOWNORMAL,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))

	if r, _, e := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		if errors.Is(e, windows.ERROR_CANCELLED) {
			return 0, ErrCancelled
		}
		return 0, fmt.Errorf("can't start the Visual C++ Redistributable's installer: %w", e)
	}
	if info.hProcess == 0 {
		return 0, errors.New("can't start the Visual C++ Redistributable's installer")
	}
	defer windows.CloseHandle(info.hProcess)

	if _, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE); err != nil {
		return 0, err
	}
	var code uint32
	err = windows.GetExitCodeProcess(info.hProcess, &code)
	return code, err
}
