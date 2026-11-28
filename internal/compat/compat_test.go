package compat

import "testing"

func TestWithLayer(t *testing.T) {
	tests := []struct{ in, want string }{
		{"", "~ DisableNXShowUI"},
		{"~ RUNASADMIN", "~ RUNASADMIN DisableNXShowUI"},
		{"~ disablenxshowui", "~ disablenxshowui"},
		{"  WINXPSP3 ", "WINXPSP3 DisableNXShowUI"},
	}
	for _, tt := range tests {
		if got := withLayer(tt.in, noDEP); got != tt.want {
			t.Errorf("withLayer(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	if hasLayer("~ DisableNXShowUIx", noDEP) {
		t.Error("a longer layer name matched")
	}
}
