// Package perflog finds the performance logs a server's Diablo II:
// Resurrected client leaves on the player's PC, and makes one ready to send
// to that server (docs/SPEC.md section 7.3).
//
// The client writes a text file per run, perf-logs\<YYYYMMDD-HHMMSS>-<process
// id>.txt in its settings folder, with .part after it while it runs and when
// it crashed. Every server's client writes to the same folder, and the process
// is not the one the launcher started: the client starts itself again. So a
// file is tied to a server by when the launcher started that server's client,
// and by the program it names; when two could be meant, neither is taken.
// This package only reads those files; sending them, and deciding whether to,
// is the caller's.
package perflog

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// What a server takes: the log gzipped, and unpacked.
const (
	MaxPacked = 4 << 20
	MaxText   = 24 << 20
)

// maxLine is the longest line kept; the client's longest are a few KB.
const maxLine = 256 << 10

var (
	// ErrTooBig is a log larger than a server takes.
	ErrTooBig = errors.New("the log is larger than the server takes")
	// ErrNotLog is a file that doesn't start as the client's log does.
	ErrNotLog = errors.New("not a performance log")
	// ErrAmbiguous is a run more than one file could be the log of, or that
	// began as another server's client did.
	ErrAmbiguous = errors.New("more than one log could be this run's")
	// ErrOther is a log from the time of the run, but not by its client.
	ErrOther = errors.New("the log there is another client's")
)

// Folder is where the client keeps its logs: in its settings folder, which is
// .d2r-client in the player's own unless D2R_SETTINGS_DIR, which the client
// gets from the launcher's environment, names another.
func Folder() string {
	if dir := os.Getenv("D2R_SETTINGS_DIR"); dir != "" {
		return filepath.Join(dir, "perf-logs")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".d2r-client", "perf-logs")
}

const (
	stamp = "20060102-150405"
	part  = ".part"
	// startWithin is how long after its start a client may name its log. It
	// does so at once, but a virus scanner can hold up a new program.
	startWithin = 2 * time.Minute
	// endWithin is how long after its end a log can last have been written.
	endWithin = 15 * time.Second
)

var fileName = regexp.MustCompile(`^(\d{8}-\d{6})-\d{1,10}\.txt(\.part)?$`)

// naming is the time in which the run's client named its log.
func (r Run) naming() (first, last time.Time) {
	last = r.Start.Add(startWithin)
	if !r.End.IsZero() && r.End.Before(last) {
		last = r.End
	}
	// Names are in whole seconds.
	return r.Start.Truncate(time.Second), last
}

// Find is the log in dir of a run: named, in UTC, as the run began, last
// written while it went on, and of the run's program. It returns "" when there
// is none. A finished log is preferred to the same run's unfinished one.
func Find(dir string, r Run) (string, error) {
	if r.Mixed {
		return "", ErrAmbiguous
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}

	first, last := r.naming()
	found := ""
	var written time.Time
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if m == nil || !e.Type().IsRegular() {
			continue
		}
		named, err := time.ParseInLocation(stamp, m[1], time.UTC)
		if err != nil || named.Before(first) || named.After(last) {
			continue
		}
		switch {
		case found == "" || found == e.Name()+part:
			fi, err := e.Info()
			if err != nil {
				return "", err
			}
			found, written = e.Name(), fi.ModTime()
		case e.Name() == found+part:
		default:
			return "", ErrAmbiguous
		}
	}
	if found == "" {
		return "", nil
	}
	path := filepath.Join(dir, found)
	if written.Before(first) || (!r.End.IsZero() && written.After(r.End.Add(endWithin))) {
		return "", ErrOther
	}
	program, err := programOf(path)
	if err != nil {
		return "", err
	}
	if !r.started(program) {
		return "", ErrOther
	}
	return path, nil
}

// programOf is the program the log's first line names, or "" when it has no
// such line.
func programOf(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	head := make([]byte, 8<<10)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	line, _, _ := strings.Cut(strings.TrimLeft(string(head[:n]), "\r\n"), "\n")
	_, line, _ = strings.Cut(line, "] run: ")
	_, line, _ = strings.Cut(line, " commit ")
	_, line, _ = strings.Cut(line, ", ")
	at := strings.LastIndex(line, " (perf-log")
	if at < 0 {
		return "", nil
	}
	return line[:at], nil
}

// started reports whether program, as a log names it, is the run's client: in
// its own folder, or through the one folder every client is started again
// through, %LOCALAPPDATA%\d2r-client\app.
func (r Run) started(program string) bool {
	norm := func(p string) string {
		return strings.TrimPrefix(strings.ToLower(strings.ReplaceAll(p, "/", `\`)), `\\?\`)
	}
	client := norm(r.Client)
	program = norm(program)
	if strings.HasSuffix(program, `\d2r-client\app\`+client[strings.LastIndexByte(client, '\\')+1:]) {
		return true
	}
	// The client leaves the player's folder and name out of the path.
	home, _ := os.UserHomeDir()
	program = strings.ReplaceAll(program, "%userprofile%", norm(home))
	program = strings.ReplaceAll(program, "%username%", strings.ToLower(os.Getenv("USERNAME")))
	return program == client
}

// ID is what a log is remembered by: its name, whether it was finished or not.
func ID(path string) string {
	return strings.TrimSuffix(filepath.Base(path), part)
}

// Pack reads the log at path, takes the player's details out of it (Scrubber)
// and gzips it. It holds no more than the result in memory, and stops when ctx
// ends.
func Pack(ctx context.Context, path string, s *Scrubber) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return nil, err
	} else if fi.Size() > MaxText {
		return nil, ErrTooBig
	}

	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	in := bufio.NewReaderSize(f, maxLine)
	size, started, tooLong := 0, false, false
	for n := 0; ; n++ {
		if n%256 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if out.Len() > MaxPacked {
				return nil, ErrTooBig
			}
		}
		raw, err := in.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			tooLong = true
			continue
		}
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		// Without its end it is the end of a line too long to keep, or a
		// last line the client was cut off in, which could end anywhere.
		whole := !tooLong && err == nil
		tooLong = false
		if whole && len(bytes.TrimSpace(raw)) > 0 {
			line := string(raw)
			if !started {
				if !strings.Contains(line, "] run: ") {
					return nil, ErrNotLog
				}
				started = true
			}
			if line, ok := s.Line(line); ok {
				if size += len(line); size > MaxText {
					return nil, ErrTooBig
				}
				if _, err := io.WriteString(zw, line); err != nil {
					return nil, err
				}
			}
		}
		if err != nil {
			break
		}
	}
	if !started {
		return nil, ErrNotLog
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	if out.Len() > MaxPacked {
		return nil, ErrTooBig
	}
	return out.Bytes(), nil
}
