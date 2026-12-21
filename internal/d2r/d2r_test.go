package d2r

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestSupported(t *testing.T) {
	want := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	if Supported() != want {
		t.Errorf("Supported() = %v on %s, want %v", Supported(), runtime.GOOS, want)
	}
}

// fakeInstall makes a folder that looks like Battle.net's D2R install.
func fakeInstall(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "Data", "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{Exe, ".build.info"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheck(t *testing.T) {
	good := fakeInstall(t, t.TempDir())
	if err := Check(good); err != nil {
		t.Errorf("install: %v", err)
	}

	if err := Check(""); err != ErrNoFolder {
		t.Errorf("none: %v", err)
	}
	if err := Check(filepath.Join(good, "missing")); err == nil || !strings.Contains(err.Error(), "doesn't exist") {
		t.Errorf("missing folder: %v", err)
	}

	for _, tt := range []struct {
		remove, want string
	}{
		{Exe, "has no D2R.exe"},
		{"Data", "has no Data folder"},
		{".build.info", "has no .build.info"},
	} {
		dir := fakeInstall(t, t.TempDir())
		os.RemoveAll(filepath.Join(dir, tt.remove))
		if err := Check(dir); err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("without %s: %v", tt.remove, err)
		}
	}

	// A folder named D2R.exe isn't the game.
	dir := fakeInstall(t, t.TempDir())
	os.Remove(filepath.Join(dir, Exe))
	os.Mkdir(filepath.Join(dir, Exe), 0o755)
	if err := Check(dir); err == nil {
		t.Error("D2R.exe folder accepted")
	}
}

func TestDetect(t *testing.T) {
	root := t.TempDir()
	env := map[string]string{"ProgramFiles(x86)": filepath.Join(root, "x86"), "ProgramFiles": filepath.Join(root, "x64")}
	getenv := func(k string) string { return env[k] }

	registered := filepath.Join(root, "Games", "D2R")
	got := candidates([]string{registered, registered + string(filepath.Separator), ""}, getenv)
	want := []string{registered, filepath.Join(root, "x86", FolderName), filepath.Join(root, "x64", FolderName)}
	if !slices.Equal(got, want) {
		t.Errorf("candidates = %q, want %q", got, want)
	}

	// Nothing installed anywhere.
	if dir := detect(got); dir != "" {
		t.Errorf("detect with nothing installed = %q", dir)
	}
	// The default folder, when the registry's is gone.
	fakeInstall(t, want[2])
	if dir := detect(got); dir != want[2] {
		t.Errorf("detect = %q, want %q", dir, want[2])
	}
	// The registry's install first.
	fakeInstall(t, registered)
	if dir := detect(got); dir != registered {
		t.Errorf("detect = %q, want %q", dir, registered)
	}
}

func testLaunch() Launch {
	return Launch{
		Client:      filepath.Join("base", "hellforged-d2r", "d2r-client.exe"),
		Game:        `C:\Program Files (x86)\Diablo II Resurrected`,
		ModArchive:  filepath.Join("base", "hellforged", "hellforged.mpq"),
		ClassicDir:  filepath.Join("base", "hellforged"),
		Realm:       "hf-realm.diablo2.org",
		Tunnel:      "wss://hf-relay.diablo2.org",
		Account:     "dc1540745955438108712",
		Ticket:      "0123456789abcdef0123456789abcdef",
		TunnelToken: "dc154.1.mac",
		Log:         filepath.Join("base", "hellforged-d2r", "d2r-client.log"),
	}
}

func TestBox(t *testing.T) {
	t.Setenv("RUST_BACKTRACE", "")
	l := testLaunch()
	b, err := l.Box()
	if err != nil {
		t.Fatal(err)
	}

	if b.Exe != l.Client || b.Dir != filepath.Dir(l.Client) || b.Output != l.Log || !b.NoConsole || !b.Resurrected {
		t.Errorf("box = %+v", b)
	}
	if want := []string{"realm", "--server", "hf-realm.diablo2.org", "--ticket-stdin"}; !slices.Equal(b.Args, want) {
		t.Errorf("args = %q, want %q", b.Args, want)
	}
	// The login goes on standard input, one line each, never the command
	// line or the environment.
	if b.Stdin != l.Account+"\n"+l.Ticket+"\n" {
		t.Errorf("stdin = %q", b.Stdin)
	}
	for _, s := range append(append([]string{}, b.Args...), b.Env...) {
		if strings.Contains(s, l.Ticket) {
			t.Errorf("the ticket is in %q", s)
		}
	}

	for _, want := range []string{
		"D2R_GAME=" + l.Game,
		"D2R_MOD_MPQ=" + l.ModArchive,
		"D2R_CLASSIC_DIR=" + l.ClassicDir,
		"D2R_TUNNEL_URL=wss://hf-relay.diablo2.org",
		"D2R_TUNNEL_TOKEN=dc154.1.mac",
		"D2R_CLIENT_CHECKED_WINDOW1300=1",
		"RUST_BACKTRACE=1",
	} {
		if !slices.Contains(b.Env, want) {
			t.Errorf("env %q lacks %s", b.Env, want)
		}
	}
	for _, name := range []string{"D2R_REALM_PASSWORD", "D2R_TUNNEL_TOKEN", "D2R_TUNNEL_URL"} {
		if !slices.Contains(b.Drop, name) {
			t.Errorf("drop %q lacks %s", b.Drop, name)
		}
	}
}

func TestEnvWithoutModOrTunnel(t *testing.T) {
	t.Setenv("RUST_BACKTRACE", "full")
	l := testLaunch()
	l.ModArchive, l.ClassicDir, l.TunnelToken = "", "", ""
	env := l.Env()

	// D2R's own tables, said outright so an "auto" can't find a mod.
	if !slices.Contains(env, "D2R_MOD_MPQ=0") {
		t.Errorf("env = %q", env)
	}
	for _, kv := range env {
		for _, p := range []string{"D2R_TUNNEL_", "D2R_CLASSIC_DIR=", "RUST_BACKTRACE="} {
			if strings.HasPrefix(kv, p) {
				t.Errorf("env has %s", kv)
			}
		}
	}
}

// Under Wine the client is given its paths as Windows paths; "0" and the
// client's own folder, which the starter uses, stay as they are.
func TestEnvGamePath(t *testing.T) {
	l := testLaunch()
	l.Game, l.ModArchive, l.ClassicDir = "/Volumes/Windows/Diablo II Resurrected", "/Users/p/Diablo II/hf/hf.mpq", "/Users/p/Diablo II/hf"
	l.GamePath = func(p string) string { return "Z:" + strings.ReplaceAll(p, "/", `\`) }
	l.Prefix = "/Users/p/Library/Application Support/CrossOver/Bottles/Battle.net"
	b, err := l.Box()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`D2R_GAME=Z:\Volumes\Windows\Diablo II Resurrected`,
		`D2R_MOD_MPQ=Z:\Users\p\Diablo II\hf\hf.mpq`,
		`D2R_CLASSIC_DIR=Z:\Users\p\Diablo II\hf`,
	} {
		if !slices.Contains(b.Env, want) {
			t.Errorf("env %q lacks %s", b.Env, want)
		}
	}
	if b.Exe != l.Client || b.Output != l.Log || b.Prefix != l.Prefix {
		t.Errorf("box = %+v", b)
	}

	l.ModArchive, l.ClassicDir = "", ""
	if env := l.Env(); !slices.Contains(env, "D2R_MOD_MPQ=0") {
		t.Errorf("env without a mod = %q", env)
	}
}

func TestBoxRefusesOddLogins(t *testing.T) {
	for name, change := range map[string]func(*Launch){
		"account with a line break": func(l *Launch) { l.Account = "dc42\nother" },
		"empty account":             func(l *Launch) { l.Account = "" },
		"long account":              func(l *Launch) { l.Account = strings.Repeat("a", 32) },
		"ticket with a line break":  func(l *Launch) { l.Ticket = "t1\nt2" },
		"ticket with a space":       func(l *Launch) { l.Ticket = "t1 t2" },
		"empty ticket":              func(l *Launch) { l.Ticket = "" },
		"tunnel token line break":   func(l *Launch) { l.TunnelToken = "a\nb" },
		"realm with a space":        func(l *Launch) { l.Realm = "realm host" },
		"realm as an option":        func(l *Launch) { l.Realm = "--check" },
	} {
		l := testLaunch()
		change(&l)
		if _, err := l.Box(); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}

	l := testLaunch()
	l.Realm = "hf-realm.diablo2.org:6112"
	if _, err := l.Box(); err != nil {
		t.Errorf("realm with a port: %v", err)
	}
}

func TestResolve(t *testing.T) {
	root := t.TempDir()
	game := fakeInstall(t, filepath.Join(root, "steamapps", "common", "Diablo II Resurrected"))

	// The install itself, and folders up to two above it.
	for _, dir := range []string{game, filepath.Join(root, "steamapps", "common"), filepath.Join(root, "steamapps")} {
		if got, err := Resolve(dir); err != nil || got != game {
			t.Errorf("Resolve(%s) = %q, %v; want %q", dir, got, err, game)
		}
	}
	// Three folders above is too far: the folder's own error.
	if got, err := Resolve(root); err == nil || !strings.Contains(err.Error(), "has no D2R.exe") || got != root {
		t.Errorf("Resolve(root) = %q, %v", got, err)
	}
	if _, err := Resolve(""); err != ErrNoFolder {
		t.Errorf("Resolve(\"\") = %v", err)
	}
	// A subfolder named Data is the game's storage, never searched.
	other := t.TempDir()
	fakeInstall(t, filepath.Join(other, "Data", "nested"))
	if _, err := Resolve(other); err == nil {
		t.Error("found an install under Data")
	}
}

func TestSteamGames(t *testing.T) {
	steam := t.TempDir()
	lib := t.TempDir()
	// Steam's own folder lists a second library, escaped as Steam writes it.
	vdf := "\"libraryfolders\"\n{\n\t\"0\"\n\t{\n\t\t\"path\"\t\t\"" + strings.ReplaceAll(steam, `\`, `\\`) + "\"\n\t}\n\t\"1\"\n\t{\n\t\t\"path\"\t\t\"" + strings.ReplaceAll(lib, `\`, `\\`) + "\"\n\t\t\"apps\"\n\t\t{\n\t\t\t\"" + SteamApp + "\"\t\t\"12345\"\n\t\t}\n\t}\n}\n"
	os.MkdirAll(filepath.Join(steam, "steamapps"), 0o755)
	if err := os.WriteFile(filepath.Join(steam, "steamapps", "libraryfolders.vdf"), []byte(vdf), 0o644); err != nil {
		t.Fatal(err)
	}
	// The app's manifest in the second library names its folder.
	os.MkdirAll(filepath.Join(lib, "steamapps"), 0o755)
	acf := "\"AppState\"\n{\n\t\"appid\"\t\t\"" + SteamApp + "\"\n\t\"installdir\"\t\t\"D2R Infernal\"\n}\n"
	if err := os.WriteFile(filepath.Join(lib, "steamapps", "appmanifest_"+SteamApp+".acf"), []byte(acf), 0o644); err != nil {
		t.Fatal(err)
	}
	game := fakeInstall(t, filepath.Join(lib, "steamapps", "common", "D2R Infernal"))

	got := steamGames([]string{steam, ""})
	if !slices.Contains(got, game) {
		t.Errorf("steamGames = %q, want %q in it", got, game)
	}
	if dir := detect(got); dir != game {
		t.Errorf("detect = %q, want %q", dir, game)
	}

	// No manifest: the Diablo II folders of steamapps\common.
	os.Remove(filepath.Join(lib, "steamapps", "appmanifest_"+SteamApp+".acf"))
	globbed := fakeInstall(t, filepath.Join(lib, "steamapps", "common", "Diablo II Resurrected"))
	if got := steamGames([]string{steam}); !slices.Contains(got, globbed) {
		t.Errorf("steamGames without manifest = %q", got)
	}
}

func TestVDFValues(t *testing.T) {
	text := "\"x\"\n{\n\t\"path\"\t\t\"C:\\\\Program Files (x86)\\\\Steam\"\n\t\"Path\" \"D:\\\\Games\"\n\t\"other\"\t\"y\"\n}"
	want := []string{`C:\Program Files (x86)\Steam`, `D:\Games`}
	if got := vdfValues(text, "path"); !slices.Equal(got, want) {
		t.Errorf("vdfValues = %q, want %q", got, want)
	}
}

// fakeSteam makes a folder that looks like Steam's D2R install: D2R.exe and
// data\.build.config beside the chunk files, no .build.info.
func fakeSteam(t *testing.T, dir string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{Exe, filepath.Join("data", SteamBuildConfig), filepath.Join("data", "00-00000001.data")} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestCheckSteam(t *testing.T) {
	root := t.TempDir()
	game := fakeSteam(t, filepath.Join(root, "steamapps", "common", "Diablo II Resurrected"))
	if err := Check(game); err != nil {
		t.Errorf("steam install: %v", err)
	}
	if got, err := Resolve(filepath.Join(root, "steamapps")); err != nil || got != game {
		t.Errorf("Resolve = %q, %v", got, err)
	}
	// Without D2R.exe it's still not the game.
	os.Remove(filepath.Join(game, Exe))
	if err := Check(game); err == nil || !strings.Contains(err.Error(), "has no D2R.exe") {
		t.Errorf("steam without D2R.exe: %v", err)
	}
	// Without .build.config it's a Battle.net folder missing its files.
	game2 := fakeSteam(t, t.TempDir())
	os.Remove(filepath.Join(game2, "data", SteamBuildConfig))
	// (Linux tells data from Data, so the refusal names either.)
	if err := Check(game2); err == nil || !(strings.Contains(err.Error(), ".build.info") || strings.Contains(err.Error(), "Data folder")) {
		t.Errorf("steam without .build.config: %v", err)
	}
}
