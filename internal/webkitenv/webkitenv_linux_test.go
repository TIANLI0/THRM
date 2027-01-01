//go:build linux

package webkitenv

import "testing"

func mapEnv(initial map[string]string) (func(string) (string, bool), func(string, string) error, map[string]string) {
	env := make(map[string]string, len(initial))
	for k, v := range initial {
		env[k] = v
	}
	lookup := func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
	set := func(key, val string) error {
		env[key] = val
		return nil
	}
	return lookup, set, env
}

func TestApplyWaylandDMABufDefault(t *testing.T) {
	tests := []struct {
		name      string
		env       map[string]string
		hasNVIDIA bool
		wantSet   bool
		wantVal   string
	}{
		{
			name:      "wayland nvidia unset enables dmabuf",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: true,
			wantSet:   true,
			wantVal:   "0",
		},
		{
			name:      "wayland via xdg session type enables dmabuf",
			env:       map[string]string{"XDG_SESSION_TYPE": "wayland"},
			hasNVIDIA: true,
			wantSet:   true,
			wantVal:   "0",
		},
		{
			name:      "respects user explicit disable",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1", EnvDisableDMABufRenderer: "1"},
			hasNVIDIA: true,
			wantSet:   false,
			wantVal:   "1",
		},
		{
			name:      "respects user explicit enable",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1", EnvDisableDMABufRenderer: "0"},
			hasNVIDIA: true,
			wantSet:   false,
			wantVal:   "0",
		},
		{
			name:      "x11 session untouched so wails workaround applies",
			env:       map[string]string{"XDG_SESSION_TYPE": "x11", "DISPLAY": ":0"},
			hasNVIDIA: true,
			wantSet:   false,
		},
		{
			name:      "forced x11 gdk backend on wayland untouched",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1", "GDK_BACKEND": "x11"},
			hasNVIDIA: true,
			wantSet:   false,
		},
		{
			name:      "non nvidia gpu untouched",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: false,
			wantSet:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lookup, set, env := mapEnv(tc.env)
			gotSet := applyWaylandDMABufDefault(lookup, set, func() bool { return tc.hasNVIDIA })
			if gotSet != tc.wantSet {
				t.Fatalf("applyWaylandDMABufDefault() = %v, want %v", gotSet, tc.wantSet)
			}
			if got := env[EnvDisableDMABufRenderer]; got != tc.wantVal {
				t.Fatalf("%s = %q, want %q", EnvDisableDMABufRenderer, got, tc.wantVal)
			}
		})
	}
}

func TestApplyExplicitSyncWorkaround(t *testing.T) {
	modernGTK := Version{Major: 4, Minor: 24, Micro: 2}
	legacyGTK := Version{Major: 4, Minor: 14, Micro: 2}
	modernWebKit := Version{Major: 2, Minor: 54, Micro: 6}
	boundaryWebKit := Version{Major: 2, Minor: 54, Micro: 3}
	legacyWebKit := Version{Major: 2, Minor: 54, Micro: 2}

	tests := []struct {
		name      string
		env       map[string]string
		hasNVIDIA bool
		gtkVer    Version
		webkitVer Version
		wantSet   bool
		wantVal   string
	}{
		{
			name:      "modern gtk4 and webkitgtk skip workaround",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: true,
			gtkVer:    modernGTK,
			webkitVer: modernWebKit,
			wantSet:   false,
		},
		{
			name:      "exact minimum fixed versions skip workaround",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: true,
			gtkVer:    Version{Major: 4, Minor: 16, Micro: 0},
			webkitVer: boundaryWebKit,
			wantSet:   false,
		},
		{
			name:      "older gtk4 keeps workaround",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: true,
			gtkVer:    legacyGTK,
			webkitVer: modernWebKit,
			wantSet:   true,
			wantVal:   "1",
		},
		{
			name:      "older webkitgtk keeps workaround",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: true,
			gtkVer:    modernGTK,
			webkitVer: legacyWebKit,
			wantSet:   true,
			wantVal:   "1",
		},
		{
			name:      "explicit ngl gsk renderer keeps workaround even on modern versions",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1", "GSK_RENDERER": "ngl"},
			hasNVIDIA: true,
			gtkVer:    modernGTK,
			webkitVer: modernWebKit,
			wantSet:   true,
			wantVal:   "1",
		},
		{
			name:      "respects user explicit zero on older stack",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1", EnvDisableExplicitSync: "0"},
			hasNVIDIA: true,
			gtkVer:    legacyGTK,
			webkitVer: legacyWebKit,
			wantSet:   false,
			wantVal:   "0",
		},
		{
			name:      "x11 untouched",
			env:       map[string]string{"XDG_SESSION_TYPE": "x11"},
			hasNVIDIA: true,
			gtkVer:    legacyGTK,
			webkitVer: legacyWebKit,
			wantSet:   false,
		},
		{
			name:      "non nvidia untouched",
			env:       map[string]string{"WAYLAND_DISPLAY": "wayland-1"},
			hasNVIDIA: false,
			gtkVer:    legacyGTK,
			webkitVer: legacyWebKit,
			wantSet:   false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lookup, set, env := mapEnv(tc.env)
			gotSet := applyExplicitSyncWorkaround(lookup, set, func() bool { return tc.hasNVIDIA }, tc.gtkVer, tc.webkitVer)
			if gotSet != tc.wantSet {
				t.Fatalf("applyExplicitSyncWorkaround() = %v, want %v", gotSet, tc.wantSet)
			}
			if got := env[EnvDisableExplicitSync]; got != tc.wantVal {
				t.Fatalf("%s = %q, want %q", EnvDisableExplicitSync, got, tc.wantVal)
			}
		})
	}
}

func TestRuntimeLibraryVersions(t *testing.T) {
	gtkVer := runtimeGTKVersion()
	if !gtkVer.AtLeast(4, 0, 0) {
		t.Fatalf("unexpected GTK runtime version: %+v", gtkVer)
	}
	webkitVer := runtimeWebKitVersion()
	if !webkitVer.AtLeast(2, 0, 0) {
		t.Fatalf("unexpected WebKitGTK runtime version: %+v", webkitVer)
	}
}
