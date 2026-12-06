package main

import "testing"

func TestKwinDecorates(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want bool
	}{
		{"Plasma Wayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}, true},
		{"Plasma Wayland, session type only", map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}, true},
		{"Plasma Wayland, GDK_BACKEND=wayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "GDK_BACKEND": "wayland,x11", "XDG_CURRENT_DESKTOP": "KDE"}, true},
		{"Plasma Wayland, desktop list", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_CURRENT_DESKTOP": "plasma:kde"}, true},
		{"Plasma Wayland, GTK on XWayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "GDK_BACKEND": "x11", "XDG_CURRENT_DESKTOP": "KDE"}, false},
		{"Plasma X11", map[string]string{"XDG_SESSION_TYPE": "x11", "XDG_CURRENT_DESKTOP": "KDE"}, false},
		{"GNOME Wayland", map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "ubuntu:GNOME"}, false},
		{"nothing set", map[string]string{}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := kwinDecorates(func(k string) string { return tt.env[k] }); got != tt.want {
				t.Errorf("kwinDecorates = %v, want %v", got, tt.want)
			}
		})
	}
}
