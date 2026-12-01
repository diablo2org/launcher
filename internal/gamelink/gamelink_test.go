package gamelink

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func start(t *testing.T) *Server {
	t.Helper()
	s, err := listen(300*time.Millisecond, 300*time.Millisecond, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func granting(g Grant) Source {
	return func(context.Context) (Grant, error) { return g, nil }
}

func add(t *testing.T, s *Server, src Source) (addr, secret string, drop func()) {
	t.Helper()
	v, drop, err := s.Add(src)
	if err != nil {
		t.Fatal(err)
	}
	addr, secret, ok := strings.Cut(v, "/")
	if !ok || len(secret) != 64 || !strings.HasPrefix(addr, "127.0.0.1:") {
		t.Fatalf("value has the wrong form (%d bytes)", len(v))
	}
	return addr, secret, drop
}

// talk sends raw and returns everything answered.
func talk(t *testing.T, addr, raw string) string {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Error(err)
		return ""
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(c, raw)
	var b bytes.Buffer
	io.Copy(&b, c)
	return b.String()
}

func ask(secret string) string { return "D2LINK/1 ticket " + secret + "\n" }

func TestGood(t *testing.T) {
	s := start(t)
	addr, secret, _ := add(t, s, granting(Grant{Account: "dc42", Ticket: "t1", Tunnel: "dc42.1.mac"}))
	if got := talk(t, addr, ask(secret)); got != "D2LINK/1 ok dc42 t1 dc42.1.mac\n" {
		t.Errorf("got %q", got)
	}
	addr, secret, _ = add(t, s, granting(Grant{Account: "dc42", Ticket: "t2"}))
	if got := talk(t, addr, ask(secret)); got != "D2LINK/1 ok dc42 t2 -\n" {
		t.Errorf("without a tunnel: %q", got)
	}
}

func TestEachBoxHasItsOwn(t *testing.T) {
	s := start(t)
	addr, one, drop := add(t, s, granting(Grant{Account: "dc1", Ticket: "a"}))
	_, two, _ := add(t, s, granting(Grant{Account: "dc2", Ticket: "b"}))
	if one == two {
		t.Fatal("two boxes share a secret")
	}
	if got := talk(t, addr, ask(two)); got != "D2LINK/1 ok dc2 b -\n" {
		t.Errorf("box 2: %q", got)
	}
	drop()
	drop()
	if got := talk(t, addr, ask(one)); got != "" {
		t.Errorf("a box that has exited: %q", got)
	}
	if got := talk(t, addr, ask(two)); got != "D2LINK/1 ok dc2 b -\n" {
		t.Errorf("box 2 after box 1 exited: %q", got)
	}
}

func TestSaysNothing(t *testing.T) {
	s := start(t)
	var asked atomic.Int32
	addr, secret, _ := add(t, s, func(context.Context) (Grant, error) {
		asked.Add(1)
		return Grant{Account: "a", Ticket: "t"}, nil
	})
	wrong := strings.Repeat("0", 64)
	for name, raw := range map[string]string{
		"wrong secret":       ask(wrong),
		"upper case secret":  ask(strings.Repeat("Z", 64)),
		"another version":    "D2LINK/2 ticket " + secret + "\n",
		"another request":    "D2LINK/1 refrsh " + secret + "\n",
		"no newline":         "D2LINK/1 ticket " + secret + " ",
		"CR LF":              "D2LINK/1 ticket " + secret + "\r\n",
		"garbage":            strings.Repeat("\x00\xff", 400),
		"oversize":           strings.Repeat("D", 1<<20),
		"a browser":          "GET /" + secret + " HTTP/1.1\r\nHost: 127.0.0.1\r\nOrigin: https://evil.example\r\n\r\n",
		"a smuggling POST":   "POST / HTTP/1.1\r\nHost: x\r\n\r\n" + ask(secret),
		"a leading newline":  "\n" + ask(secret),
		"a short line":       "D2LINK/1 ticket\n",
		"nothing at all":     "",
		"a truncated secret": "D2LINK/1 ticket " + secret[:63] + "\n",
	} {
		if got := talk(t, addr, raw); got != "" {
			t.Errorf("%s was answered %q", name, got)
		}
	}
	if asked.Load() != 0 {
		t.Errorf("the source was asked %d times", asked.Load())
	}
}

func TestSilentConnectionIsClosed(t *testing.T) {
	s := start(t)
	addr, _, _ := add(t, s, granting(Grant{}))
	began := time.Now()
	if got := talk(t, addr, "D2LINK"); got != "" {
		t.Errorf("answered %q", got)
	}
	if d := time.Since(began); d > 3*time.Second {
		t.Errorf("held for %v", d)
	}
}

func TestErrors(t *testing.T) {
	s := start(t)
	for name, c := range map[string]struct {
		src  Source
		want string
	}{
		"logged out": {func(context.Context) (Grant, error) { return Grant{}, ErrLoggedOut }, "D2LINK/1 error loggedout\n"},
		"offline":    {func(context.Context) (Grant, error) { return Grant{}, errors.New("no route") }, "D2LINK/1 error failed\n"},
		"slow": {func(ctx context.Context) (Grant, error) {
			<-ctx.Done()
			return Grant{}, ctx.Err()
		}, "D2LINK/1 error failed\n"},
		"a ticket with a space": {granting(Grant{Account: "a", Ticket: "t t"}), "D2LINK/1 error failed\n"},
		"a ticket too long":     {granting(Grant{Account: "a", Ticket: strings.Repeat("t", 65)}), "D2LINK/1 error failed\n"},
		"a newline":             {granting(Grant{Account: "a\nb", Ticket: "t"}), "D2LINK/1 error failed\n"},
		"a bad tunnel token":    {granting(Grant{Account: "a", Ticket: "t", Tunnel: "x y"}), "D2LINK/1 ok a t -\n"},
	} {
		addr, secret, _ := add(t, s, c.src)
		if got := talk(t, addr, ask(secret)); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestDroppedWhileAsking(t *testing.T) {
	s := start(t)
	var drop func()
	addr, secret, drop := add(t, s, func(context.Context) (Grant, error) {
		drop()
		return Grant{Account: "a", Ticket: "t"}, nil
	})
	if got := talk(t, addr, ask(secret)); got != "D2LINK/1 error failed\n" {
		t.Errorf("got %q", got)
	}
}

func TestRate(t *testing.T) {
	s := start(t)
	addr, secret, _ := add(t, s, granting(Grant{Account: "a", Ticket: "t"}))
	_, other, _ := add(t, s, granting(Grant{Account: "b", Ticket: "t"}))
	for i := range maxAsks {
		if got := talk(t, addr, ask(secret)); !strings.Contains(got, " ok ") {
			t.Fatalf("request %d: %q", i+1, got)
		}
	}
	if got := talk(t, addr, ask(secret)); got != "D2LINK/1 error failed\n" {
		t.Errorf("over the rate: %q", got)
	}
	if got := talk(t, addr, ask(other)); !strings.Contains(got, " ok ") {
		t.Errorf("another box: %q", got)
	}

	b := &box{}
	now := time.Now()
	for range maxAsks {
		s.allow(b, now)
	}
	if s.allow(b, now.Add(askWindow-time.Second)) || !s.allow(b, now.Add(askWindow)) {
		t.Error("the rate doesn't recover after its window")
	}
}

func TestConcurrent(t *testing.T) {
	s := start(t)
	release := make(chan struct{})
	var in, most atomic.Int32
	src := func(context.Context) (Grant, error) {
		n := in.Add(1)
		for {
			m := most.Load()
			if n <= m || most.CompareAndSwap(m, n) {
				break
			}
		}
		<-release
		in.Add(-1)
		return Grant{Account: "a", Ticket: "t"}, nil
	}

	const asks = 3 * maxConns
	var ok, refused atomic.Int32
	var wg sync.WaitGroup
	for range asks {
		addr, secret, _ := add(t, s, src)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if strings.Contains(talk(t, addr, ask(secret)), " ok ") {
				ok.Add(1)
			} else {
				refused.Add(1)
			}
		}()
	}
	for deadline := time.Now().Add(3 * time.Second); refused.Load() < asks-maxConns && time.Now().Before(deadline); {
		time.Sleep(5 * time.Millisecond)
	}
	close(release)
	wg.Wait()
	if ok.Load() != maxConns || most.Load() > maxConns {
		t.Errorf("%d answered, %d at once, want %d", ok.Load(), most.Load(), maxConns)
	}
}
