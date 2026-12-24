package launch

import "testing"

type watching func(exes []string) (bool, error)

func (w watching) Playing(exes []string) (bool, error) { return w(exes) }

func TestPlaying(t *testing.T) {
	l := New(nil, nil)
	if _, err := l.Playing(); err == nil {
		t.Error("no error when it can't tell")
	}
	l.SetWatcher(watching(func(exes []string) (bool, error) { return isOneOf("D2R-Client.exe", exes), nil }))
	if on, err := l.Playing("d2r-client.exe"); !on || err != nil {
		t.Errorf("Playing = %v, %v", on, err)
	}
	if on, _ := l.Playing("other.exe"); on {
		t.Error("another program counted")
	}
	if !isOneOf("game.EXE", nil) || isOneOf("Steam.exe", []string{"d2r-client.exe"}) {
		t.Error("isOneOf")
	}
}
