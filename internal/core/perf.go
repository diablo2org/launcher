package core

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"path"
	"path/filepath"
	"strings"
	gosync "sync"
	"time"

	"github.com/diablo2org/launcher/internal/auth"
	"github.com/diablo2org/launcher/internal/fetch"
	"github.com/diablo2org/launcher/internal/perflog"
	"github.com/diablo2org/launcher/internal/spec"
)

// Performance logs: a D2R client writes one per run (internal/perflog), and
// once no game runs the launcher sends it to <auth.url>/perf, so the server's
// team sees how the client runs on players' PCs. Only logs of clients this
// launcher started, only to the server they were started for, and only while
// the player leaves it on. All of it happens in one background goroutine
// (RunPerfLogs), is logged to the launcher's own log and never shown.

// perfLogs is the manager's performance log state.
type perfLogs struct {
	once    gosync.Once
	journal *perflog.Journal
	// kick wakes RunPerfLogs before its time.
	kick chan struct{}

	mu gosync.Mutex
	// stop ends what RunPerfLogs is doing, when it's doing something.
	stop context.CancelFunc
	// hold is until when nothing is sent, as the player pressed Play.
	hold time.Time
	// games are the file names of the games played since the launcher
	// started, for a server's that isn't called Game.exe.
	games map[string]bool
	// offline counts the tries in a row that reached no login service.
	offline int

	// folder is where clients leave their logs, and scrubber takes the
	// player's details out of them; both replaced in tests.
	folder   func() string
	scrubber func() *perflog.Scrubber
	// settle is the wait after a client exits before looking for its log.
	settle time.Duration
	// watch is how often a send looks whether a game has started.
	watch time.Duration
}

const (
	// perfWait is how long a log waits to be sent before it's given up on.
	perfWait = 14 * 24 * time.Hour
	// perfTries is how often one log is sent without being taken.
	perfTries = 6
	// perfHold is how long sending waits after Play, for the game to start.
	perfHold = 2 * time.Minute
	// perfPlaying is how often it looks whether the game is still running.
	perfPlaying = 2 * time.Minute
	// perfRefused is how long a server that takes no logs isn't asked again.
	perfRefused = 24 * time.Hour
	// perfTimeout bounds one log's upload, on a slow line too.
	perfTimeout = 5 * time.Minute
)

func (m *Manager) perfState() *perfLogs {
	m.perf.once.Do(func() {
		m.perf.journal = perflog.OpenJournal(filepath.Join(m.store.Dir(), "perf"))
		m.perf.kick = make(chan struct{}, 1)
		m.perf.folder = perflog.Folder
		m.perf.scrubber = perflog.PlayerScrubber
		m.perf.settle = 5 * time.Second
		m.perf.watch = 3 * time.Second
	})
	return &m.perf
}

// PerfLogs reports whether performance logs are sent, which they are unless
// the player turned them off.
func (m *Manager) PerfLogs() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.state.PerfLogsOff
}

// SetPerfLogs turns sending performance logs on or off, for every server.
// Turning it off stops one being sent, and the logs still waiting are never
// sent, even when it's turned on again.
func (m *Manager) SetPerfLogs(on bool) error {
	m.mu.Lock()
	m.state.PerfLogsOff = !on
	err := m.save()
	m.mu.Unlock()
	if on {
		return err
	}

	ps := m.perfState()
	ps.interrupt()
	if len(ps.journal.Runs()) > 0 {
		if ferr := ps.journal.SendNone(); err == nil {
			err = ferr
		}
	}
	return err
}

// takesPerfLogs reports whether logs of the server's client may be sent to
// it: it's played with a D2R client, and logs in through authd.
func takesPerfLogs(p *spec.Profile) bool {
	return p.D2R != nil && p.Auth != nil && p.Auth.Type == "authd"
}

// perfRun notes a D2R client's run, which ties the log it writes to this
// server: the log is named after when it began. Runs whose log isn't to be
// sent are noted too, so theirs isn't taken for another server's. It returns
// what the client's box calls as it starts and ends.
func (m *Manager) perfRun(p *spec.Profile, id, account, client string) (started func(pid int), ended func(code uint32)) {
	ps := m.perfState()
	run := perflog.Run{Server: id, Account: account, Client: client, Start: time.Now()}
	if takesPerfLogs(p) && m.PerfLogs() {
		run.Service = p.Auth.URL
	} else {
		run.NoSend = true
	}

	started = func(int) {
		key, err := ps.journal.Add(run)
		if err != nil {
			slog.Warn("performance logs: can't note the run", "server", id, "err", err)
			return
		}
		run.Key = key
	}
	ended = func(uint32) {
		if run.Key == 0 {
			return
		}
		if err := ps.journal.Update(run.Key, func(r *perflog.Run) { r.End = time.Now() }); err != nil {
			slog.Warn("performance logs: can't note the run's end", "server", id, "err", err)
		}
		time.AfterFunc(ps.settle, ps.wake)
	}
	return started, ended
}

func (ps *perfLogs) wake() {
	select {
	case ps.kick <- struct{}{}:
	default:
	}
}

// interrupt ends what is being sent.
func (ps *perfLogs) interrupt() {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if ps.stop != nil {
		ps.stop()
	}
}

// holdPerfLogs has nothing sent while a game starts: the player pressed Play.
func (m *Manager) holdPerfLogs(exe string) {
	ps := m.perfState()
	ps.mu.Lock()
	ps.hold = time.Now().Add(perfHold)
	if ps.games == nil {
		ps.games = map[string]bool{}
	}
	ps.games[path.Base(exe)] = true
	ps.mu.Unlock()
	ps.interrupt()
}

// RunPerfLogs sends performance logs until ctx ends: first those of runs
// whose end no launcher saw, then each once its run is over. It is meant for a
// goroutine of its own, on whose behalf nothing ever waits.
func (m *Manager) RunPerfLogs(ctx context.Context) {
	perflog.Background()
	ps := m.perfState()
	for {
		// A nil channel never fires: with none waiting, only a kick does.
		var again <-chan time.Time
		if wait := m.sendPerfLogs(ctx); wait > 0 {
			again = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return
		case <-again:
		case <-ps.kick:
		}
	}
}

// sendPerfLogs sends every log that can be sent now, and returns when to look
// again: 0 when none is waiting.
func (m *Manager) sendPerfLogs(ctx context.Context) time.Duration {
	ps := m.perfState()
	runs := ps.journal.Runs()
	if len(runs) == 0 {
		return 0
	}
	if !m.PerfLogs() {
		ps.journal.SendNone()
		return 0
	}

	ctx, stop := context.WithCancel(ctx)
	defer stop()
	ps.mu.Lock()
	held := time.Until(ps.hold)
	ps.stop = stop
	ps.mu.Unlock()
	defer func() {
		ps.mu.Lock()
		ps.stop = nil
		ps.mu.Unlock()
	}()
	if held > 0 {
		return held
	}

	// Any server's client, and Diablo II itself. No client running is also
	// what makes an unfinished log (.part) one whose process has gone.
	var exes []string
	for _, r := range runs {
		exes = append(exes, filepath.Base(r.Client))
	}
	ps.mu.Lock()
	for exe := range ps.games {
		exes = append(exes, exe)
	}
	ps.mu.Unlock()
	playing := func() bool {
		on, err := m.launcher.Playing(exes...)
		if err != nil {
			slog.Warn("performance logs: can't see whether a game is running, not sending", "err", err)
		}
		return on || err != nil
	}
	if playing() {
		return perfPlaying
	}
	t := time.NewTicker(ps.watch)
	go func() {
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if playing() {
					stop()
					return
				}
			}
		}
	}()

	var next time.Duration
	down := map[string]bool{}
	for _, r := range runs {
		if ctx.Err() != nil {
			return perfPlaying
		}
		if down[r.Service] {
			continue
		}
		before := ps.failures()
		wait := m.sendPerfLog(ctx, r)
		if wait > 0 && (next == 0 || wait < next) {
			next = wait
		}
		// One log that didn't get through says enough about the others.
		down[r.Service] = ps.failures() > before
	}
	if ctx.Err() != nil {
		return perfPlaying
	}
	return next
}

// sendPerfLog deals with one run's log, and returns when to try it again: 0
// when it's done with.
func (m *Manager) sendPerfLog(ctx context.Context, r perflog.Run) time.Duration {
	ps := m.perfState()
	info := []any{"server", r.Server, "started", r.Start.Format(time.DateTime)}
	forget := func(why string, err error) time.Duration {
		slog.Info("performance logs: not sent", append(info, "why", why, "err", err)...)
		if err := ps.journal.Forget(r.Key); err != nil {
			slog.Warn("performance logs: can't keep the journal", "err", err)
		}
		return 0
	}

	if time.Since(r.Start) > perfWait {
		return forget("it waited too long", nil)
	}
	if wait := time.Until(ps.journal.PausedUntil(r.Service)); wait > 0 {
		return wait
	}
	file, err := perflog.Find(ps.folder(), r)
	if errors.Is(err, perflog.ErrAmbiguous) || errors.Is(err, perflog.ErrOther) {
		return forget("can't tie a log to it", err)
	}
	if err != nil {
		slog.Warn("performance logs: can't look for the log", append(info, "err", err)...)
		return time.Hour
	}
	if file == "" {
		return forget("the client left no log", nil)
	}
	log := perflog.ID(file)
	info = append(info, "log", log)
	done := func() time.Duration {
		if err := ps.journal.Done(r.Key, log); err != nil {
			slog.Warn("performance logs: can't keep the journal", "err", err)
		}
		return 0
	}
	giveUp := func(why string, err error) time.Duration {
		slog.Warn("performance logs: not sent, given up on", append(info, "why", why, "err", err)...)
		return done()
	}
	if ps.journal.Sent(log) {
		return forget("it was sent before", nil)
	}

	p, err := m.Profile(ctx, r.Server)
	if err != nil {
		return ps.unreachable(ctx, "no profile", err, info)
	}
	if !takesPerfLogs(p) || p.Auth.URL != r.Service {
		return forget("the server's login service is another now", nil)
	}
	l, err := m.store.Login(m.loginID(ctx, p, r.Server))
	if err != nil || !sameService(p, l) || !strings.EqualFold(l.Account, r.Account) {
		// Only ever sent as the player who played.
		slog.Info("performance logs: waiting for the player who played to log in", append(info, "err", err)...)
		return time.Hour
	}
	c, err := auth.New(p.Auth, m.client(p.Hosts))
	if err != nil {
		return forget("no login service", err)
	}

	// The token first: offline, or logged out, the log needn't be read.
	ctx, cancel := context.WithTimeout(ctx, perfTimeout)
	defer cancel()
	token, err := c.DownloadToken(ctx, l.Refresh)
	if errors.Is(err, auth.ErrLoggedOut) {
		return time.Hour
	}
	if err != nil {
		if wait := m.perfRefusal(r.Service, err, info); wait > 0 {
			return wait
		}
		return ps.unreachable(ctx, "no download token", err, info)
	}

	gz, err := perflog.Pack(ctx, file, ps.scrubber())
	switch {
	case errors.Is(err, perflog.ErrTooBig), errors.Is(err, perflog.ErrNotLog):
		return giveUp("the launcher won't send it", err)
	case err != nil:
		return m.perfRetry(ctx, r, "can't read it", err, info)
	}

	err = c.SendPerfLog(ctx, token, gz)
	if err == nil {
		slog.Info("performance logs: sent", append(info, "bytes", len(gz))...)
		ps.reached()
		return done()
	}
	if wait := m.perfRefusal(r.Service, err, info); wait > 0 {
		return wait
	}
	var se *fetch.StatusError
	if errors.As(err, &se) {
		switch se.Code {
		case http.StatusRequestEntityTooLarge:
			// Nothing larger than authd takes is ever sent, so this server's
			// takes no logs at all, or something before it stops them.
			ps.pause(r.Service, perfRefused)
			return giveUp("too large for the server", err)
		case http.StatusBadRequest, http.StatusUnsupportedMediaType, http.StatusUnprocessableEntity:
			return giveUp("refused", err)
		}
		return m.perfRetry(ctx, r, "failed", err, info)
	}
	if errors.Is(err, fetch.ErrNotAllowed) {
		return giveUp("the server's address isn't allowed", err)
	}
	return m.perfRetry(ctx, r, "failed", err, info)
}

// perfRefusal is how long to leave a server alone that answered it takes no
// logs, or no more for now; 0 for any other error.
func (m *Manager) perfRefusal(service string, err error, info []any) time.Duration {
	var se *fetch.StatusError
	if !errors.As(err, &se) {
		return 0
	}
	var wait time.Duration
	switch se.Code {
	case http.StatusNotFound, http.StatusNotImplemented:
		wait = perfRefused
		slog.Info("performance logs: this server takes none, asking again in a day", append(info, "err", err)...)
	case http.StatusTooManyRequests:
		// The next hour, though not every player's launcher at once.
		wait = time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)) + time.Minute + rand.N(10*time.Minute)
		slog.Info("performance logs: enough for now, the server says", append(info, "again", wait, "err", err)...)
	default:
		return 0
	}
	ps := m.perfState()
	ps.reached()
	ps.pause(service, wait)
	return wait
}

func (ps *perfLogs) pause(service string, wait time.Duration) {
	if err := ps.journal.Pause(service, time.Now().Add(wait)); err != nil {
		slog.Warn("performance logs: can't keep the journal", "err", err)
	}
}

// perfRetry counts a try of a log that failed, and gives up on it after
// perfTries. One that was interrupted, as a game started, isn't counted.
func (m *Manager) perfRetry(ctx context.Context, r perflog.Run, why string, err error, info []any) time.Duration {
	ps := m.perfState()
	if errors.Is(ctx.Err(), context.Canceled) {
		return perfPlaying
	}
	if r.Tries+1 >= perfTries {
		slog.Warn("performance logs: not sent, given up on", append(info, "why", why, "tries", r.Tries+1, "err", err)...)
		ps.journal.Forget(r.Key)
		return 0
	}
	if uerr := ps.journal.Update(r.Key, func(r *perflog.Run) { r.Tries++ }); uerr != nil {
		slog.Warn("performance logs: can't keep the journal", "err", uerr)
	}
	return ps.unreachable(ctx, why, err, info)
}

func (ps *perfLogs) failures() int {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.offline
}

func (ps *perfLogs) reached() {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.offline = 0
}

// unreachable is the wait after a try that didn't get through: 5 minutes, and
// twice as long each time up to 2 hours.
func (ps *perfLogs) unreachable(ctx context.Context, why string, err error, info []any) time.Duration {
	if errors.Is(ctx.Err(), context.Canceled) {
		return perfPlaying
	}
	ps.mu.Lock()
	wait := min(5*time.Minute<<min(ps.offline, 5), 2*time.Hour)
	ps.offline++
	ps.mu.Unlock()
	slog.Info("performance logs: not sent, trying again", append(info, "why", why, "again", wait, "err", err)...)
	return wait
}
