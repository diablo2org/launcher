package launch

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestIsGameName(t *testing.T) {
	for _, name := range []string{"Game.exe", "GAME.EXE", `C:\Program Files\Diablo II\Game.exe`, `Z:\home\p\Diablo II\Diablo II.exe`, "/home/p/d2/game.exe"} {
		if !IsGameName(name) {
			t.Errorf("%q isn't the game", name)
		}
	}
	for _, name := range []string{"Launcher.exe", "wineserver", "Game.exe.bak", "MyGame.exe", `C:\Game.exe\other.exe`, ""} {
		if IsGameName(name) {
			t.Errorf("%q is the game", name)
		}
	}
}

func TestIsGameArgv(t *testing.T) {
	game := [][]string{
		{`Z:\home\p\Diablo II\slashdiablo\Game.exe`, "-w"},
		{`C:\Diablo II\Diablo II.exe`},
		{"/opt/wine/bin/wine", "/home/p/Diablo II/slashdiablo/Game.exe", "-w"},
		{"wine64-preloader", `Z:\d2\Game.exe`},
	}
	for _, argv := range game {
		if !isGameArgv(argv) {
			t.Errorf("%q isn't the game", argv)
		}
	}
	other := [][]string{
		nil,
		{"/usr/bin/wineserver", "Game.exe"},
		{"/usr/bin/vim", "Game.exe"},
		{"/opt/launcher/launcher"},
		{`C:\windows\system32\explorer.exe`, "/desktop"},
		{"/opt/wine/bin/wine", "notepad.exe", "Game.exe"},
	}
	for _, argv := range other {
		if isGameArgv(argv) {
			t.Errorf("%q is the game", argv)
		}
	}
}

func TestParsePS(t *testing.T) {
	out := strings.Join([]string{
		`    1 /sbin/launchd`,
		`  101 Z:\Users\p\Library\Application Support\D2 Launcher\Diablo II\slashdiablo\Game.exe -w`,
		`  102 /Applications/Wine.app/Contents/Resources/wine/bin/wine /Users/p/Diablo II/slashdiablo/Game.exe -w`,
		`  103 C:\Diablo II\Diablo II.exe`,
		`  104 /Applications/Wine.app/Contents/Resources/wine/bin/wineserver`,
		`  105 /usr/bin/vim notes about Game.exe`,
		`  106 /Applications/D2 Launcher.app/Contents/MacOS/launcher`,
		`  107 /Users/p/Game.exe.bak`,
		`  108 Z:\d2\game.exe`,
		`  bad line`,
		``,
	}, "\n")
	got := parsePS(out)
	if want := []int{101, 102, 103, 108}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestClosedText(t *testing.T) {
	for _, tc := range []struct {
		c    Closed
		want string
	}{
		{Closed{}, "No Diablo II was running."},
		{Closed{Ended: 1}, "Ended 1 game process."},
		{Closed{Ended: 3}, "Ended 3 game processes."},
		{Closed{Ended: 2, Failed: 1}, "Ended 2 game processes. 1 couldn't be ended; the launcher log says why."},
		{Closed{Failed: 2}, "2 couldn't be ended; the launcher log says why."},
	} {
		if got := tc.c.Text(); got != tc.want {
			t.Errorf("%+v: %q, want %q", tc.c, got, tc.want)
		}
	}
}

type fakeCloser struct {
	c   Closed
	err error
	n   int
}

func (f *fakeCloser) CloseGames(context.Context) (Closed, error) {
	f.n++
	return f.c, f.err
}

func TestLauncherCloseGames(t *testing.T) {
	l := New(nil, nil)
	if _, err := l.CloseGames(context.Background()); !errors.Is(err, ErrCloseUnsupported) {
		t.Fatalf("no closer: %v", err)
	}

	f := &fakeCloser{c: Closed{Ended: 2}}
	l.SetCloser(f)
	c, err := l.CloseGames(context.Background())
	if err != nil || f.n != 1 || c.Ended != 2 || c.Message != "Ended 2 game processes." {
		t.Fatalf("closed %+v, %v (%d calls)", c, err, f.n)
	}

	f.err = errors.New("no snapshot")
	if _, err := l.CloseGames(context.Background()); err == nil {
		t.Fatal("error lost")
	}
}
