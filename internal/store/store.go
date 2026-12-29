// Package store keeps the launcher's own state in its data folder: the
// player's choices, pinned signing keys, and caches. Nothing here is written
// into the game or server folders.
package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"sync"

	"github.com/diablo2org/launcher/internal/paths"
)

// State is everything the launcher remembers between runs.
type State struct {
	// BasePath is the player's Diablo II install.
	BasePath string `json:"basePath"`
	// LaunchDelayMs is the wait between starting boxes.
	LaunchDelayMs int `json:"launchDelayMs"`
	// Favourites are server ids in the order the player pinned them.
	Favourites []string `json:"favourites"`
	// Servers holds per-server choices, by id.
	Servers map[string]*Server `json:"servers"`
	// LegacyImported records that the old SlashDiablo launcher's settings
	// have been brought across, so it only happens once.
	LegacyImported bool `json:"legacyImported"`
	// Welcomed records that the player has been through the first-run
	// screen.
	Welcomed bool `json:"welcomed"`
	// CrashReportsOff stops crash reports going to servers that take them
	// (those with an authd login). They're sent unless the player turns
	// them off.
	CrashReportsOff bool `json:"crashReportsOff,omitempty"`
	// PerfLogsOff stops performance logs of D2R clients going to servers
	// that take them. They're sent unless the player turns them off.
	PerfLogsOff bool `json:"perfLogsOff,omitempty"`
	// WineTrace has games under Wine log their DLL loads, faults and
	// threads to wine.log, for troubleshooting. Off unless the player turns
	// it on.
	WineTrace bool `json:"wineTrace,omitempty"`
	// D2RPath is the player's Diablo II: Resurrected install, for servers
	// played with a D2R client. It is only read, never changed.
	D2RPath string `json:"d2rPath,omitempty"`
	// D2RPrefix is the Wine prefix the player chose to play D2R clients in
	// on Linux, the one Battle.net runs D2R in; "" finds it. The launcher
	// only runs the client there.
	D2RPrefix string `json:"d2rPrefix,omitempty"`
}

// Server is what the launcher remembers about one server.
type Server struct {
	// ProfileURL is set for servers added by URL; listed servers' profiles
	// come from the listing.
	ProfileURL string `json:"profileUrl,omitempty"`

	// ProfileVersion is the highest profile version seen for a server added
	// by URL. An older one is refused, so a replayed old profile can't roll it
	// back.
	ProfileVersion int `json:"profileVersion"`

	Channel    string            `json:"channel,omitempty"`
	Components map[string]string `json:"components"`
	Flags      []string          `json:"flags"`
	Instances  int               `json:"instances"`
	SplitD2GL  bool              `json:"splitD2gl"`

	// D2GL window sizes for the main box and the loader boxes, used when
	// profiles are split. "" leaves the profile alone.
	D2GLMainResolution   string `json:"d2glMainResolution,omitempty"`
	D2GLLoaderResolution string `json:"d2glLoaderResolution,omitempty"`

	// Applied maps each installed component to the version installed, so a
	// switch knows what to remove.
	Applied map[string]string `json:"applied"`

	// Due are recommended file settings the player asked for that still wait
	// for their file or component to be installed, by setting id.
	Due map[string]interface{} `json:"due,omitempty"`
}

// Store reads and writes State in a folder.
type Store struct {
	dir string
	mu  sync.Mutex
}

// Open uses dir as the launcher's data folder, creating it if needed.
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}

	return &Store{dir: dir}, nil
}

// DefaultDir is %LOCALAPPDATA%\diablo2org\launcher, or the platform equivalent.
func DefaultDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}

	return filepath.Join(base, "diablo2org", "launcher"), nil
}

// AppDataDir is where the launcher keeps what isn't settings or a cache: the
// base game it installs and its download cache. %LOCALAPPDATA%\diablo2org on
// Windows, ~/Library/Application Support/diablo2org on macOS, and
// $XDG_DATA_HOME/diablo2org elsewhere.
func AppDataDir() (string, error) {
	switch runtime.GOOS {
	case "windows":
		dir, err := os.UserCacheDir() // %LOCALAPPDATA%
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "diablo2org"), nil
	case "darwin":
		dir, err := os.UserConfigDir() // ~/Library/Application Support
		if err != nil {
			return "", err
		}
		return filepath.Join(dir, "diablo2org"), nil
	}

	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return filepath.Join(dir, "diablo2org"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".local", "share", "diablo2org"), nil
}

// Dir is the data folder.
func (s *Store) Dir() string {
	return s.dir
}

// Load reads the state, returning defaults if there is none yet.
func (s *Store) Load() (*State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	st := &State{LaunchDelayMs: 2000, Servers: map[string]*Server{}}

	data, err := os.ReadFile(filepath.Join(s.dir, "state.json"))
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}

	if err := json.Unmarshal(data, st); err != nil {
		return nil, err
	}
	if st.Servers == nil {
		st.Servers = map[string]*Server{}
	}

	return st, nil
}

// Save writes the state through a temporary file.
func (s *Store) Save(st *State) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}

	return writeAtomic(filepath.Join(s.dir, "state.json"), data)
}

// Server returns the state for id, creating it with defaults if needed.
func (st *State) Server(id string) *Server {
	srv, ok := st.Servers[id]
	if !ok {
		srv = &Server{}
		st.Servers[id] = srv
	}
	if srv.Components == nil {
		srv.Components = map[string]string{}
	}
	if srv.Applied == nil {
		srv.Applied = map[string]string{}
	}
	if srv.Flags == nil {
		srv.Flags = []string{}
	}
	if srv.Instances < 1 {
		srv.Instances = 1
	}

	return srv
}

// ServerDir is the data folder for one server's caches.
func (s *Store) ServerDir(id string) (string, error) {
	// Server ids are checked by the schema, but this is a path, so check again.
	if err := paths.Check(id); err != nil {
		return "", err
	}

	dir := filepath.Join(s.dir, "servers", id)
	return dir, os.MkdirAll(dir, 0o755)
}

// ReadCache reads a cached file for a server; a missing file is nil, nil.
func (s *Store) ReadCache(id, name string) ([]byte, error) {
	dir, err := s.ServerDir(id)
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}

	return data, err
}

// WriteCache writes a cached file for a server.
func (s *Store) WriteCache(id, name string, data []byte) error {
	dir, err := s.ServerDir(id)
	if err != nil {
		return err
	}

	return writeAtomic(filepath.Join(dir, name), data)
}

func writeAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}

	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}

	return nil
}

// Login is a player's login to a server with its own login service: the
// long-lived refresh token, and who it belongs to for display. Tickets are
// never stored.
type Login struct {
	Account string `json:"account"`
	Name    string `json:"name,omitempty"`
	Refresh string `json:"refresh"`
	// Service is the login service that issued Refresh (the profile's
	// auth.url). The token is only ever sent back there.
	Service string `json:"service"`
}

// loginFile holds a server's Login, readable by the player alone.
const loginFile = "login.json"

// Login is the server's saved login, or nil when the player hasn't logged in.
func (s *Store) Login(id string) (*Login, error) {
	data, err := s.ReadCache(id, loginFile)
	if err != nil || data == nil {
		return nil, err
	}
	var l Login
	if err := json.Unmarshal(data, &l); err != nil || l.Refresh == "" {
		// A damaged file is the same as no login: log in again.
		return nil, nil
	}
	return &l, nil
}

// SetLogin saves the server's login, or removes it when l is nil.
func (s *Store) SetLogin(id string, l *Login) error {
	dir, err := s.ServerDir(id)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, loginFile)
	if l == nil {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}

	data, err := json.Marshal(l)
	if err != nil {
		return err
	}
	// A temporary file of its own for each save, readable by the player
	// alone (CreateTemp makes it 0600).
	f, err := os.CreateTemp(dir, loginFile+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, werr := f.Write(data)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = os.Rename(tmp, path)
	}
	if werr != nil {
		os.Remove(tmp)
	}
	return werr
}
