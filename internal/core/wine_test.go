package core

import (
	"reflect"
	"testing"

	"github.com/diablo2org/launcher/internal/spec"
	"github.com/diablo2org/launcher/internal/store"
)

func rendererProfile() *spec.Profile {
	return &spec.Profile{Components: []spec.Component{
		{ID: "maphack", Kind: "bh", Default: "1.9.9", Versions: []spec.ComponentVersion{{ID: "1.9.9"}}},
		{ID: "hd", Default: "3.0", Versions: []spec.ComponentVersion{{ID: "3.0"}}, Conflicts: []string{"d2gl"}},
		{ID: "d2gl", Kind: "d2gl", Versions: []spec.ComponentVersion{{ID: "1.3.3"}, {ID: "1.3.2"}}, Conflicts: []string{"hd"}},
	}}
}

func TestEnabledPrefersD2GL(t *testing.T) {
	p := rendererProfile()
	tests := []struct {
		name   string
		chosen map[string]string
		prefer bool
		want   map[string]string
	}{
		{"native: defaults as they are", nil, false,
			map[string]string{"maphack": "1.9.9", "hd": "3.0"}},
		{"Wine: d2gl's newest, a default-only conflict off", nil, true,
			map[string]string{"maphack": "1.9.9", "d2gl": "1.3.3"}},
		{"Wine: the player turned d2gl off", map[string]string{"d2gl": ""}, true,
			map[string]string{"maphack": "1.9.9", "hd": "3.0"}},
		{"Wine: the player chose hd", map[string]string{"hd": "3.0"}, true,
			map[string]string{"maphack": "1.9.9", "hd": "3.0"}},
		{"Wine: the player's own d2gl version", map[string]string{"d2gl": "1.3.2", "hd": ""}, true,
			map[string]string{"maphack": "1.9.9", "d2gl": "1.3.2"}},
	}
	for _, tt := range tests {
		srv := &store.Server{Components: map[string]string{}}
		for k, v := range tt.chosen {
			srv.Components[k] = v
		}
		if got := enabled(p, srv, tt.prefer); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestWineStatusNative(t *testing.T) {
	h := newHarness(t)
	if s := h.m.WineStatus(t.Context()); s.Needed || s.Ready {
		t.Errorf("no Wine host, but %+v", s)
	}
	if err := h.m.SetupWine(t.Context(), nil); err != nil {
		t.Errorf("SetupWine with no Wine host: %v", err)
	}
}

func TestWineTrace(t *testing.T) {
	h := newHarness(t)
	if h.m.WineTrace() {
		t.Fatal("Wine trace is on by default")
	}
	if err := h.m.SetWineTrace(true); err != nil {
		t.Fatal(err)
	}
	if !h.m.WineTrace() {
		t.Error("Wine trace didn't turn on")
	}
	if st, _ := h.store.Load(); !st.WineTrace {
		t.Error("the setting wasn't saved")
	}
	if err := h.m.SetWineTrace(false); err != nil {
		t.Fatal(err)
	}
	if st, _ := h.store.Load(); st.WineTrace {
		t.Error("turning it off wasn't saved")
	}
}

func TestTurnOffConflicts(t *testing.T) {
	p := rendererProfile()
	tests := []struct {
		name          string
		chosen        map[string]string
		comp, version string
		want          map[string]string
	}{
		{"a shipped version turns the conflict off", map[string]string{"hd": "3.0"}, "d2gl", "1.3.3",
			map[string]string{"hd": "", "d2gl": "1.3.3"}},
		{"Custom turns nothing off", map[string]string{"hd": "custom"}, "d2gl", "custom",
			map[string]string{"hd": "custom", "d2gl": "custom"}},
		{"Custom on one side, shipped on the other", map[string]string{"hd": "3.0"}, "d2gl", "custom",
			map[string]string{"hd": "3.0", "d2gl": "custom"}},
		{"a Custom component stays on", map[string]string{"hd": "custom"}, "d2gl", "1.3.3",
			map[string]string{"hd": "custom", "d2gl": "1.3.3"}},
		{"turning off touches nothing", map[string]string{"hd": "3.0"}, "d2gl", "",
			map[string]string{"hd": "3.0", "d2gl": ""}},
	}
	for _, tt := range tests {
		got := map[string]string{}
		for k, v := range tt.chosen {
			got[k] = v
		}
		got[tt.comp] = tt.version
		turnOffConflicts(p, got, tt.comp, tt.version)
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: %v, want %v", tt.name, got, tt.want)
		}
	}
}
