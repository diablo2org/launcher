package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/diablo2org/launcher/internal/auth"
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
	if err := m.store.SetLogin(id, l); err != nil {
		return Login{}, err
	}
	return loginOf(p, l), nil
}

// LogOut forgets the server's login.
func (m *Manager) LogOut(id string) error {
	return m.store.SetLogin(id, nil)
}

// loginEnv is Play's per-box environment for a server with its own login: a
// fresh single-use ticket for each box, asked for just before it starts.
func (m *Manager) loginEnv(p *spec.Profile, id string) (func(context.Context, int) ([]string, error), error) {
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
	c, err := auth.New(p.Auth, m.client(p.Hosts))
	if err != nil {
		return nil, err
	}

	return func(ctx context.Context, _ int) ([]string, error) {
		ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
		defer cancel()
		g, err := c.Refresh(ctx, l.Refresh)
		if errors.Is(err, auth.ErrLoggedOut) {
			// The service no longer knows this login: drop it, so the
			// launcher asks the player to log in again.
			if err := m.store.SetLogin(id, nil); err != nil {
				return nil, err
			}
			return nil, ErrNotLoggedIn
		}
		if err != nil {
			return nil, err
		}
		if g.Refresh != "" && g.Refresh != l.Refresh {
			l.Refresh = g.Refresh
			if err := m.store.SetLogin(id, l); err != nil {
				return nil, err
			}
		}
		return auth.Env(p.Auth, g), nil
	}, nil
}
