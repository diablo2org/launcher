// Package crash finds out whether a game the launcher started crashed, and
// builds the report a server with its own login service (authd) takes at
// POST <auth.url>/crash. It only reads files and builds the report; sending
// it, and deciding whether to, is the caller's.
//
// Diablo II 1.14d's crash handler (Fog's ErrorManager, merged into Game.exe)
// writes a folder %TEMP%\BlizzardError\<yyyy-mm-dd hh.mm.ss>\ holding
// Crash.txt (its summary, a stack crawl per thread, the registers and the
// modules), a copy of the game's log D2<yymmdd>.txt, and Minidump.dmp when
// crash dumps are on. The game's log itself, and D2GL's d2gl.log, are in the
// folder the game runs from. Under Wine, %TEMP% is inside the Wine prefix.
package crash

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/diablo2org/launcher/internal/paths"
)

// Run is one box's run, and where to look for what it left.
type Run struct {
	// ServerDir is the server's folder, where the game runs.
	ServerDir string
	// Start and End bound the run. Only files written between them count.
	Start, End time.Time
	// Code is the box's exit code, when CodeKnown. Under Wine it isn't: Wine
	// passes on only its low byte.
	Code      uint32
	CodeKnown bool
	// TempDirs are where the game's %TEMP% is on this machine.
	TempDirs []string
	// Patterns are the server's own report patterns (profile report.files),
	// for logs its game code writes.
	Patterns []string
	// Home is the player's home folder, scrubbed from every text.
	Home string
}

// Report is the body of POST /crash.
type Report struct {
	ID             string            `json:"id"`
	Version        string            `json:"version"`
	Channel        string            `json:"channel"`
	Time           int64             `json:"time"`
	Fault          string            `json:"fault"`
	Frames         []string          `json:"frames,omitempty"`
	Registers      string            `json:"registers,omitempty"`
	Modules        map[string]string `json:"modules,omitempty"`
	BlizzardFrames []string          `json:"blizzard_frames,omitempty"`
	Level          string            `json:"level,omitempty"`
	Files          map[string]string `json:"files,omitempty"`

	// order is the files' names, most useful first: Encode leaves files out
	// from the end to fit.
	order []string
}

// Limits on what a report takes from the player's files.
const (
	// MaxFile is the most taken from one file: the start of Crash.txt,
	// where the summary, the crashing thread's stack and the registers are,
	// and the end of a log.
	MaxFile = 64 << 10
	// maxFiles is how many files one report takes.
	maxFiles = 10
	// maxServerFiles is how many of those come from the server folder.
	maxServerFiles = 6
	// maxRead is the most of Crash.txt read to parse it.
	maxRead = 4 << 20
	// maxModule is the largest DLL hashed for the modules list.
	maxModule = 64 << 20
	// slack widens a run's window for file times, which some file systems
	// keep coarsely.
	slack = 3 * time.Second
)

// ErrTooLarge is a report that doesn't fit even without its files.
var ErrTooLarge = errors.New("the crash report doesn't fit")

// Abnormal reports whether a native exit code is a crash: an NTSTATUS error,
// such as 0xC0000005 (access violation) or 0xC0000409 (stack buffer
// overrun). 0xFFFFFFFF (a process stopped from outside) and 0xC000013A
// (closed with Ctrl+C) aren't; nor is 1, which Close Diablo II's
// TerminateProcess leaves.
func Abnormal(code uint32) bool {
	return code >= 0xC0000000 && code != 0xFFFFFFFF && code != 0xC000013A
}

// Find works out whether the run crashed, and if it did returns its report,
// without Version and Channel, which the caller knows. A run crashed when
// the game's crash handler wrote a Crash.txt during it, or when its native
// exit code is Abnormal. It returns nil for a run that didn't crash.
func Find(r Run) *Report {
	folder := findCrashFolder(r)

	if folder == nil && !(r.CodeKnown && Abnormal(r.Code)) {
		return nil
	}

	rep := &Report{Files: map[string]string{}, Time: r.End.Unix()}
	end := r.End
	if folder != nil {
		rep.Time = folder.mod.Unix()
		// Anything written well after the crash is another run's.
		if limit := folder.mod.Add(10 * time.Second); limit.Before(end) {
			end = limit
		}
		rep.ID = folder.id()
	} else {
		rep.ID = randomID()
	}

	var info *Info
	if folder != nil {
		data, err := readHead(filepath.Join(folder.dir, "Crash.txt"), maxRead)
		if err == nil {
			info = Parse(string(data))
			rep.add("Crash.txt", Scrub(clipHead(textOf(data), MaxFile), r.Home))
		}
	}

	// The server folder's own logs of the run: the game's D2<yymmdd>.txt,
	// d2gl.log and any other log, and the files the server asks for.
	haveD2Log := false
	for _, f := range serverFiles(r.ServerDir, r.Patterns, r.Start.Add(-slack), end.Add(slack)) {
		data, err := readTail(f.full, MaxFile)
		if err != nil || !isText(data) {
			continue
		}
		if isD2Log(f.name) {
			haveD2Log = true
		}
		rep.add(f.name, Scrub(textOf(data), r.Home))
	}
	// The crash folder's copy of the game's log, when the server folder had
	// none from this run.
	if folder != nil && !haveD2Log {
		for _, name := range folder.logs {
			if data, err := readTail(filepath.Join(folder.dir, name), MaxFile); err == nil && isText(data) {
				rep.add(name, Scrub(textOf(data), r.Home))
			}
		}
	}

	if info != nil {
		rep.Frames = info.Frames
		rep.BlizzardFrames = info.Addresses
		rep.Registers = Scrub(info.Registers, r.Home)
		rep.Fault = info.Fault()
	}
	if rep.Fault == "" {
		rep.Fault = logFault(rep.Files)
	}
	if rep.Fault == "" {
		rep.Fault = exitFault(r)
	}
	rep.Fault = oneLine(Scrub(rep.Fault, r.Home), 300)
	rep.Modules = moduleHashes(r.ServerDir, rep.Frames)

	return rep
}

func (rep *Report) add(name, text string) {
	if len(rep.order) >= maxFiles || text == "" {
		return
	}
	if _, ok := rep.Files[name]; ok {
		return
	}
	rep.Files[name] = text
	rep.order = append(rep.order, name)
}

// Encode is the report as JSON of at most limit bytes, leaving files out
// from the least useful until it fits.
func (rep *Report) Encode(limit int) ([]byte, error) {
	out := *rep
	out.Files = map[string]string{}
	for k, v := range rep.Files {
		out.Files[k] = v
	}
	order := append([]string{}, rep.order...)
	for name := range rep.Files {
		if !contains(order, name) {
			order = append(order, name)
		}
	}

	for {
		data, err := json.Marshal(&out)
		if err != nil {
			return nil, err
		}
		if len(data) <= limit {
			return data, nil
		}
		if len(order) == 0 {
			return nil, ErrTooLarge
		}
		delete(out.Files, order[len(order)-1])
		order = order[:len(order)-1]
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// exitFault is the fault line for a crash known only by its exit code.
func exitFault(r Run) string {
	if !r.CodeKnown {
		return "the game crashed"
	}
	s := fmt.Sprintf("the game exited with 0x%08X", r.Code)
	if name := statusName(r.Code); name != "" {
		s += " (" + name + ")"
	}
	return s
}

// statusName names the NTSTATUS codes a crashing game exits with.
func statusName(code uint32) string {
	switch code {
	case 0xC0000005:
		return "access violation"
	case 0xC000001D:
		return "illegal instruction"
	case 0xC0000094:
		return "integer divide by zero"
	case 0xC00000FD:
		return "stack overflow"
	case 0xC0000135:
		return "DLL not found"
	case 0xC0000139:
		return "entry point not found"
	case 0xC0000142:
		return "DLL initialisation failed"
	case 0xC000007B:
		return "bad image"
	case 0xC0000409:
		return "stack buffer overrun"
	case 0xC0000374:
		return "heap corruption"
	case 0xE06D7363:
		return "C++ exception"
	}
	return ""
}

// crashFolder is one of the game's BlizzardError\<time>\ folders.
type crashFolder struct {
	dir string
	// mod is when its Crash.txt was written.
	mod  time.Time
	size int64
	// logs are the copies of the game's log in it.
	logs []string
}

// id is the report's id: the same for the same folder, so a crash found
// twice (by two boxes, or again at the next start) is sent once.
func (f *crashFolder) id() string {
	h := sha256.Sum256([]byte(fmt.Sprintf("crash\x00%s\x00%d\x00%d", strings.ToLower(filepath.Clean(f.dir)), f.mod.UnixNano(), f.size)))
	return hex.EncodeToString(h[:16])
}

func randomID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		h := sha256.Sum256([]byte(time.Now().String()))
		return hex.EncodeToString(h[:16])
	}
	return hex.EncodeToString(b)
}

// findCrashFolder is the newest BlizzardError folder whose Crash.txt was
// written during the run by the game in the run's server folder. It looks in
// each temp folder and, in case the game was told to keep them there, in the
// server folder.
func findCrashFolder(r Run) *crashFolder {
	var best *crashFolder
	from, to := r.Start.Add(-slack), r.End.Add(slack)

	roots := append(append([]string{}, r.TempDirs...), r.ServerDir)
	for _, root := range roots {
		if root == "" {
			continue
		}
		parent := filepath.Join(root, "BlizzardError")
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := filepath.Join(parent, e.Name())
			info, err := os.Lstat(filepath.Join(dir, "Crash.txt"))
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				continue
			}
			mod := info.ModTime()
			if mod.Before(from) || mod.After(to) {
				continue
			}
			if best != nil && !mod.After(best.mod) {
				continue
			}
			head, err := readHead(filepath.Join(dir, "Crash.txt"), 16<<10)
			if err != nil || !fromServer(string(head), r.ServerDir) {
				continue
			}
			best = &crashFolder{dir: dir, mod: mod, size: info.Size(), logs: folderLogs(dir)}
		}
	}

	return best
}

// fromServer reports whether a Crash.txt is from the game in serverDir, by
// the <Process.Path> line in its header: the folder the exe ran from must be
// the server folder's name. A Crash.txt without the line is taken.
func fromServer(text, serverDir string) bool {
	p := headerValue(text, "<Process.Path>")
	if p == "" || strings.EqualFold(p, "Unknown") {
		return true
	}
	p = strings.ReplaceAll(p, `\`, "/")
	exeDir := path.Base(path.Dir(p))
	return strings.EqualFold(exeDir, filepath.Base(filepath.Clean(serverDir)))
}

// headerValue is the rest of the first line starting with tag.
func headerValue(text, tag string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, tag) {
			return strings.TrimSpace(strings.TrimPrefix(line, tag))
		}
	}
	return ""
}

// folderLogs are the copies of the game's log in a crash folder.
func folderLogs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.Type().IsRegular() && isD2Log(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// isD2Log matches the game's log, D2 then six digits (yymmdd) and .txt.
func isD2Log(name string) bool {
	lower := strings.ToLower(name)
	if len(lower) != len("d2yymmdd.txt") || !strings.HasPrefix(lower, "d2") || !strings.HasSuffix(lower, ".txt") {
		return false
	}
	for _, c := range lower[2:8] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// found is a file in the server folder.
type found struct {
	name string // as the report names it, with forward slashes
	full string
	mod  time.Time
}

// serverFiles are the files in the server folder written between from and
// to: the game's log, any .log at the top (d2gl.log and the like), and those
// the server's patterns match. Newest first, at most maxServerFiles, the
// game's log always first.
func serverFiles(dir string, patterns []string, from, to time.Time) []found {
	if dir == "" {
		return nil
	}
	var all []found
	seen := map[string]bool{}
	take := func(rel string) {
		key := strings.ToLower(rel)
		if seen[key] {
			return
		}
		full := filepath.Join(dir, filepath.FromSlash(rel))
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			return
		}
		if info.ModTime().Before(from) || info.ModTime().After(to) {
			return
		}
		seen[key] = true
		all = append(all, found{name: rel, full: full, mod: info.ModTime()})
	}

	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if !e.Type().IsRegular() {
				continue
			}
			if isD2Log(e.Name()) || strings.EqualFold(filepath.Ext(e.Name()), ".log") {
				take(e.Name())
			}
		}
	}
	for _, pattern := range patterns {
		if paths.CheckPattern(pattern) != nil {
			continue
		}
		sub, name := path.Split(pattern)
		folder := filepath.Join(dir, filepath.FromSlash(sub))
		entries, err := os.ReadDir(folder)
		if err != nil {
			continue
		}
		name = strings.ToLower(name)
		for _, e := range entries {
			if ok, _ := path.Match(name, strings.ToLower(e.Name())); ok && e.Type().IsRegular() {
				take(path.Join(strings.TrimSuffix(sub, "/"), e.Name()))
			}
		}
	}

	sort.SliceStable(all, func(i, j int) bool {
		di, dj := isD2Log(all[i].name), isD2Log(all[j].name)
		if di != dj {
			return di
		}
		return all[i].mod.After(all[j].mod)
	})
	if len(all) > maxServerFiles {
		all = all[:maxServerFiles]
	}
	return all
}

// moduleHashes is the sha256 of each DLL the frames name that is in the
// server folder, so the server can find its symbols. Game.exe is left out:
// the server knows it.
func moduleHashes(dir string, frames []string) map[string]string {
	if dir == "" || len(frames) == 0 {
		return nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	byName := map[string]string{}
	for _, e := range entries {
		if e.Type().IsRegular() {
			byName[strings.ToLower(e.Name())] = e.Name()
		}
	}

	out := map[string]string{}
	for _, f := range frames {
		mod, _, ok := strings.Cut(f, "+")
		if !ok || strings.EqualFold(mod, "Game.exe") || len(out) >= 8 {
			continue
		}
		name, ok := byName[strings.ToLower(mod)]
		if !ok {
			continue
		}
		if _, done := out[name]; done {
			continue
		}
		if sum, err := hashFile(filepath.Join(dir, name)); err == nil {
			out[name] = sum
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > maxModule {
		return "", errors.New("too large")
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// readHead reads up to limit bytes from the start of a file.
func readHead(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, limit))
}

// readTail reads up to limit bytes from the end of a file: a log's newest
// part.
func readTail(p string, limit int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > limit {
		if _, err := f.Seek(info.Size()-limit, io.SeekStart); err != nil {
			return nil, err
		}
	}
	return io.ReadAll(io.LimitReader(f, limit))
}

// isText reports whether data looks like a text file rather than a binary
// one, such as a minidump.
func isText(data []byte) bool {
	n := len(data)
	if n > 4096 {
		n = 4096
	}
	for _, b := range data[:n] {
		if b == 0 {
			return false
		}
	}
	return true
}

// textOf is data as valid UTF-8 without NULs. The game writes its files in
// the system code page; bytes that aren't UTF-8 become U+FFFD.
func textOf(data []byte) string {
	s := strings.ReplaceAll(string(data), "\x00", "")
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "�")
	}
	return s
}

// clipHead cuts s to at most n bytes, at a line end where it can.
func clipHead(s string, n int) string {
	if len(s) <= n {
		return s
	}
	s = s[:n]
	if i := strings.LastIndexByte(s, '\n'); i > n/2 {
		s = s[:i+1]
	}
	return strings.ToValidUTF8(s, "") + "\n[cut]\n"
}

// oneLine is s's first line, at most n bytes.
func oneLine(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if len(s) > n {
		s = strings.ToValidUTF8(s[:n], "")
	}
	return s
}
