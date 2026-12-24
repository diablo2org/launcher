package perflog

import (
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Run is one run of a D2R client the launcher started, whose log hasn't been
// dealt with yet. It ties a log to the server it was played on: a log that is
// no run's is never sent.
type Run struct {
	Key    int64  `json:"key"`
	Server string `json:"server"`
	// Service is the server's login service (auth.url) when it was played,
	// the only place its log may go.
	Service string `json:"service"`
	// Account is who played.
	Account string `json:"account"`
	// Client is the program the launcher started.
	Client string    `json:"client"`
	Start  time.Time `json:"start"`
	// End is when the run ended, if the launcher saw it.
	End time.Time `json:"end,omitzero"`
	// NoSend is a run whose log is never sent, noted only to keep it from
	// being taken for another's.
	NoSend bool `json:"noSend,omitempty"`
	// Mixed is a run that began while another server's client may have been
	// naming its own log.
	Mixed bool `json:"mixed,omitempty"`
	// Tries counts the times the log was sent without being taken.
	Tries int `json:"tries,omitempty"`
}

// Journal remembers, in the launcher's data folder, the runs whose logs are
// still to be sent, the logs that were, and the servers not to ask for now.
// Nothing is written until there is something to keep.
type Journal struct {
	file string
	mu   sync.Mutex
}

type journal struct {
	Runs []Run `json:"runs,omitempty"`
	// Sent holds the logs sent, or given up on, by ID.
	Sent map[string]time.Time `json:"sent,omitempty"`
	// Paused holds, by login service, until when nothing is sent there.
	Paused map[string]time.Time `json:"paused,omitempty"`
}

const (
	keepRuns = 50
	keepSent = 200
	// sentFor is far longer than a run waits to be sent.
	sentFor = 60 * 24 * time.Hour
)

// OpenJournal keeps its file in dir.
func OpenJournal(dir string) *Journal {
	return &Journal{file: filepath.Join(dir, "journal.json")}
}

func (j *Journal) load() journal {
	var d journal
	if data, err := os.ReadFile(j.file); err == nil {
		if err := json.Unmarshal(data, &d); err != nil {
			slog.Warn("performance logs: the journal can't be read, starting again", "err", err)
			d = journal{}
		}
	}
	return d
}

func (j *Journal) change(f func(d *journal)) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	d := j.load()
	f(&d)
	data, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(j.file), 0o755); err != nil {
		return err
	}
	tmp := j.file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, j.file); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

func (j *Journal) read() journal {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.load()
}

// Add remembers a run that has started, and returns its key. The oldest run is
// forgotten when there are too many.
func (j *Journal) Add(r Run) (int64, error) {
	err := j.change(func(d *journal) {
		for _, x := range d.Runs {
			r.Key = max(r.Key, x.Key)
		}
		r.Key++
		first, _ := r.naming()
		for i := range d.Runs {
			x := &d.Runs[i]
			if _, last := x.naming(); x.Server != r.Server && !last.Before(first) {
				x.Mixed, r.Mixed = true, true
			}
		}
		// One that isn't sent matters only while it could be mistaken.
		d.Runs = slices.DeleteFunc(d.Runs, func(x Run) bool {
			_, last := x.naming()
			return x.NoSend && last.Before(first)
		})
		d.Runs = append(d.Runs, r)
		if n := len(d.Runs) - keepRuns; n > 0 {
			d.Runs = d.Runs[n:]
		}
	})
	return r.Key, err
}

// Update changes the run with this key, if it is still there.
func (j *Journal) Update(key int64, f func(r *Run)) error {
	return j.change(func(d *journal) {
		for i := range d.Runs {
			if d.Runs[i].Key == key {
				f(&d.Runs[i])
			}
		}
	})
}

// Forget drops the run with this key: its log is never sent after this.
func (j *Journal) Forget(key int64) error {
	return j.change(func(d *journal) { d.forget(key) })
}

func (d *journal) forget(key int64) {
	kept := d.Runs[:0]
	for _, r := range d.Runs {
		if r.Key != key {
			kept = append(kept, r)
		}
	}
	d.Runs = kept
}

// SendNone has none of the runs so far sent.
func (j *Journal) SendNone() error {
	return j.change(func(d *journal) {
		for i := range d.Runs {
			d.Runs[i].NoSend = true
		}
	})
}

// Runs are the runs whose logs are still to be sent, oldest first.
func (j *Journal) Runs() []Run {
	return slices.DeleteFunc(j.read().Runs, func(r Run) bool { return r.NoSend })
}

// Sent reports whether the log with this ID was sent, or given up on.
func (j *Journal) Sent(id string) bool {
	_, ok := j.read().Sent[id]
	return ok
}

// Done remembers that the log with this ID was sent, or given up on, and
// forgets its run, in one write.
func (j *Journal) Done(key int64, id string) error {
	return j.change(func(d *journal) {
		d.forget(key)
		if d.Sent == nil {
			d.Sent = map[string]time.Time{}
		}
		now := time.Now()
		d.Sent[id] = now
		oldest := id
		for k, t := range d.Sent {
			if now.Sub(t) > sentFor {
				delete(d.Sent, k)
			} else if t.Before(d.Sent[oldest]) {
				oldest = k
			}
		}
		if len(d.Sent) > keepSent {
			delete(d.Sent, oldest)
		}
	})
}

// Pause stops anything being sent to a login service until then.
func (j *Journal) Pause(service string, until time.Time) error {
	return j.change(func(d *journal) {
		if d.Paused == nil {
			d.Paused = map[string]time.Time{}
		}
		for k, t := range d.Paused {
			if time.Now().After(t) {
				delete(d.Paused, k)
			}
		}
		d.Paused[service] = until
	})
}

// PausedUntil is until when nothing is sent to a login service; it is in the
// past when something may be.
func (j *Journal) PausedUntil(service string) time.Time { return j.read().Paused[service] }
