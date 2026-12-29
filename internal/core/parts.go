package core

import (
	"context"
	"log/slog"
	"maps"
	gosync "sync"
	"time"

	"github.com/diablo2org/launcher/internal/install"
	"github.com/diablo2org/launcher/internal/logs"
	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/sync"
)

// Pick is one tick or untick of an optional part, in the order the player
// made them. Version is "" for off.
type Pick struct {
	Component string `json:"component"`
	Version   string `json:"version"`
}

// PartsRequest asks what a server's first install would bring.
type PartsRequest struct {
	// Picks are the player's changes so far. They aren't saved.
	Picks []Pick `json:"picks"`
	// Refresh reads the manifests again, rather than using the ones read
	// last time, which keeps a tick from waiting for the network.
	Refresh bool `json:"refresh"`
	// NewFolder is set when Diablo II is about to be installed in a new
	// folder, so files in the current one don't make the download smaller.
	NewFolder bool `json:"newFolder"`
}

// Parts is what a server's first install would bring: its optional parts, and
// the total with the required ones.
type Parts struct {
	// Installed is set for a server already in the Diablo II folder, which
	// has nothing to ask.
	Installed bool `json:"installed"`
	// Optional are the parts the player can leave out, in the profile's
	// order.
	Optional []Part `json:"optional"`
	// Bytes is the whole download with what is on now. Unknown is set when
	// the size of something in it couldn't be read, and is then left out.
	Bytes   int64 `json:"bytes"`
	Unknown bool  `json:"unknown"`
}

// Part is one optional component.
type Part struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Kind string `json:"kind"`
	On   bool   `json:"on"`
	// Version is the one that is on, or that ticking it turns on.
	Version string `json:"version"`
	// Bytes is its download, unless Unknown.
	Bytes   int64 `json:"bytes"`
	Unknown bool  `json:"unknown"`
	// Conflicts names the parts it can't be used with.
	Conflicts []string `json:"conflicts"`
}

// partsTimeout is how long reading manifests for their sizes may take. The
// player can install without knowing them.
const partsTimeout = 20 * time.Second

// Parts reports what a server's first install would bring once the player's
// picks are made. Nothing is saved.
func (m *Manager) Parts(ctx context.Context, id string, req PartsRequest) (Parts, error) {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return Parts{}, err
	}

	dir := ""
	if base := m.Base(); base != "" {
		dir = install.ServerDir(base, id)
	}
	out := Parts{Optional: []Part{}, Installed: dir != "" && installed(dir, p)}
	if req.NewFolder {
		dir = ""
	}

	m.mu.Lock()
	srv := *m.state.Server(id)
	srv.Components = maps.Clone(srv.Components)
	m.mu.Unlock()

	saved := enabled(p, &srv, m.preferD2GL)
	if err := makePicks(p, srv.Components, req.Picks); err != nil {
		return Parts{}, err
	}
	on := enabled(p, &srv, m.preferD2GL)

	// Every manifest that can matter: the channel's, each optional part's
	// whether on or not, so a tick shows its size at once, and every version
	// of one on Custom, whose files aren't downloaded.
	version := map[string]string{}
	base := channelOf(p, &srv).Manifest
	urls := []string{base}
	for _, c := range p.Components {
		v := on[c.ID]
		if v == "" {
			v = saved[c.ID]
		}
		if v == "" {
			v = defaultVersion(c)
		}
		version[c.ID] = v
		for _, cv := range c.Versions {
			if v == cv.ID || v == CustomVersion {
				urls = append(urls, cv.Manifest)
			}
		}
	}
	manifests := m.partManifests(ctx, id, p, urls, req.Refresh)

	custom := customFiles(p, on, func(u string) *spec.Manifest { return manifests[u] })
	cache := m.hashCache(id)
	size := func(mf *spec.Manifest) (int64, error) {
		mf = without(mf, custom)
		if dir == "" {
			return downloadSize(mf), nil
		}
		plan, err := sync.PlanManifest(dir, mf, cache)
		if err != nil {
			return 0, err
		}
		return plan.Bytes, nil
	}

	var layers []layer
	add := func(mf *spec.Manifest) {
		if mf == nil {
			out.Unknown = true
			return
		}
		layers = append(layers, layer{manifest: mf})
	}
	add(manifests[base])

	for _, c := range p.Components {
		var mf *spec.Manifest
		if v := version[c.ID]; v != CustomVersion {
			// A version gone from the profile has no URL, so no size: the
			// install itself says what is wrong.
			u, _ := componentManifestURL(p, c.ID, v)
			mf = manifests[u]
			if on[c.ID] != "" {
				add(mf)
			}
		}
		if c.Required {
			continue
		}

		part := Part{ID: c.ID, Name: c.Name, Kind: c.Kind, On: on[c.ID] != "", Version: version[c.ID], Conflicts: []string{}}
		for _, other := range p.Components {
			if conflicts(p, c.ID, other.ID) {
				part.Conflicts = append(part.Conflicts, other.Name)
			}
		}
		switch {
		case part.Version == CustomVersion:
		case mf == nil:
			part.Unknown = true
		default:
			if part.Bytes, err = size(mf); err != nil {
				return Parts{}, err
			}
		}
		out.Optional = append(out.Optional, part)
	}

	if out.Bytes, err = size(merge(layers)); err != nil {
		return Parts{}, err
	}
	return out, nil
}

// SetParts saves the player's picks from the first install's list, as
// SetComponent would. A part that ends up as it already was isn't touched, so
// one following the server's default goes on following it.
func (m *Manager) SetParts(ctx context.Context, id string, picks []Pick) error {
	p, err := m.Profile(ctx, id)
	if err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	srv := m.state.Server(id)
	next := *srv
	next.Components = maps.Clone(srv.Components)
	if err := makePicks(p, next.Components, picks); err != nil {
		return err
	}
	want := enabled(p, &next, m.preferD2GL)

	// Setting one can bring another back, such as a default that only the
	// preferred renderer kept off, so go round again until all are as shown.
	next.Components = maps.Clone(srv.Components)
	for range len(p.Components) + 1 {
		// Off first, so nothing is turned on beside what it conflicts with.
		for _, off := range []bool{true, false} {
			for _, c := range p.Components {
				v := want[c.ID]
				if (v == "") == off && enabled(p, &next, m.preferD2GL)[c.ID] != v {
					choose(p, next.Components, c.ID, v)
				}
			}
		}
	}

	if maps.Equal(next.Components, srv.Components) {
		return nil
	}
	srv.Components = next.Components
	m.dropDue(p, srv)

	return m.save()
}

// makePicks makes the player's picks in chosen, a copy of their saved
// choices, one after another as if each had been made in settings.
func makePicks(p *spec.Profile, chosen map[string]string, picks []Pick) error {
	for _, pick := range picks {
		if err := canChoose(p, pick.Component, pick.Version); err != nil {
			return err
		}
		choose(p, chosen, pick.Component, pick.Version)
	}

	return nil
}

// partManifests reads manifests, several at once, reusing the ones read last
// time unless refresh is set. One that can't be read is left out, and tried
// again on the next refresh.
func (m *Manager) partManifests(ctx context.Context, id string, p *spec.Profile, urls []string, refresh bool) map[string]*spec.Manifest {
	m.mu.Lock()
	have := m.partSizes[id]
	m.mu.Unlock()

	out := map[string]*spec.Manifest{}
	var todo []string
	for _, u := range urls {
		mf, known := have[u]
		if refresh || !known {
			todo = append(todo, u)
			continue
		}
		out[u] = mf
	}
	if len(todo) == 0 {
		return out
	}

	ctx, cancel := context.WithTimeout(ctx, partsTimeout)
	defer cancel()

	var (
		mu gosync.Mutex
		wg gosync.WaitGroup
	)
	for _, u := range todo {
		wg.Add(1)
		go func() {
			defer wg.Done()
			mf, err := m.manifest(ctx, id, p, u)
			if err != nil {
				slog.Warn("part size", "server", id, "url", logs.RedactURLs(u), "err", logs.RedactURLs(err.Error()))
				mf = nil
			}
			mu.Lock()
			out[u] = mf
			mu.Unlock()
		}()
	}
	wg.Wait()

	// Whole and new each time, so a map handed out earlier never changes.
	all := maps.Clone(have)
	if all == nil {
		all = map[string]*spec.Manifest{}
	}
	maps.Copy(all, out)
	m.mu.Lock()
	m.partSizes[id] = all
	m.mu.Unlock()

	return out
}

// downloadSize is what a manifest downloads into an empty folder.
func downloadSize(mf *spec.Manifest) int64 {
	var n int64
	for _, f := range mf.Files {
		if f.FileMode() != spec.ModeDelete {
			n += f.Size
		}
	}

	return n
}
