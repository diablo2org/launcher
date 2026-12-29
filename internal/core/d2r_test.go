package core

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/diablo2org/launcher/internal/d2r"
	"github.com/diablo2org/launcher/internal/launch"
	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/wine"
)

// withD2R adds a D2R client server for the harness's server, which is its
// mod server, with the same login service, and pretends D2R clients run
// here.
// It returns the player's fake D2R install.
func withD2R(t *testing.T, h *harness) string {
	t.Helper()
	withAuthd(t, h)

	supported, detect, find := d2rSupported, detectD2R, findD2RPrefix
	d2rSupported = func() bool { return true }
	detectD2R = func() string { return "" }
	findD2RPrefix = func(string) string { return "" }
	t.Cleanup(func() { d2rSupported, detectD2R, findD2RPrefix = supported, detect, find })

	s := h.site
	s.json("/d2r.json", spec.Manifest{Schema: 1, Server: "slash-d2r", Version: "1", Files: []spec.File{
		s.file("d2r", "d2r-client.exe", "client"),
		s.file("d2r", "d2r-realm.manifest", "revision 1\n"),
	}})
	client := s.url("/d2r.json")
	profile := map[string]interface{}{
		"schema": 1, "id": "slash-d2r", "name": "Slash D2R", "version": 1,
		"hosts":    h.profile["hosts"],
		"game":     map[string]interface{}{"version": "1.14d", "baseArchives": "parent"},
		"gateways": h.profile["gateways"],
		"channels": []interface{}{map[string]interface{}{"id": "beta", "name": "Beta", "manifest": client}},
		"launch":   map[string]interface{}{"exe": "d2r-client.exe", "setGateways": false},
		"auth":     h.profile["auth"],
		"d2r":      map[string]interface{}{"modServer": "slash", "modArchive": "data/slash.mpq"},
	}
	data, err := json.Marshal(profile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.listing, "slash-d2r.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}

	game := filepath.Join(t.TempDir(), "Diablo II Resurrected")
	os.MkdirAll(filepath.Join(game, "Data"), 0o755)
	os.WriteFile(filepath.Join(game, d2r.Exe), []byte("d2r"), 0o644)
	os.WriteFile(filepath.Join(game, ".build.info"), []byte("build"), 0o644)
	return game
}

// logIn logs the player in to server id through the harness's authd.
func logIn(t *testing.T, h *harness, id string) {
	t.Helper()
	_, err := h.m.LogIn(context.Background(), id, func(u string) error {
		h.site.mu.Lock()
		claim := h.site.handlers["/auth/claim"]
		h.site.handlers["/auth/claim"] = func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("nonce") == mustNonce(t, u) {
				q.Set("nonce", "opened")
				r.URL.RawQuery = q.Encode()
			}
			claim(w, r)
		}
		h.site.mu.Unlock()
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestD2RPlay(t *testing.T) {
	h := newHarness(t)
	game := withD2R(t, h)
	ctx := context.Background()

	if err := h.m.Update(ctx, "slash-d2r", false, nil); err != nil {
		t.Fatal(err)
	}
	// Nothing of the base game is linked into the client's folder.
	if _, err := os.Stat(filepath.Join(h.base, "slash-d2r", "d2data.mpq")); err == nil {
		t.Error("base archives linked into the D2R server's folder")
	}

	// No D2R folder yet: Settings fixes it.
	st := h.m.Status(ctx, "slash-d2r")
	if !st.Installed || !st.UpToDate || st.Fix != FixD2RFolder || !strings.Contains(st.Blocked, "Diablo II: Resurrected folder") {
		t.Fatalf("status without D2R = %+v", st)
	}
	if err := h.m.Play(ctx, "slash-d2r"); err == nil || !strings.Contains(err.Error(), "Diablo II: Resurrected folder") {
		t.Fatalf("Play without D2R = %v", err)
	}

	servers, err := h.m.Servers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if f := h.m.D2RFolder(servers); !f.Needed || !f.Supported || f.Error == "" {
		t.Errorf("folder = %+v", f)
	}
	if err := h.m.SetD2RPath(filepath.Join(game, "Data")); err == nil {
		t.Error("a folder without D2R.exe accepted")
	}
	if err := h.m.SetD2RPath(game); err != nil {
		t.Fatal(err)
	}
	if f := h.m.D2RFolder(servers); f.Path != game || f.Error != "" {
		t.Errorf("folder = %+v", f)
	}

	// The mod server isn't installed: install it first.
	st = h.m.Status(ctx, "slash-d2r")
	if st.Fix != FixServer || st.Needs != "slash" || !strings.Contains(st.Blocked, "Install Slash too") {
		t.Fatalf("status without the mod = %+v", st)
	}
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(h.base, "slash", "data", "slash.mpq")
	os.MkdirAll(filepath.Dir(mod), 0o755)
	os.WriteFile(mod, []byte("mpq"), 0o644)
	if st := h.m.Status(ctx, "slash-d2r"); st.Blocked != "" || st.Fix != "" {
		t.Fatalf("ready status = %+v", st)
	}

	// The login is the mod server's: logging in on either shows on both.
	if err := h.m.Play(ctx, "slash-d2r"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("Play before login = %v", err)
	}
	logIn(t, h, "slash-d2r")
	for _, id := range []string{"slash", "slash-d2r"} {
		if l, _ := h.m.LoginStatus(ctx, id); !l.LoggedIn || l.Name != "Sean" {
			t.Errorf("%s login = %+v", id, l)
		}
	}

	h.started = nil
	if err := h.m.Play(ctx, "slash-d2r"); err != nil {
		t.Fatal(err)
	}
	if len(h.started) != 1 {
		t.Fatalf("started %d boxes", len(h.started))
	}
	b := h.started[0]
	dir := filepath.Join(h.base, "slash-d2r")
	if b.Exe != filepath.Join(dir, "d2r-client.exe") || b.Dir != dir || b.Output != filepath.Join(dir, D2RLog) {
		t.Errorf("box = %+v", b)
	}
	if want := []string{"realm", "--server", "realm.slash.test", "--ticket-stdin"}; !slices.Equal(b.Args, want) {
		t.Errorf("args = %q", b.Args)
	}
	if b.Stdin != "dc42\nt1\n" {
		t.Errorf("stdin = %q", b.Stdin)
	}
	for _, want := range []string{
		"D2R_GAME=" + game,
		"D2R_MOD_MPQ=" + mod,
		"D2R_CLASSIC_DIR=" + filepath.Join(h.base, "slash"),
		"D2R_TUNNEL_URL=wss://relay.slash.test",
		"D2R_TUNNEL_TOKEN=dc42.1.mac",
	} {
		if !slices.Contains(b.Env, want) {
			t.Errorf("env %q lacks %s", b.Env, want)
		}
	}
	for _, kv := range b.Env {
		if strings.HasPrefix(kv, "D2UP_") || strings.Contains(kv, "t1") {
			t.Errorf("env has %s", kv)
		}
	}

	// The Game.exe server still plays, with its own ticket, beside it.
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if len(h.started) != 1 || !slices.Contains(h.started[0].Env, "D2UP_TICKET=t2") {
		t.Errorf("Game.exe boxes = %+v", h.started)
	}

	// Under Wine (Linux): the client plays in the prefix Battle.net runs
	// D2R in, with its paths on Wine's drive Z:.
	h.m.SetWine(&wine.Host{Setup: wine.Setup{Manager: wine.Manager{Dir: t.TempDir()}}})
	h.m.launcher = launch.NewWithPaths(&fakeRegistry{values: map[string]string{}}, func(b launch.Box) error {
		h.started = append(h.started, b)
		return nil
	}, wine.Paths())
	h.started = nil
	prefix := ""
	findD2RPrefix = func(string) string { return prefix }

	// None found: Settings fixes it.
	if st := h.m.Status(ctx, "slash-d2r"); st.Fix != FixD2RFolder || st.Blocked != d2r.ErrNoPrefix.Error() {
		t.Errorf("status without a prefix = %+v", st)
	}
	// One where Battle.net never started D2R: the client would refuse.
	prefix = fakePrefix(t, filepath.Join(t.TempDir(), "wine"), false)
	if st := h.m.Status(ctx, "slash-d2r"); st.Fix != FixD2RFolder || !strings.Contains(st.Blocked, "Battle.net hasn't started") {
		t.Errorf("status with an unlaunched prefix = %+v", st)
	}
	if err := h.m.Play(ctx, "slash-d2r"); err == nil || len(h.started) != 0 {
		t.Errorf("Play in an unlaunched prefix = %v, started %d", err, len(h.started))
	}
	// A plain Wine prefix runs with the launcher's Wine: not before it's set
	// up.
	fakePrefix(t, prefix, true)
	if st := h.m.Status(ctx, "slash-d2r"); st.Blocked != "" {
		t.Errorf("status in a launched prefix = %+v", st)
	}
	if err := h.m.Play(ctx, "slash-d2r"); !errors.Is(err, ErrWineNotReady) || len(h.started) != 0 {
		t.Errorf("Play before Wine is set up = %v, started %d", err, len(h.started))
	}
	// A Proton prefix runs with its own Proton's Wine, which needs nothing
	// set up.
	compat := filepath.Join(t.TempDir(), "compatdata")
	prefix = fakePrefix(t, filepath.Join(compat, "pfx"), true)
	fakeProton(t, compat)
	if err := h.m.Play(ctx, "slash-d2r"); err != nil {
		t.Fatal(err)
	}
	if len(h.started) != 1 {
		t.Fatalf("started %d boxes under Wine", len(h.started))
	}
	b = h.started[0]
	for _, want := range []string{
		"D2R_GAME=" + wine.WinPath(game),
		"D2R_MOD_MPQ=" + wine.WinPath(mod),
		"D2R_CLASSIC_DIR=" + wine.WinPath(filepath.Join(h.base, "slash")),
	} {
		if !slices.Contains(b.Env, want) {
			t.Errorf("env under Wine %q lacks %s", b.Env, want)
		}
	}
	if b.Exe != filepath.Join(dir, "d2r-client.exe") || b.Output != filepath.Join(dir, D2RLog) || !b.Resurrected || b.Prefix != prefix {
		t.Errorf("box under Wine = %+v", b)
	}

	// The player's choice wins over the one found: Proton's compatdata
	// folder means its pfx.
	chosen := fakePrefix(t, filepath.Join(t.TempDir(), "compat", "pfx"), true)
	if err := h.m.SetD2RPrefix(t.TempDir()); err == nil {
		t.Error("a folder that isn't a prefix chosen")
	}
	if err := h.m.SetD2RPrefix(filepath.Dir(chosen)); err != nil {
		t.Fatal(err)
	}
	if f := h.m.D2RFolder(servers); !f.PrefixNeeded || f.Prefix != chosen || !f.PrefixChosen || f.PrefixError != "" {
		t.Errorf("folder with a chosen prefix = %+v", f)
	}
	if err := h.m.SetD2RPrefix(""); err != nil {
		t.Fatal(err)
	}
	if f := h.m.D2RFolder(servers); f.Prefix != prefix || f.PrefixChosen {
		t.Errorf("folder found again = %+v", f)
	}
	h.m.SetWine(nil)

	// Logging out of either logs out of both.
	if err := h.m.LogOut("slash-d2r"); err != nil {
		t.Fatal(err)
	}
	if l, _ := h.m.LoginStatus(ctx, "slash"); l.LoggedIn {
		t.Errorf("slash still logged in: %+v", l)
	}
}

// On macOS a D2R server is shown but can't be played.
func TestD2RUnsupported(t *testing.T) {
	h := newHarness(t)
	withD2R(t, h)
	d2rSupported = func() bool { return false }
	ctx := context.Background()

	if err := h.m.Update(ctx, "slash-d2r", false, nil); err != nil {
		t.Fatal(err)
	}
	if st := h.m.Status(ctx, "slash-d2r"); st.Blocked != "Slash using Resurrected can't be played on macOS" || st.Fix != "" {
		t.Errorf("status = %+v", st)
	}
	if err := h.m.Play(ctx, "slash-d2r"); !errors.Is(err, d2r.ErrUnsupported) {
		t.Errorf("Play = %v", err)
	}
	servers, _ := h.m.Servers(ctx)
	if f := h.m.D2RFolder(servers); !f.Needed || f.Supported || f.Error != "" {
		t.Errorf("folder = %+v", f)
	}
}

// The D2R folder is found where Battle.net put it, only when a server needs
// it and the player hasn't chosen one.
func TestDetectD2R(t *testing.T) {
	h := newHarness(t)
	game := withD2R(t, h)
	detectD2R = func() string { return game }

	h.m.DetectD2R(nil)
	if p := h.m.D2RPath(); p != "" {
		t.Errorf("found with no D2R server: %q", p)
	}
	servers, err := h.m.Servers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	h.m.DetectD2R(servers)
	if p := h.m.D2RPath(); p != game {
		t.Errorf("found %q, want %q", p, game)
	}

	detectD2R = func() string { return "elsewhere" }
	h.m.DetectD2R(servers)
	if p := h.m.D2RPath(); p != game {
		t.Errorf("a chosen folder was replaced by %q", p)
	}
}

// fakePrefix makes a Wine prefix, with Battle.net's record of starting D2R
// when launched is set.
func fakePrefix(t *testing.T, dir string, launched bool) string {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "drive_c"), 0o755)
	user := "WINE REGISTRY Version 2\n"
	if launched {
		user += "[Software\\\\Blizzard Entertainment\\\\Battle.net\\\\Launch Options\\\\OSI] 1795099537\n"
	}
	os.WriteFile(filepath.Join(dir, "user.reg"), []byte(user), 0o644)
	os.WriteFile(filepath.Join(dir, "system.reg"), []byte("WINE REGISTRY Version 2\n"), 0o644)
	return dir
}

// fakeProton makes compat a Proton prefix's compatdata, made by a Proton
// whose wine is there.
func fakeProton(t *testing.T, compat string) {
	t.Helper()
	files := filepath.Join(t.TempDir(), "Proton", "files")
	os.MkdirAll(filepath.Join(files, "bin"), 0o755)
	os.WriteFile(filepath.Join(files, "bin", "wine"), []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(compat, "config_info"), []byte("11.0-100\n"+files+"/share/fonts/\n"), 0o644)
}
