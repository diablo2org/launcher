package core

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	gosync "sync"
	"time"

	"github.com/diablo2org/launcher/internal/auth"
	"github.com/diablo2org/launcher/internal/crash"
	"github.com/diablo2org/launcher/internal/fetch"
	"github.com/diablo2org/launcher/internal/spec"
)

// Crash reports: when the game crashes on a server whose login service is
// authd, the launcher sends a report to <auth.url>/crash so the server's
// staff see it. It works in the background, logs what happens to the
// launcher's own log and never shows the player anything. Servers without
// authd get nothing of this: no watching, no reading of crash files.

// crashes is the manager's crash reporting state.
type crashes struct {
	once    gosync.Once
	journal *crash.Journal

	limits limits
	// launcherVersion is the version sent when a server's game version
	// isn't known.
	launcherVersion string
	// settle is the wait after a box exits before looking for its crash
	// files, which the crash handler may still be writing.
	settle time.Duration
	// tempDirs, when set, replaces where the game's %TEMP% is looked for.
	tempDirs func() []string
}

// limits remembers, per server, until when its authd asked for no more
// reports (429).
type limits struct {
	gosync.Mutex
	until map[string]time.Time
}

// crashTimeout bounds each request crash reporting makes.
const crashTimeout = 20 * time.Second

// pendingFor is how long a box whose end the launcher didn't see is looked
// for at each start.
const pendingFor = 24 * time.Hour

// SetLauncherVersion is the launcher's version, which crash reports carry
// when a server's own game version isn't known.
func (m *Manager) SetLauncherVersion(v string) {
	m.crashState().launcherVersion = v
}

func (m *Manager) crashState() *crashes {
	m.crash.once.Do(func() {
		m.crash.journal = crash.OpenJournal(filepath.Join(m.store.Dir(), "crash"))
		m.crash.settle = 2 * time.Second
	})
	return &m.crash
}

// CrashReports reports whether crash reports are sent, which they are
// unless the player turned them off.
func (m *Manager) CrashReports() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.state.CrashReportsOff
}

// SetCrashReports turns sending crash reports on or off, for every server.
func (m *Manager) SetCrashReports(on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state.CrashReportsOff = !on
	return m.save()
}

// reportsCrashes reports whether the server takes crash reports.
func reportsCrashes(p *spec.Profile) bool {
	return p.Auth != nil && p.Auth.Type == "authd"
}

// crashWatch is Play's watch on each box of a server that takes crash
// reports: it remembers the box has started, so a crash is found even if the
// launcher is closed first, and looks for one once the box has exited.
func (m *Manager) crashWatch(p *spec.Profile, id, dir string) func(box int) (func(uint32), func()) {
	cs := m.crashState()
	native := m.wineHost() == nil && runtime.GOOS == "windows"

	return func(box int) (func(uint32), func()) {
		start := time.Now()
		key, err := cs.journal.AddPending(crash.Pending{Server: id, ServerDir: dir, Start: start})
		if err != nil {
			slog.Warn("crash reports: can't note the box", "server", id, "err", err)
		}

		var once gosync.Once
		abandon := func() {
			once.Do(func() {
				if key != "" {
					cs.journal.RemovePending(key)
				}
			})
		}
		ended := func(code uint32) {
			once.Do(func() {
				go func() {
					time.Sleep(cs.settle)
					run := m.crashRun(p, dir, start, time.Now())
					run.Code, run.CodeKnown = code, native
					rep := crash.Find(run)
					if rep != nil && !cs.journal.Sent(rep.ID) {
						slog.Info("crash reports: the game crashed", "server", id, "box", box+1, "code", code, "id", rep.ID, "fault", rep.Fault)
						m.submitCrash(context.Background(), p, id, rep)
					}
					if key != "" {
						cs.journal.RemovePending(key)
					}
				}()
			})
		}
		return ended, abandon
	}
}

// crashRun is where to look for a run's crash files.
func (m *Manager) crashRun(p *spec.Profile, dir string, start, end time.Time) crash.Run {
	home, _ := os.UserHomeDir()
	return crash.Run{
		ServerDir: dir,
		Start:     start,
		End:       end,
		TempDirs:  m.gameTempDirs(),
		Patterns:  p.Report.Files,
		Home:      home,
	}
}

// gameTempDirs are where the game's %TEMP% may be: the launcher's own on
// Windows, and the Wine prefixes' users' temp folders on macOS and Linux.
func (m *Manager) gameTempDirs() []string {
	if f := m.crashState().tempDirs; f != nil {
		return f()
	}
	if h := m.wineHost(); h != nil {
		var out []string
		for _, prefix := range []string{h.Setup.PrefixDir, h.Setup.SystemPrefixDir()} {
			for _, pattern := range []string{"AppData/Local/Temp", "Local Settings/Temp", "Temp"} {
				found, _ := filepath.Glob(filepath.Join(prefix, "drive_c", "users", "*", filepath.FromSlash(pattern)))
				out = append(out, found...)
			}
		}
		return out
	}
	if runtime.GOOS == "windows" {
		return []string{os.TempDir()}
	}
	return nil
}

// ResumeCrashReports deals with what earlier runs left: boxes whose end no
// launcher saw, such as when the launcher was closed while the game ran, are
// checked for a crash, and reports that couldn't be sent are sent again. It
// is meant to run in the background at start.
func (m *Manager) ResumeCrashReports(ctx context.Context) {
	cs := m.crashState()
	pendings := cs.journal.Pendings()
	queued := cs.journal.Queued()
	if len(pendings) == 0 && len(queued) == 0 {
		return
	}

	on := m.CrashReports()
	for _, pd := range pendings {
		if !on {
			cs.journal.RemovePending(pd.Key)
			continue
		}
		if time.Since(pd.Start) > pendingFor {
			// Looked at a last time, below, then forgotten.
			cs.journal.RemovePending(pd.Key)
		}
		p, err := m.Profile(ctx, pd.Server)
		if err != nil || !reportsCrashes(p) {
			cs.journal.RemovePending(pd.Key)
			continue
		}
		dir, err := m.serverDir(pd.Server)
		if err != nil || !filepath.IsAbs(pd.ServerDir) || filepath.Clean(dir) != filepath.Clean(pd.ServerDir) {
			// The Diablo II folder has moved since: the files are elsewhere.
			cs.journal.RemovePending(pd.Key)
			continue
		}

		// The game may still be running, so the entry is kept for a later
		// start until it's old; a crash found twice has the same id and is
		// sent once.
		end := time.Now()
		if limit := pd.Start.Add(pendingFor); end.After(limit) {
			end = limit
		}
		rep := crash.Find(m.crashRun(p, dir, pd.Start, end))
		if rep != nil && !cs.journal.Sent(rep.ID) {
			slog.Info("crash reports: found a crash from an earlier run", "server", pd.Server, "id", rep.ID, "fault", rep.Fault)
			m.submitCrash(ctx, p, pd.Server, rep)
		}
	}

	for _, q := range queued {
		if !on {
			cs.journal.Unqueue(q.ID)
			continue
		}
		p, err := m.Profile(ctx, q.Server)
		if err != nil || !reportsCrashes(p) {
			cs.journal.Unqueue(q.ID)
			continue
		}
		m.sendCrash(ctx, p, q.Server, q.ID, q.Body)
	}
}

// submitCrash fills in the report's version and channel and sends it.
func (m *Manager) submitCrash(ctx context.Context, p *spec.Profile, id string, rep *crash.Report) {
	if !m.CrashReports() {
		return
	}
	rep.Version = m.gameVersion(p, id)
	rep.Channel = p.Auth.Channel
	if rep.Channel == "" {
		rep.Channel = m.channelOf(p, id).ID
	}
	body, err := rep.Encode(auth.MaxCrashBytes)
	if err != nil {
		slog.Warn("crash reports: can't build the report", "server", id, "id", rep.ID, "err", err)
		return
	}
	m.sendCrash(ctx, p, id, rep.ID, body)
}

// sendCrash sends a report to the server's authd once, queueing it to try
// again at the next start when authd can't take it now.
func (m *Manager) sendCrash(ctx context.Context, p *spec.Profile, id, reportID string, body []byte) {
	cs := m.crashState()
	if cs.journal.Sent(reportID) {
		cs.journal.Unqueue(reportID)
		return
	}
	queue := func(why string, err error) {
		slog.Warn("crash reports: not sent, will try again at the next start", "server", id, "id", reportID, "why", why, "err", err)
		if qerr := cs.journal.Queue(crash.Queued{ID: reportID, Server: id, Body: body}); qerr != nil {
			slog.Warn("crash reports: can't keep the report", "err", qerr)
		}
	}
	giveUp := func(why string, err error) {
		slog.Warn("crash reports: not sent", "server", id, "id", reportID, "why", why, "err", err)
		cs.journal.Unqueue(reportID)
		cs.journal.MarkSent(reportID)
	}

	cs.limits.Lock()
	until := cs.limits.until[id]
	cs.limits.Unlock()
	if time.Now().Before(until) {
		queue("the server asked for no more reports this hour", nil)
		return
	}

	l, err := m.store.Login(id)
	if err != nil || !sameService(p, l) {
		// Not logged in: there's no account to send it as. It waits for a
		// start when the player is.
		queue("not logged in", err)
		return
	}
	c, err := auth.New(p.Auth, m.client(p.Hosts))
	if err != nil {
		giveUp("no login service", err)
		return
	}

	ctx, cancel := context.WithTimeout(ctx, crashTimeout)
	defer cancel()
	token, err := c.DownloadToken(ctx, l.Refresh)
	if errors.Is(err, auth.ErrLoggedOut) {
		queue("logged out", err)
		return
	}
	if err != nil {
		queue("no download token", err)
		return
	}

	answer, err := c.SendCrash(ctx, token, body)
	var se *fetch.StatusError
	switch {
	case err == nil:
		slog.Info("crash reports: sent", "server", id, "id", reportID, "ref", answer.ID, "status", answer.Status, "bytes", len(body))
		cs.journal.Unqueue(reportID)
		cs.journal.MarkSent(reportID)
	case errors.As(err, &se) && se.Code == http.StatusTooManyRequests:
		cs.limits.Lock()
		if cs.limits.until == nil {
			cs.limits.until = map[string]time.Time{}
		}
		cs.limits.until[id] = time.Now().Truncate(time.Hour).Add(time.Hour)
		cs.limits.Unlock()
		queue("too many reports this hour", err)
	case errors.As(err, &se) && (se.Code == http.StatusBadRequest || se.Code == http.StatusRequestEntityTooLarge):
		giveUp("refused", err)
	default:
		// 401 (the token expired on the way), 503, or the network.
		queue("failed", err)
	}
}

// gameVersion is the version of the server's game files the player has:
// the cached channel manifest's, else the launcher's own.
func (m *Manager) gameVersion(p *spec.Profile, id string) string {
	ch := m.channelOf(p, id)
	if data, err := m.store.ReadCache(id, cacheName("manifest", ch.Manifest)); err == nil && data != nil {
		var mf struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(data, &mf) == nil && mf.Version != "" {
			return mf.Version
		}
	}
	if v := m.crashState().launcherVersion; v != "" {
		return v
	}
	return "unknown"
}

// channelOf is the server's channel the player is on.
func (m *Manager) channelOf(p *spec.Profile, id string) spec.Channel {
	m.mu.Lock()
	chosen := ""
	if srv, ok := m.state.Servers[id]; ok {
		chosen = srv.Channel
	}
	m.mu.Unlock()

	for _, c := range p.Channels {
		if c.ID == chosen {
			return c
		}
	}
	if len(p.Channels) > 0 {
		return p.Channels[0]
	}
	return spec.Channel{}
}
