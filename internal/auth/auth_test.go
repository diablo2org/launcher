package auth

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/diablo2org/launcher/internal/fetch"
	"github.com/diablo2org/launcher/internal/spec"
)

func server(t *testing.T, h http.HandlerFunc) (*Client, *spec.Auth) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	a := &spec.Auth{Type: "authd", URL: srv.URL, Realm: "realm.example.com", Tunnel: "wss://relay.example.com", Channel: "beta", Protocol: 3}
	c, err := New(a, fetch.New([]string{"127.0.0.1"}, fetch.WithHTTPClient(srv.Client())))
	if err != nil {
		t.Fatal(err)
	}
	c.Poll = 10 * time.Millisecond
	return c, a
}

func TestWaitPollsUntilClaimed(t *testing.T) {
	var polls atomic.Int32
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/claim" || r.URL.Query().Get("nonce") != "n1" {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		if polls.Add(1) < 3 {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, `{"account":"dc123","ticket":"t1","refresh":"r1","name":"Sean","tunnel":"dc123.9.mac"}`)
	})

	g, err := c.Wait(context.Background(), "n1")
	if err != nil {
		t.Fatal(err)
	}
	if g.Account != "dc123" || g.Ticket != "t1" || g.Refresh != "r1" || g.Name != "Sean" || g.Tunnel != "dc123.9.mac" {
		t.Errorf("grant = %+v", g)
	}
	if polls.Load() != 3 {
		t.Errorf("polled %d times, want 3", polls.Load())
	}
}

func TestWaitTimesOut(t *testing.T) {
	c, _ := server(t, http.NotFound)
	c.Timeout = 50 * time.Millisecond
	if _, err := c.Wait(context.Background(), "n"); !errors.Is(err, ErrTimedOut) {
		t.Errorf("err = %v, want ErrTimedOut", err)
	}
}

func TestRefresh(t *testing.T) {
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case r.Method != http.MethodPost || r.URL.Path != "/refresh":
			http.Error(w, "bad", http.StatusBadRequest)
		case string(body) == "good":
			io.WriteString(w, `{"account":"dc123","ticket":"t2","tunnel":"tok"}`)
		default:
			http.Error(w, `{"error":"no"}`, http.StatusUnauthorized)
		}
	})

	g, err := c.Refresh(context.Background(), "good")
	if err != nil || g.Ticket != "t2" || g.Tunnel != "tok" {
		t.Errorf("refresh = %+v, %v", g, err)
	}
	if _, err := c.Refresh(context.Background(), "stale"); !errors.Is(err, ErrLoggedOut) {
		t.Errorf("stale refresh err = %v, want ErrLoggedOut", err)
	}
}

func TestRefusesOddAccounts(t *testing.T) {
	c, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"account":"dc1\nD2UP_REALM=evil","ticket":"t"}`)
	})
	if _, err := c.Refresh(context.Background(), "x"); err == nil {
		t.Error("an account with a newline was accepted")
	}
}

func TestOnlyProfileHosts(t *testing.T) {
	a := &spec.Auth{Type: "authd", URL: "https://auth.example.com", Realm: "r"}
	c, err := New(a, fetch.New([]string{"files.example.com"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Refresh(context.Background(), "x"); !errors.Is(err, fetch.ErrNotAllowed) {
		t.Errorf("err = %v, want ErrNotAllowed", err)
	}
}

func TestEnv(t *testing.T) {
	a := &spec.Auth{Type: "authd", Realm: "hf-realm.example.com", Tunnel: "wss://relay.example.com", Channel: "beta", Protocol: 3}
	env := Env(a, &Grant{Account: "dc1", Ticket: "t", Name: "Sean", Tunnel: "tok"})
	want := []string{
		"D2UP_HANDOFF=1", "D2UP_REALM=hf-realm.example.com", "D2UP_ACCOUNT=dc1", "D2UP_TICKET=t",
		"D2UP_NAME=Sean", "D2UP_CHANNEL=beta", "D2UP_PROTOCOL=3",
		"D2UP_TUNNEL=wss://relay.example.com", "D2UP_TUNNEL_TOKEN=tok",
	}
	if !slices.Equal(env, want) {
		t.Errorf("env =\n%s\nwant\n%s", strings.Join(env, "\n"), strings.Join(want, "\n"))
	}

	// No tunnel token in the grant: connect directly rather than half a tunnel.
	for _, kv := range Env(a, &Grant{Account: "dc1", Ticket: "t"}) {
		if strings.HasPrefix(kv, "D2UP_TUNNEL") {
			t.Errorf("tunnel without a token: %s", kv)
		}
	}
}
