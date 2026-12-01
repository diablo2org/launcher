// Package gamelink lets a running game ask the launcher for a fresh login.
//
// The ticket a box is started with lives minutes and is single use, so a
// player who waits on the main menu finds it expired. The game instead asks
// for a new one over a loopback connection: named pipes don't reach from a
// game under Wine to a native launcher, TCP on 127.0.0.1 does.
//
// The game sends one line, "D2LINK/1 ticket <secret>\n", and gets one back:
//
//	D2LINK/1 ok <account> <ticket> <tunnel token, or ->
//	D2LINK/1 error loggedout
//	D2LINK/1 error failed
//
// The secret is the box's own, handed over in its environment. Anything that
// isn't exactly that line, such as a web page's HTTP request, or that has
// another secret, gets no answer at all. Nothing here logs a secret, a ticket
// or a token.
package gamelink

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

// Var is the environment variable that tells a game where to ask.
const Var = "D2UP_LAUNCHER_LINK"

const (
	version    = "D2LINK/1"
	requestFor = version + " ticket "
	secretLen  = 64 // 32 bytes in hex
	requestLen = len(requestFor) + secretLen + 1

	maxAccount = 31
	maxTicket  = 64
	maxToken   = 128

	// maxConns is how many connections are handled at once; more are closed.
	maxConns = 8
	// maxAsks is how often one box may ask within askWindow.
	maxAsks   = 6
	askWindow = time.Minute
)

// ErrLoggedOut is a Source with no login for its box any more: the player
// logged out, or is logged in to another account.
var ErrLoggedOut = errors.New("logged out")

// Grant is a fresh login for a box.
type Grant struct {
	Account string
	Ticket  string
	// Tunnel is the relay token, or empty.
	Tunnel string
}

// Source gets a fresh login for the box it was added for.
type Source func(context.Context) (Grant, error)

// Server answers the games' requests.
type Server struct {
	ln    net.Listener
	slots chan struct{}

	// readTimeout bounds the wait for a request, askTimeout the source, and
	// writeTimeout the answer.
	readTimeout  time.Duration
	askTimeout   time.Duration
	writeTimeout time.Duration

	mu    sync.Mutex
	boxes map[*box]struct{}
}

type box struct {
	secret [secretLen]byte
	source Source
	// asks is when the last requests came, under Server.mu.
	asks []time.Time
}

// Listen starts a server on a free port of 127.0.0.1.
func Listen() (*Server, error) {
	return listen(3*time.Second, 10*time.Second, 3*time.Second)
}

func listen(read, ask, write time.Duration) (*Server, error) {
	lc := net.ListenConfig{Control: exclusive}
	ln, err := lc.Listen(context.Background(), "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Server{
		ln:           ln,
		slots:        make(chan struct{}, maxConns),
		readTimeout:  read,
		askTimeout:   ask,
		writeTimeout: write,
		boxes:        map[*box]struct{}{},
	}
	go s.serve()
	return s, nil
}

// Close stops the server.
func (s *Server) Close() error { return s.ln.Close() }

// Add gives a box its own secret. It returns the value of Var for the box's
// environment, and drop, which ends the secret and may be called any number
// of times.
func (s *Server) Add(source Source) (value string, drop func(), err error) {
	var raw [secretLen / 2]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", nil, err
	}
	b := &box{source: source}
	hex.Encode(b.secret[:], raw[:])

	s.mu.Lock()
	s.boxes[b] = struct{}{}
	s.mu.Unlock()

	drop = func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.boxes, b)
	}
	return s.ln.Addr().String() + "/" + string(b.secret[:]), drop, nil
}

func (s *Server) serve() {
	for {
		c, err := s.ln.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			slog.Warn("game link: accept", "err", err)
			time.Sleep(100 * time.Millisecond)
			continue
		}
		select {
		case s.slots <- struct{}{}:
			go func() {
				defer func() { <-s.slots }()
				defer c.Close()
				s.handle(c)
			}()
		default:
			c.Close()
		}
	}
}

func (s *Server) handle(c net.Conn) {
	var req [requestLen]byte
	c.SetReadDeadline(time.Now().Add(s.readTimeout))
	if _, err := io.ReadFull(c, req[:]); err != nil {
		return
	}
	if string(req[:len(requestFor)]) != requestFor || req[requestLen-1] != '\n' {
		return
	}
	b := s.find(req[len(requestFor) : requestLen-1])
	if b == nil {
		return
	}

	answer := s.answer(b)
	c.SetWriteDeadline(time.Now().Add(s.writeTimeout))
	io.WriteString(c, answer)
}

// find is the box with this secret, compared in constant time.
func (s *Server) find(secret []byte) *box {
	s.mu.Lock()
	defer s.mu.Unlock()

	var found *box
	for b := range s.boxes {
		if subtle.ConstantTimeCompare(b.secret[:], secret) == 1 {
			found = b
		}
	}
	return found
}

// live reports whether the box's secret hasn't been dropped.
func (s *Server) live(b *box) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.boxes[b]
	return ok
}

// allow counts a request against the box's rate.
func (s *Server) allow(b *box, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()

	recent := b.asks[:0]
	for _, t := range b.asks {
		if now.Sub(t) < askWindow {
			recent = append(recent, t)
		}
	}
	b.asks = recent
	if len(b.asks) >= maxAsks {
		return false
	}
	b.asks = append(b.asks, now)
	return true
}

const (
	answerLoggedOut = version + " error loggedout\n"
	answerFailed    = version + " error failed\n"
)

func (s *Server) answer(b *box) string {
	if !s.allow(b, time.Now()) {
		slog.Warn("game link: a box asks for logins too often")
		return answerFailed
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.askTimeout)
	defer cancel()
	g, err := b.source(ctx)
	switch {
	case errors.Is(err, ErrLoggedOut):
		slog.Info("game link: a box asked for a login, but the player is logged out")
		return answerLoggedOut
	case err != nil:
		slog.Warn("game link: no fresh login for a box", "err", err)
		return answerFailed
	case !s.live(b):
		return answerFailed
	case !field(g.Account, maxAccount) || !field(g.Ticket, maxTicket):
		slog.Warn("game link: the login service's answer can't be passed on")
		return answerFailed
	}

	token := g.Tunnel
	if !field(token, maxToken) {
		token = "-"
	}
	slog.Info("game link: a box got a fresh login")
	return version + " ok " + g.Account + " " + g.Ticket + " " + token + "\n"
}

// field reports whether v can be one field of an answer: printable ASCII
// without spaces, 1 to max characters.
func field(v string, max int) bool {
	if len(v) < 1 || len(v) > max {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] <= ' ' || v[i] > '~' {
			return false
		}
	}
	return true
}
