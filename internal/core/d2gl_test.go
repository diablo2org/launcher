package core

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestD2GLProfilesOnPlay(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.m.Servers(ctx)

	h.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	h.m.SetInstances(ctx, "slash", 2, true)

	if err := h.m.SetD2GLResolutions("slash", "3840x2160", "bogus"); err == nil {
		t.Error("unknown resolution accepted")
	}
	if err := h.m.SetD2GLResolutions("slash", "3840x2160", "1600x900"); err != nil {
		t.Fatal(err)
	}

	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}

	main := h.read(t, "d2gl_main.ini")
	for _, want := range []string{"[Screen]", "window_width=3840", "window_height=2160", "fullscreen=false", "unlock_cursor=false"} {
		if !strings.Contains(main, want) {
			t.Errorf("d2gl_main.ini missing %q:\n%s", want, main)
		}
	}
	if loader := h.read(t, "d2gl_loader.ini"); !strings.Contains(loader, "window_width=1600") {
		t.Errorf("d2gl_loader.ini:\n%s", loader)
	}

	// The boxes are told which profile to use.
	if len(h.started) != 2 || !strings.Contains(strings.Join(h.started[1].Args, " "), "-config loader") {
		t.Errorf("started %+v", h.started)
	}
}

func TestD2GLProfilesLeftAloneWhenNotSplit(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.m.Servers(ctx)

	h.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	h.m.Update(ctx, "slash", false, nil)
	h.m.SetD2GLResolutions("slash", "3840x2160", "")

	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(filepath.Join(h.base, "slash", "d2gl_main.ini")); !os.IsNotExist(err) {
		t.Error("wrote a box profile without split profiles")
	}
}

func TestD2GLWindowed(t *testing.T) {
	dir := t.TempDir()
	if err := clearD2GLWindowed(dir); err != nil {
		t.Fatal(err)
	}
	if files, _ := os.ReadDir(dir); len(files) != 0 {
		t.Errorf("turning Windowed off created %v", files)
	}

	if err := applyD2GLWindowed(dir, true); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"d2gl_main.ini", "d2gl_loader.ini"} {
		if data, _ := os.ReadFile(filepath.Join(dir, rel)); !strings.Contains(string(data), "fullscreen=false") {
			t.Errorf("on: %s = %q", rel, data)
		}
	}
	if err := clearD2GLWindowed(dir); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "d2gl_main.ini")); !strings.Contains(string(data), "fullscreen=true") {
		t.Errorf("off: %q", data)
	}
}

// Play leaves d2gl's own fullscreen choice alone unless Windowed is on.
func TestPlayLeavesD2GLFullscreen(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	if err := h.m.Update(ctx, "slash", true, nil); err != nil {
		t.Fatal(err)
	}
	before := h.read(t, "d2gl.ini")
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if got := h.read(t, "d2gl.ini"); got != before {
		t.Errorf("Play without Windowed changed d2gl.ini: %q", got)
	}

	h.m.SetSetting(ctx, "slash", "windowed", true)
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if got := h.read(t, "d2gl.ini"); !strings.Contains(got, "fullscreen=false") {
		t.Errorf("Windowed on: %q", got)
	}
	h.m.SetSetting(ctx, "slash", "windowed", false)
	if got := h.read(t, "d2gl.ini"); !strings.Contains(got, "fullscreen=true") {
		t.Errorf("Windowed off: %q", got)
	}
}

// A -w the server always passes is for its other renderers: launch drops it
// with d2gl on, so it doesn't count as the player choosing Windowed.
func TestPlayDefaultWindowedLeavesD2GLFullscreen(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.profile["launch"].(map[string]interface{})["defaultFlags"] = []string{"-w"}
	h.list(t)
	h.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	if err := h.m.Update(ctx, "slash", true, nil); err != nil {
		t.Fatal(err)
	}
	before := h.read(t, "d2gl.ini")
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if got := h.read(t, "d2gl.ini"); got != before {
		t.Errorf("Play with -w only in defaultFlags changed d2gl.ini: %q", got)
	}
	if len(h.started) != 1 || contains(h.started[0].Args, "-w") {
		t.Errorf("started %+v, want one box without -w", h.started)
	}

	h.m.SetSetting(ctx, "slash", "windowed", true)
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if got := h.read(t, "d2gl.ini"); !strings.Contains(got, "fullscreen=false") {
		t.Errorf("Windowed on: %q", got)
	}
}
