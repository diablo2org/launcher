package core

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/store"
)

// playOne logs in as the store's saved login would be and starts one box.
func playOne(t *testing.T, h *harness) (addr, secret string) {
	t.Helper()
	ctx := context.Background()
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	saveLogin(h, "dc42", "r1")
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	for _, kv := range h.started[0].Env {
		if v, ok := strings.CutPrefix(kv, "D2UP_LAUNCHER_LINK="); ok {
			addr, secret, _ = strings.Cut(v, "/")
		}
	}
	if !strings.HasPrefix(addr, "127.0.0.1:") || len(secret) != 64 {
		t.Fatal("the box has no launcher link")
	}
	return addr, secret
}

func saveLogin(h *harness, account, refresh string) {
	h.store.SetLogin("slash", &store.Login{Account: account, Refresh: refresh, Service: h.site.url("/auth")})
}

func askLink(t *testing.T, addr, secret string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Error(err)
		return ""
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(10 * time.Second))
	fmt.Fprintf(c, "D2LINK/1 ticket %s\n", secret)
	b, _ := io.ReadAll(c)
	return string(b)
}

func TestLinkGivesAFreshTicket(t *testing.T) {
	h := newHarness(t)
	valid := withAuthd(t, h)
	valid["r1"] = true
	addr, secret := playOne(t, h)

	for _, want := range []string{"t2", "t3"} {
		if got := askLink(t, addr, secret); got != "D2LINK/1 ok dc42 "+want+" dc42.1.mac\n" {
			t.Errorf("got %q, want ticket %s", got, want)
		}
	}

	// The box has exited.
	h.started[0].Exited()
	if got := askLink(t, addr, secret); got != "" {
		t.Errorf("after the box exited: %q", got)
	}
}

func TestLinkLoggedOut(t *testing.T) {
	h := newHarness(t)
	valid := withAuthd(t, h)
	valid["r1"] = true
	addr, secret := playOne(t, h)
	const loggedOut = "D2LINK/1 error loggedout\n"

	if err := h.m.LogOut("slash"); err != nil {
		t.Fatal(err)
	}
	if got := askLink(t, addr, secret); got != loggedOut {
		t.Errorf("after a log out: %q", got)
	}

	// Another account's login is never used for the box.
	saveLogin(h, "dc43", "r1")
	if got := askLink(t, addr, secret); got != loggedOut {
		t.Errorf("another account saved: %q", got)
	}

	// The same saved account, but the service now answers for another.
	saveLogin(h, "dc42", "r1")
	h.site.mu.Lock()
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `{"account":"dc43","ticket":"t9"}`)
	}
	h.site.mu.Unlock()
	if got := askLink(t, addr, secret); got != loggedOut {
		t.Errorf("another account granted: %q", got)
	}

	// A login the service has revoked is dropped, as on Play.
	h.site.mu.Lock()
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "{}", http.StatusUnauthorized)
	}
	h.site.mu.Unlock()
	if got := askLink(t, addr, secret); got != loggedOut {
		t.Errorf("revoked: %q", got)
	}
	if l, _ := h.store.Login("slash"); l != nil {
		t.Error("a revoked login is kept")
	}
}

func TestLinkServiceDown(t *testing.T) {
	h := newHarness(t)
	valid := withAuthd(t, h)
	valid["r1"] = true
	addr, secret := playOne(t, h)

	h.site.mu.Lock()
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	}
	h.site.mu.Unlock()
	if got := askLink(t, addr, secret); got != "D2LINK/1 error failed\n" {
		t.Errorf("got %q", got)
	}
	if l, _ := h.store.Login("slash"); l == nil {
		t.Error("an outage logged the player out")
	}
}

// A service that replaces the refresh token at every refresh, as if each were
// single use: several boxes asking at once each need the one before's.
func TestConcurrentRefreshesRotate(t *testing.T) {
	h := newHarness(t)
	withAuthd(t, h)
	var mu sync.Mutex
	n := 1
	h.site.mu.Lock()
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		if string(body) != fmt.Sprintf("r%d", n) {
			http.Error(w, "{}", http.StatusUnauthorized)
			return
		}
		n++
		fmt.Fprintf(w, `{"account":"dc42","ticket":"t%d","refresh":"r%d"}`, n, n)
	}
	h.site.mu.Unlock()
	addr, secret := playOne(t, h)

	const asks = 5
	seen := make(chan string, asks)
	var wg sync.WaitGroup
	for range asks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			seen <- askLink(t, addr, secret)
		}()
	}
	wg.Wait()
	close(seen)
	got := map[string]bool{}
	for s := range seen {
		if !strings.HasPrefix(s, "D2LINK/1 ok dc42 t") {
			t.Errorf("got %q", s)
		}
		got[s] = true
	}
	if len(got) != asks {
		t.Errorf("%d different tickets, want %d", len(got), asks)
	}
	if l, _ := h.store.Login("slash"); l == nil || l.Refresh != fmt.Sprintf("r%d", asks+2) {
		t.Error("the newest refresh token isn't the one saved")
	}
}

// A log out while a refresh is under way stays a log out.
func TestLogOutDuringRefresh(t *testing.T) {
	h := newHarness(t)
	valid := withAuthd(t, h)
	valid["r1"] = true
	addr, secret := playOne(t, h)

	h.site.mu.Lock()
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, _ *http.Request) {
		h.m.LogOut("slash")
		io.WriteString(w, `{"account":"dc42","ticket":"t9","refresh":"r2"}`)
	}
	h.site.mu.Unlock()
	if got := askLink(t, addr, secret); got != "D2LINK/1 error loggedout\n" {
		t.Errorf("got %q", got)
	}
	if l, _ := h.store.Login("slash"); l != nil {
		t.Error("the refresh undid the log out")
	}
}
