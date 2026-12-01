package core

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	gosync "sync"
	"time"

	"github.com/diablo2org/launcher/internal/auth"
	"github.com/diablo2org/launcher/internal/gamelink"
	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/store"
)

// ErrNotLoggedIn is Play on a server with its own login before the player
// has logged in.
var ErrNotLoggedIn = errors.New("log in first")

// Login is a server's login as the player sees it.
type Login struct {
	// Needed is set for a server with its own login service.
	Needed bool `json:"needed"`
	// LoggedIn is set once the player has logged in.
	LoggedIn bool `json:"loggedIn"`
	// Name is who the player is logged in as: their Discord name, or the
	// realm account when the service gave no name.
	Name string `json:"name"`
}

// refreshTimeout bounds each ticket request, body included, even when the
// caller's context has no deadline.
const refreshTimeout = 30 * time.Second

// sameService reports whether l was issued by the profile's login service.
// A login saved without one is not trusted with another service.
func sameService(p *spec.Profile, l *store.Login) bool {
	return l != nil && p.Auth != nil && l.Service != "" && l.Service == p.Auth.URL
}

func loginOf(p *spec.Profile, l *store.Login) Login {
	out := Login{Needed: p.Auth != nil}
	if out.Needed && sameService(p, l) {
		out.LoggedIn = true
		out.Name = l.Name
		if out.Name == "" {
			out.Name = l.Account
		}
	}
	return out
}

// LoginStatus is the server's login.
func (m *Manager) LoginStatus(ctx context.Context, id string) (Login, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return Login{}, err
	}
	l, err := m.store.Login(id)
	if err != nil {
		return Login{}, err
	}
	return loginOf(p, l), nil
}

// LogIn opens the server's login page in the player's browser with open and
// waits for them to finish there.
func (m *Manager) LogIn(ctx context.Context, id string, open func(url string) error) (Login, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return Login{}, err
	}
	c, err := auth.New(p.Auth, m.client(p.Hosts))
	if err != nil {
		return Login{}, err
	}

	nonce, err := auth.NewNonce()
	if err != nil {
		return Login{}, err
	}
	if err := open(c.StartURL(nonce)); err != nil {
		return Login{}, fmt.Errorf("opening the login page: %w", err)
	}

	g, err := c.Wait(ctx, nonce)
	if err != nil {
		return Login{}, err
	}
	if g.Refresh == "" {
		return Login{}, errors.New("the login service gave no refresh token, so the login can't be kept")
	}

	l := &store.Login{Account: g.Account, Name: g.Name, Refresh: g.Refresh, Service: p.Auth.URL}
	m.logins.save.Lock()
	defer m.logins.save.Unlock()
	if err := m.store.SetLogin(id, l); err != nil {
		return Login{}, err
	}
	return loginOf(p, l), nil
}

// LogOut forgets the server's login.
func (m *Manager) LogOut(id string) error {
	m.logins.save.Lock()
	defer m.logins.save.Unlock()
	return m.store.SetLogin(id, nil)
}

// logins is the manager's state for saved logins.
type logins struct {
	// save makes reading a saved login and replacing it one step, so a
	// refresh that ends after a log out or a new login doesn't undo it.
	save gosync.Mutex

	mu gosync.Mutex
	// gates let one refresh of a server's login run at a time: a refresh may
	// replace the refresh token the next one needs.
	gates map[string]chan struct{}
	// link answers the running games; nil until a box needs it.
	link *gamelink.Server
}

// gate takes the server's turn to refresh its login, and returns the func
// that gives it up.
func (l *logins) gate(ctx context.Context, id string) (func(), error) {
	l.mu.Lock()
	if l.gates == nil {
		l.gates = map[string]chan struct{}{}
	}
	g, ok := l.gates[id]
	if !ok {
		g = make(chan struct{}, 1)
		l.gates[id] = g
	}
	l.mu.Unlock()

	select {
	case g <- struct{}{}:
		return func() { <-g }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// gameLink is the server the running games ask for a fresh login, started
// when the first box needs it and up until the launcher closes.
func (l *logins) gameLink() (*gamelink.Server, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.link == nil {
		s, err := gamelink.Listen()
		if err != nil {
			return nil, err
		}
		l.link = s
	}
	return l.link, nil
}

// currentLogin is the server's saved login, or ErrNotLoggedIn.
func (m *Manager) currentLogin(p *spec.Profile, id string) (*store.Login, error) {
	m.logins.save.Lock()
	defer m.logins.save.Unlock()

	l, err := m.store.Login(id)
	if err != nil {
		return nil, err
	}
	if l == nil {
		return nil, ErrNotLoggedIn
	}
	if !sameService(p, l) {
		// The profile now names another login service: never send it this
		// one's refresh token.
		if err := m.store.SetLogin(id, nil); err != nil {
			return nil, err
		}
		return nil, ErrNotLoggedIn
	}
	return l, nil
}

// replaceLogin saves next (nil for none) if the server's saved login is still
// old, and reports whether it was.
func (m *Manager) replaceLogin(id string, old, next *store.Login) (bool, error) {
	m.logins.save.Lock()
	defer m.logins.save.Unlock()

	now, err := m.store.Login(id)
	if err != nil {
		return false, err
	}
	if now == nil || *now != *old {
		return false, nil
	}
	if next != nil && *next == *old {
		return true, nil
	}
	return true, m.store.SetLogin(id, next)
}

// freshLogin trades the server's saved login for a fresh ticket. account,
// when set, is the account the login must be saved for, otherwise it's
// ErrNotLoggedIn. It also returns the login's saved account.
func (m *Manager) freshLogin(ctx context.Context, p *spec.Profile, id, account string) (*auth.Grant, string, error) {
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	done, err := m.logins.gate(ctx, id)
	if err != nil {
		return nil, "", err
	}
	defer done()

	l, err := m.currentLogin(p, id)
	if err != nil {
		return nil, "", err
	}
	if account != "" && l.Account != account {
		return nil, "", ErrNotLoggedIn
	}
	c, err := auth.New(p.Auth, m.client(p.Hosts))
	if err != nil {
		return nil, "", err
	}

	g, err := c.Refresh(ctx, l.Refresh)
	if errors.Is(err, auth.ErrLoggedOut) {
		// The service no longer knows this login: drop it, so the launcher
		// asks the player to log in again.
		if _, err := m.replaceLogin(id, l, nil); err != nil {
			return nil, "", err
		}
		return nil, "", ErrNotLoggedIn
	}
	if err != nil {
		return nil, "", err
	}

	next := *l
	if g.Refresh != "" {
		next.Refresh = g.Refresh
	}
	same, err := m.replaceLogin(id, l, &next)
	if err != nil {
		return nil, "", err
	}
	if !same {
		// Logged out, or logged in anew, meanwhile.
		return nil, "", ErrNotLoggedIn
	}
	return g, l.Account, nil
}

// loginEnv is Play's per-box environment for a server with its own login: a
// fresh single-use ticket for each box, asked for just before it starts, and
// where the game can ask for another while it runs.
func (m *Manager) loginEnv(p *spec.Profile, id string) (func(context.Context, int) ([]string, func(), error), error) {
	if _, err := m.currentLogin(p, id); err != nil {
		return nil, err
	}

	return func(ctx context.Context, _ int) ([]string, func(), error) {
		g, saved, err := m.freshLogin(ctx, p, id, "")
		if err != nil {
			return nil, nil, err
		}
		env := auth.Env(p.Auth, g)

		// Without the link the box still plays, with the ticket it starts
		// with, so a failure is no reason not to start it.
		link, err := m.logins.gameLink()
		if err != nil {
			slog.Warn("game link: not listening, so the game can't ask for a fresh login", "err", err)
			return env, nil, nil
		}
		value, drop, err := link.Add(m.linkSource(p, id, saved, g.Account))
		if err != nil {
			slog.Warn("game link: no secret for the box", "err", err)
			return env, nil, nil
		}
		return append(env, gamelink.Var+"="+value), drop, nil
	}, nil
}

// linkSource gets fresh logins for a box started on server id with the login
// saved for account saved, as the realm's account.
func (m *Manager) linkSource(p *spec.Profile, id, saved, account string) gamelink.Source {
	return func(ctx context.Context) (gamelink.Grant, error) {
		g, _, err := m.freshLogin(ctx, p, id, saved)
		if errors.Is(err, ErrNotLoggedIn) {
			return gamelink.Grant{}, gamelink.ErrLoggedOut
		}
		if err != nil {
			return gamelink.Grant{}, err
		}
		if g.Account != account {
			return gamelink.Grant{}, gamelink.ErrLoggedOut
		}
		out := gamelink.Grant{Account: g.Account, Ticket: g.Ticket}
		if p.Auth.Tunnel != "" {
			out.Tunnel = g.Tunnel
		}
		return out, nil
	}
}
