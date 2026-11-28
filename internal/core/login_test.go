package core

import (
	"context"

	"errors"
	"github.com/diablo2org/launcher/internal/store"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
)

// withAuthd turns the harness's server into one with its own login, its
// authd on the same site, and returns the refresh tokens authd accepts.
func withAuthd(t *testing.T, h *harness) map[string]bool {
	t.Helper()
	h.profile["auth"] = map[string]interface{}{
		"type": "authd", "url": h.site.url("/auth"), "realm": "realm.slash.test",
		"tunnel": "wss://relay.slash.test", "channel": "beta", "protocol": 3,
	}
	h.profile["launch"].(map[string]interface{})["setGateways"] = false
	h.profile["hosts"] = []string{h.site.host, "relay.slash.test"}
	h.list(t)

	valid := map[string]bool{}
	tickets := 0
	h.site.mu.Lock()
	defer h.site.mu.Unlock()
	h.site.handlers["/auth/claim"] = func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("nonce") != "opened" {
			http.NotFound(w, r)
			return
		}
		valid["r1"] = true
		io.WriteString(w, `{"account":"dc42","ticket":"t0","refresh":"r1","name":"Sean"}`)
	}
	h.site.handlers["/auth/refresh"] = func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if !valid[string(body)] {
			http.Error(w, `{"error":"no"}`, http.StatusUnauthorized)
			return
		}
		tickets++
		io.WriteString(w, `{"account":"dc42","ticket":"t`+string(rune('0'+tickets))+`","name":"Sean","tunnel":"dc42.1.mac"}`)
	}
	return valid
}

func TestLoginAndPlay(t *testing.T) {
	h := newHarness(t)
	valid := withAuthd(t, h)
	ctx := context.Background()

	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	if l, _ := h.m.LoginStatus(ctx, "slash"); !l.Needed || l.LoggedIn {
		t.Errorf("before login: %+v", l)
	}
	if err := h.m.Play(ctx, "slash"); !errors.Is(err, ErrNotLoggedIn) {
		t.Fatalf("Play before login = %v, want ErrNotLoggedIn", err)
	}

	// The browser opens the service's start page; the claim poll picks the
	// login up. The test's "browser" stands in by rewriting the nonce.
	var opened string
	l, err := h.m.LogIn(ctx, "slash", func(u string) error {
		opened = u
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
	if err != nil || !l.LoggedIn || l.Name != "Sean" {
		t.Fatalf("LogIn = %+v, %v", l, err)
	}
	if !strings.HasPrefix(opened, h.site.url("/auth/start?nonce=")) {
		t.Errorf("opened %q", opened)
	}

	// Two boxes, each with its own fresh ticket in its environment.
	if err := h.m.SetInstances(ctx, "slash", 2, false); err != nil {
		t.Fatal(err)
	}
	h.started = nil
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if len(h.started) != 2 {
		t.Fatalf("started %d boxes", len(h.started))
	}
	for i, want := range []string{"D2UP_TICKET=t1", "D2UP_TICKET=t2"} {
		env := h.started[i].Env
		if !slices.Contains(env, want) || !slices.Contains(env, "D2UP_REALM=realm.slash.test") ||
			!slices.Contains(env, "D2UP_TUNNEL_TOKEN=dc42.1.mac") || !slices.Contains(env, "D2UP_ACCOUNT=dc42") {
			t.Errorf("box %d env = %v", i+1, env)
		}
	}

	// A login the service has revoked is dropped, and Play asks for a new one.
	delete(valid, "r1")
	if err := h.m.Play(ctx, "slash"); !errors.Is(err, ErrNotLoggedIn) {
		t.Errorf("Play after revoke = %v, want ErrNotLoggedIn", err)
	}
	if l, _ := h.m.LoginStatus(ctx, "slash"); l.LoggedIn {
		t.Errorf("still logged in after revoke: %+v", l)
	}
}

func TestLogOut(t *testing.T) {
	h := newHarness(t)
	withAuthd(t, h)
	ctx := context.Background()
	h.store.SetLogin("slash", nil)
	if _, err := h.m.LogIn(ctx, "slash", func(string) error { return errors.New("no browser") }); err == nil {
		t.Error("LogIn without a browser succeeded")
	}
	if err := h.m.LogOut("slash"); err != nil {
		t.Fatal(err)
	}
	if l, _ := h.m.LoginStatus(ctx, "slash"); !l.Needed || l.LoggedIn {
		t.Errorf("after logout: %+v", l)
	}
}

func TestProfileWithAuthMustNotSetGateways(t *testing.T) {
	h := newHarness(t)
	withAuthd(t, h)
	delete(h.profile["launch"].(map[string]interface{}), "setGateways")
	h.list(t)
	servers, _ := h.m.Servers(context.Background())
	if len(servers) != 1 || !strings.Contains(servers[0].Error, "setGateways") {
		t.Errorf("servers = %+v", servers)
	}
}

func mustNonce(t *testing.T, u string) string {
	t.Helper()
	parsed, err := url.Parse(u)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.Query().Get("nonce")
}

func TestLoginBoundToItsService(t *testing.T) {
	h := newHarness(t)
	withAuthd(t, h)
	ctx := context.Background()

	// A login from another service, or saved without one, is never sent to
	// this profile's service: Play asks to log in again and drops it.
	for _, service := range []string{"https://other.example.com", ""} {
		h.store.SetLogin("slash", &store.Login{Account: "dc42", Refresh: "r1", Service: service})
		if l, _ := h.m.LoginStatus(ctx, "slash"); l.LoggedIn {
			t.Errorf("service %q: shown as logged in", service)
		}
		if err := h.m.Play(ctx, "slash"); !errors.Is(err, ErrNotLoggedIn) {
			t.Errorf("service %q: Play = %v, want ErrNotLoggedIn", service, err)
		}
		if l, _ := h.store.Login("slash"); l != nil {
			t.Errorf("service %q: login kept", service)
		}
	}
}
