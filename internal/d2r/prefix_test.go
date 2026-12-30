package d2r

import (
	"os"
	"path/filepath"
	"testing"
)

// fakePrefix makes a Wine prefix, with Battle.net's record of starting D2R
// in its registry when launched is set.
func fakePrefix(t *testing.T, dir string, launched bool) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "drive_c", "windows"), 0o755); err != nil {
		t.Fatal(err)
	}
	user := "WINE REGISTRY Version 2\n\n[Software\\\\Wine] 1795099537\n"
	if launched {
		user += "\n[Software\\\\Blizzard Entertainment\\\\Battle.net\\\\Launch Options\\\\OSI] 1795099537\n#time=1dd7834a3a5b41c\n\"value\"=\"x\"\n"
	}
	os.WriteFile(filepath.Join(dir, "user.reg"), []byte(user), 0o644)
	os.WriteFile(filepath.Join(dir, "system.reg"), []byte("WINE REGISTRY Version 2\n"), 0o644)
	return dir
}

func TestCheckPrefix(t *testing.T) {
	root := t.TempDir()
	if err := CheckPrefix(""); err != ErrNoPrefix {
		t.Errorf("CheckPrefix(\"\") = %v", err)
	}
	if err := CheckPrefix(root); err == nil {
		t.Error("an empty folder is a prefix")
	}
	p := fakePrefix(t, filepath.Join(root, "pfx"), false)
	if err := CheckPrefix(p); err != nil {
		t.Error(err)
	}
	if HasLaunchRecord(p) {
		t.Error("a prefix without Battle.net's record has it")
	}
	fakePrefix(t, p, true)
	if !HasLaunchRecord(p) {
		t.Error("Battle.net's record isn't seen")
	}

	// A key below it, or one named alike, isn't the record.
	other := fakePrefix(t, filepath.Join(root, "other"), false)
	os.WriteFile(filepath.Join(other, "user.reg"), []byte("[Software\\\\Blizzard Entertainment\\\\Battle.net\\\\Launch Options\\\\OSIX] 1\n"), 0o644)
	if HasLaunchRecord(other) {
		t.Error("a key named alike counts as the record")
	}
}

// The client plays in the prefix where Battle.net started D2R: the one
// holding the install first, else another found; without any record, the
// prefix holding the install.
func TestFindPrefix(t *testing.T) {
	root := t.TempDir()
	own := fakePrefix(t, filepath.Join(root, "battlenet", "bottle"), false)
	game := fakeInstall(t, filepath.Join(own, "drive_c", "Program Files (x86)", FolderName))
	elsewhere := fakePrefix(t, filepath.Join(root, "whisky"), true)
	notPrefix := filepath.Join(root, "Games", "readme")
	os.MkdirAll(notPrefix, 0o755)

	if p := PrefixOf(game); p != own {
		t.Errorf("PrefixOf = %q, want %q", p, own)
	}
	if p := PrefixOf(filepath.Join(root, "media", FolderName)); p != "" {
		t.Errorf("PrefixOf outside a prefix = %q", p)
	}
	if p := findPrefix(game, []string{notPrefix, elsewhere}); p != elsewhere {
		t.Errorf("findPrefix = %q, want the one with the record, %q", p, elsewhere)
	}
	if p := findPrefix(game, []string{notPrefix}); p != own {
		t.Errorf("findPrefix without a record = %q, want %q", p, own)
	}
	fakePrefix(t, own, true)
	if p := findPrefix(game, []string{elsewhere}); p != own {
		t.Errorf("findPrefix = %q, want the install's own %q", p, own)
	}
	// An install on a mounted volume plays in the prefix Battle.net ran it in.
	if p := findPrefix(filepath.Join(root, "media", FolderName), []string{notPrefix, elsewhere}); p != elsewhere {
		t.Errorf("findPrefix for a mounted install = %q", p)
	}
	if p := findPrefix(filepath.Join(root, "media", FolderName), nil); p != "" {
		t.Errorf("findPrefix with nothing = %q", p)
	}
}
