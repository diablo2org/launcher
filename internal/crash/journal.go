package crash

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"sync"
	"time"
)

// Journal keeps, in the launcher's data folder, what crash reporting has to
// remember between runs: the ids of reports already sent, the boxes started
// whose end the launcher didn't see, and reports waiting to be sent again.
// Nothing is written until there is something to keep.
type Journal struct {
	dir string
	mu  sync.Mutex
}

// Kept limits.
const (
	keepSent    = 500
	sentFor     = 60 * 24 * time.Hour
	keepQueued  = 10
	queuedFor   = 7 * 24 * time.Hour
	keepPending = 50
)

// OpenJournal keeps its files in dir.
func OpenJournal(dir string) *Journal {
	return &Journal{dir: dir}
}

var safeName = regexp.MustCompile(`^[0-9a-f]{16,64}$`)

// Sent reports whether a report with this id was sent already.
func (j *Journal) Sent(id string) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	_, ok := j.loadSent()[id]
	return ok
}

// MarkSent remembers that the report with this id was sent, or given up on.
func (j *Journal) MarkSent(id string) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	sent := j.loadSent()
	now := time.Now().Unix()
	sent[id] = now
	for k, t := range sent {
		if now-t > int64(sentFor/time.Second) {
			delete(sent, k)
		}
	}
	if len(sent) > keepSent {
		ids := make([]string, 0, len(sent))
		for k := range sent {
			ids = append(ids, k)
		}
		sort.Slice(ids, func(a, b int) bool { return sent[ids[a]] < sent[ids[b]] })
		for _, k := range ids[:len(ids)-keepSent] {
			delete(sent, k)
		}
	}
	data, err := json.Marshal(sent)
	if err != nil {
		return err
	}
	return j.write("sent.json", data)
}

func (j *Journal) loadSent() map[string]int64 {
	sent := map[string]int64{}
	if data, err := os.ReadFile(filepath.Join(j.dir, "sent.json")); err == nil {
		json.Unmarshal(data, &sent)
	}
	return sent
}

// Pending is a box started for a server that takes crash reports, whose end
// the launcher hasn't seen yet.
type Pending struct {
	// Key names its file.
	Key       string    `json:"-"`
	Server    string    `json:"server"`
	ServerDir string    `json:"serverDir"`
	Start     time.Time `json:"start"`
}

// AddPending records a box that has started, and returns its key.
func (j *Journal) AddPending(p Pending) (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	key := hex.EncodeToString(b)
	data, err := json.Marshal(p)
	if err != nil {
		return "", err
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	if len(j.list("pending")) >= keepPending {
		return "", errors.New("too many boxes waiting to be checked")
	}
	return key, j.write(filepath.Join("pending", key+".json"), data)
}

// RemovePending forgets a box once its end has been dealt with.
func (j *Journal) RemovePending(key string) {
	if !safeName.MatchString(key) {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	os.Remove(filepath.Join(j.dir, "pending", key+".json"))
}

// Pendings are the boxes whose end no launcher saw, oldest first.
func (j *Journal) Pendings() []Pending {
	j.mu.Lock()
	defer j.mu.Unlock()

	var out []Pending
	for _, key := range j.list("pending") {
		var p Pending
		data, err := os.ReadFile(filepath.Join(j.dir, "pending", key+".json"))
		if err != nil || json.Unmarshal(data, &p) != nil {
			os.Remove(filepath.Join(j.dir, "pending", key+".json"))
			continue
		}
		p.Key = key
		out = append(out, p)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Start.Before(out[b].Start) })
	return out
}

// Queued is a report waiting to be sent again, such as after a 429.
type Queued struct {
	ID     string          `json:"id"`
	Server string          `json:"server"`
	Body   json.RawMessage `json:"body"`
	Queued time.Time       `json:"queued"`
}

// Queue keeps a report to send again later, dropping the oldest beyond
// keepQueued.
func (j *Journal) Queue(q Queued) error {
	if !safeName.MatchString(q.ID) {
		return errors.New("not a report id")
	}
	if q.Queued.IsZero() {
		q.Queued = time.Now()
	}
	data, err := json.Marshal(q)
	if err != nil {
		return err
	}

	j.mu.Lock()
	defer j.mu.Unlock()
	if err := j.write(filepath.Join("queue", q.ID+".json"), data); err != nil {
		return err
	}
	all := j.queued()
	for len(all) > keepQueued {
		os.Remove(filepath.Join(j.dir, "queue", all[0].ID+".json"))
		all = all[1:]
	}
	return nil
}

// Queued are the reports waiting to be sent again, oldest first. Those
// waiting longer than a week are dropped.
func (j *Journal) Queued() []Queued {
	j.mu.Lock()
	defer j.mu.Unlock()
	var out []Queued
	for _, q := range j.queued() {
		if time.Since(q.Queued) > queuedFor {
			os.Remove(filepath.Join(j.dir, "queue", q.ID+".json"))
			continue
		}
		out = append(out, q)
	}
	return out
}

// Unqueue drops a queued report.
func (j *Journal) Unqueue(id string) {
	if !safeName.MatchString(id) {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	os.Remove(filepath.Join(j.dir, "queue", id+".json"))
}

// queued reads the queue, oldest first. j.mu is held.
func (j *Journal) queued() []Queued {
	var out []Queued
	for _, id := range j.list("queue") {
		var q Queued
		data, err := os.ReadFile(filepath.Join(j.dir, "queue", id+".json"))
		if err != nil || json.Unmarshal(data, &q) != nil || q.ID != id {
			os.Remove(filepath.Join(j.dir, "queue", id+".json"))
			continue
		}
		out = append(out, q)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Queued.Before(out[b].Queued) })
	return out
}

// list is the names, without .json, of the files in a sub folder.
func (j *Journal) list(sub string) []string {
	entries, err := os.ReadDir(filepath.Join(j.dir, sub))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if e.Type().IsRegular() && filepath.Ext(name) == ".json" && safeName.MatchString(name[:len(name)-5]) {
			out = append(out, name[:len(name)-5])
		}
	}
	return out
}

// write replaces a file through a temporary one.
func (j *Journal) write(rel string, data []byte) error {
	p := filepath.Join(j.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
