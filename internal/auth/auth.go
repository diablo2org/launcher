// Package auth logs players in to servers whose realm issues single-use
// tickets: jaenster's d2up realm stack and its login service, authd.
//
// The player logs in once, through Discord in their browser. authd gives back
// a refresh token, which the launcher keeps. Before every box the launcher
// trades it for a fresh ticket (the account's password for one logon, valid a
// few minutes) and, with a relay, a tunnel token, and hands them to the game
// in its environment. A ticket is never cached or reused.
package auth

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/diablo2org/launcher/internal/fetch"
	"github.com/diablo2org/launcher/internal/spec"
)

// Grant is what authd answers to a login or a refresh.
type Grant struct {
	Account string `json:"account"`
	Ticket  string `json:"ticket"`
	// Refresh is only in the answer to a new login.
	Refresh string `json:"refresh,omitempty"`
	Name    string `json:"name,omitempty"`
	// Tunnel is the relay token, when the server runs one.
	Tunnel string `json:"tunnel,omitempty"`
}

// ErrLoggedOut is a refresh token authd no longer accepts: the player has to
// log in again.
var ErrLoggedOut = errors.New("logged out: log in again")

// ErrTimedOut is a login the player didn't finish in the browser in time.
var ErrTimedOut = errors.New("the login wasn't finished in time")

// Client talks to one server's authd.
type Client struct {
	base  string
	fetch *fetch.Client
	// Poll is the wait between /claim polls.
	Poll time.Duration
	// Timeout is how long a login may take in the browser.
	Timeout time.Duration
}

// New returns a client for the profile's login service, fetching through f,
// which must allow the profile's hosts.
func New(a *spec.Auth, f *fetch.Client) (*Client, error) {
	if a == nil || a.Type != "authd" {
		return nil, errors.New("this server has no login service the launcher knows")
	}
	return &Client{
		base:    strings.TrimRight(a.URL, "/"),
		fetch:   f,
		Poll:    2 * time.Second,
		Timeout: 5 * time.Minute,
	}, nil
}

// NewNonce is a login's one-time id, which ties the browser to the poll.
func NewNonce() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// StartURL is the page the player's browser opens to log in.
func (c *Client) StartURL(nonce string) string {
	return c.base + "/start?nonce=" + url.QueryEscape(nonce)
}

// Claim asks once whether the login behind nonce has finished. It answers
// nil, nil while the player is still in the browser.
func (c *Client) Claim(ctx context.Context, nonce string) (*Grant, error) {
	data, err := c.fetch.Document(ctx, c.base+"/claim?nonce="+url.QueryEscape(nonce))
	if err != nil {
		var se *fetch.StatusError
		if errors.As(err, &se) && se.Code == http.StatusNotFound {
			return nil, nil
		}
		return nil, err
	}
	return parse(data)
}

// Wait polls Claim until the login finishes, the timeout passes or ctx ends.
func (c *Client) Wait(ctx context.Context, nonce string) (*Grant, error) {
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()

	t := time.NewTicker(c.Poll)
	defer t.Stop()
	for {
		g, err := c.Claim(ctx, nonce)
		if g != nil || (err != nil && ctx.Err() == nil) {
			return g, err
		}
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return nil, ErrTimedOut
			}
			return nil, ctx.Err()
		case <-t.C:
		}
	}
}

// Refresh trades the refresh token for a fresh ticket.
func (c *Client) Refresh(ctx context.Context, refresh string) (*Grant, error) {
	data, err := c.fetch.Post(ctx, c.base+"/refresh", "text/plain", []byte(refresh))
	if err != nil {
		var se *fetch.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			return nil, ErrLoggedOut
		}
		return nil, err
	}
	return parse(data)
}

// DownloadToken trades the refresh token for a download token, the short-lived
// bearer token authd's download, crash and performance log routes take. Unlike Refresh it
// leaves the refresh token as it is.
func (c *Client) DownloadToken(ctx context.Context, refresh string) (string, error) {
	data, err := c.fetch.Post(ctx, c.base+"/download-token", "text/plain", []byte(refresh))
	if err != nil {
		var se *fetch.StatusError
		if errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			return "", ErrLoggedOut
		}
		return "", err
	}
	var answer struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return "", fmt.Errorf("the login service's answer: %w", err)
	}
	if answer.Token == "" {
		return "", errors.New("the login service answered without a download token")
	}
	return answer.Token, nil
}

// CrashAnswer is authd's answer to a crash report.
type CrashAnswer struct {
	ID string `json:"id"`
	// Status is "stored", or "duplicate" for a report it already has.
	Status string `json:"status"`
}

// MaxCrashBytes is the largest crash report authd takes.
const MaxCrashBytes = 1 << 20

// SendCrash posts a crash report, a JSON body of at most MaxCrashBytes, with
// a download token. A refusal is a *fetch.StatusError, so the caller can
// tell a 429 from the rest.
func (c *Client) SendCrash(ctx context.Context, token string, body []byte) (*CrashAnswer, error) {
	if len(body) > MaxCrashBytes {
		return nil, errors.New("the crash report is larger than the login service takes")
	}
	data, err := c.fetch.PostBearer(ctx, c.base+"/crash", "application/json", token, body)
	if err != nil {
		return nil, err
	}
	var answer CrashAnswer
	if err := json.Unmarshal(data, &answer); err != nil {
		return nil, fmt.Errorf("the login service's answer: %w", err)
	}
	return &answer, nil
}

// SendPerfLog posts a performance log, gzipped, with a download token. A
// refusal is a *fetch.StatusError, as SendCrash's is.
func (c *Client) SendPerfLog(ctx context.Context, token string, gz []byte) error {
	_, err := c.fetch.PostBearer(ctx, c.base+"/perf", "application/gzip", token, gz)
	return err
}

func parse(data []byte) (*Grant, error) {
	var g Grant
	if err := json.Unmarshal(data, &g); err != nil {
		return nil, fmt.Errorf("the login service's answer: %w", err)
	}
	if !validAccount(g.Account) || g.Ticket == "" {
		return nil, errors.New("the login service answered without an account and ticket")
	}
	return &g, nil
}

// validAccount is the handoff's account rule, so nothing odd reaches the
// game's environment.
func validAccount(a string) bool {
	if len(a) < 1 || len(a) > 31 {
		return false
	}
	for _, r := range a {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// Handoff is the D2UP_HANDOFF contract version the environment follows.
const Handoff = "1"

// Env is a box's environment for grant g: the d2up handoff contract (d2up's
// docs/launcher.md, "The handoff contract"). The game reads these once at
// start and removes them, so nothing it starts inherits the ticket.
func Env(a *spec.Auth, g *Grant) []string {
	env := []string{
		"D2UP_HANDOFF=" + Handoff,
		"D2UP_REALM=" + a.Realm,
		"D2UP_ACCOUNT=" + g.Account,
		"D2UP_TICKET=" + g.Ticket,
	}
	if g.Name != "" {
		env = append(env, "D2UP_NAME="+g.Name)
	}
	if a.Channel != "" {
		env = append(env, "D2UP_CHANNEL="+a.Channel)
	}
	if a.Protocol != 0 {
		env = append(env, "D2UP_PROTOCOL="+strconv.Itoa(a.Protocol))
	}
	if a.Tunnel != "" && g.Tunnel != "" {
		env = append(env, "D2UP_TUNNEL="+a.Tunnel, "D2UP_TUNNEL_TOKEN="+g.Tunnel)
	}
	return env
}
