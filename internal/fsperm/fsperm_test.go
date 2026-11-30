package fsperm

import (
	"errors"
	"testing"
)

func TestCheckTarget(t *testing.T) {
	p := protected{
		exact: []string{`C:\Program Files`, `C:\Program Files (x86)`, `C:\ProgramData`, `C:\Users`},
		trees: []string{`C:\Windows`},
	}

	ok := []string{
		`C:\Games`,
		`C:\Diablo II`,
		`c:\games\Diablo II`,
		`C:\Program Files\Diablo II`,
		`C:\Program Files (x86)\Diablo II`,
		`D:\Games\Diablo II`,
		`C:\Users\me\Games`,
		`C:\WindowsGames`,
	}
	for _, dir := range ok {
		if err := checkTarget(dir, p); err != nil {
			t.Errorf("checkTarget(%q) = %v, want nil", dir, err)
		}
	}

	bad := []string{
		``,
		`C:`,
		`C:\`,
		`c:\`,
		`C:Games`,
		`Games`,
		`\Games`,
		`\\server\share\Games`,
		`\\?\C:\Games`,
		`C:/Games`,
		`C:\Games\`,
		`C:\Games\\Diablo`,
		`C:\Games\..\Windows`,
		`C:\Games\.\Diablo`,
		`C:\Games\Dia*blo`,
		`C:\Games\Dia:blo`,
		`C:\Games\Diablo.`,
		`C:\Games\Diablo `,
		"C:\\Games\\Dia\x01blo",
		`1:\Games`,
		`C:\Program Files`,
		`c:\program files (x86)`,
		`C:\ProgramData`,
		`C:\Users`,
		`C:\Windows`,
		`C:\windows\System32`,
		`C:\Windows\Temp\Diablo II`,
	}
	for _, dir := range bad {
		if err := checkTarget(dir, p); err == nil {
			t.Errorf("checkTarget(%q) = nil, want an error", dir)
		}
	}
}

func TestCheckTargetNoProtected(t *testing.T) {
	// Drive roots are refused even when the system folders couldn't be read.
	if err := checkTarget(`C:\`, protected{}); err == nil {
		t.Error(`checkTarget("C:\") with no protected folders = nil`)
	}
	if err := checkTarget(`C:\Games`, protected{exact: []string{""}, trees: []string{""}}); err != nil {
		t.Errorf("empty protected entries refused C:\\Games: %v", err)
	}
}

func TestCheckSID(t *testing.T) {
	ok := []string{
		"S-1-5-21-3623811015-3361044348-30300820-1013",
		"S-1-5-21-1-2-3-500",
		"S-1-12-1-1234567890-1234567890-1234567890-1234567890",
	}
	for _, s := range ok {
		if err := checkSID(s); err != nil {
			t.Errorf("checkSID(%q) = %v, want nil", s, err)
		}
	}

	bad := []string{
		"",
		"S-1-1-0",      // Everyone
		"S-1-5-11",     // Authenticated Users
		"S-1-5-32-545", // Users
		"S-1-5-32-544", // Administrators
		"S-1-5-18",     // SYSTEM
		"S-1-5-21-1-2-3",
		"S-1-5-21-1-2-3-x",
		"S-1-5-21-1-2-3-500 ",
		"S-1-5-21-1-2-3-500\n",
		"s-1-5-21-1-2-3-500",
		"S-1-5-21-1-2-3-12345678901",
	}
	for _, s := range bad {
		if err := checkSID(s); err == nil {
			t.Errorf("checkSID(%q) = nil, want an error", s)
		}
	}
}

func TestCancelledError(t *testing.T) {
	var err error = &CancelledError{Dir: `C:\Games`}
	if !errors.Is(err, ErrCancelled) {
		t.Error("CancelledError doesn't match ErrCancelled")
	}
}
