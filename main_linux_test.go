//go:build linux

package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/TIANLI0/THRM/internal/webkitenv"
)

func TestWebkitEnvInitRunsBeforeWailsOnWaylandNVIDIA(t *testing.T) {
	if os.Getenv("THRM_WEBKITENV_INIT_HELPER") == "1" {
		if got := os.Getenv(webkitenv.EnvDisableDMABufRenderer); got != os.Getenv("THRM_WEBKITENV_EXPECT") {
			t.Fatalf("%s = %q, want %q", webkitenv.EnvDisableDMABufRenderer, got, os.Getenv("THRM_WEBKITENV_EXPECT"))
		}
		return
	}

	if _, err := os.Stat("/sys/module/nvidia"); err != nil {
		t.Skip("NVIDIA kernel module not loaded; skipping live Wails init-order check")
	}

	runSubprocess := func(t *testing.T, extraEnv []string, expect string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run=^TestWebkitEnvInitRunsBeforeWailsOnWaylandNVIDIA$")
		var env []string
		for _, kv := range os.Environ() {
			if strings.HasPrefix(kv, webkitenv.EnvDisableDMABufRenderer+"=") ||
				strings.HasPrefix(kv, "WAYLAND_DISPLAY=") ||
				strings.HasPrefix(kv, "XDG_SESSION_TYPE=") ||
				strings.HasPrefix(kv, "GDK_BACKEND=") {
				continue
			}
			env = append(env, kv)
		}
		env = append(env,
			"THRM_WEBKITENV_INIT_HELPER=1",
			"THRM_WEBKITENV_EXPECT="+expect,
		)
		env = append(env, extraEnv...)
		cmd.Env = env
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("subprocess failed: %v\n%s", err, out)
		}
	}

	t.Run("wayland defaults to dmabuf enabled before wails init", func(t *testing.T) {
		runSubprocess(t, []string{"WAYLAND_DISPLAY=wayland-1", "XDG_SESSION_TYPE=wayland"}, "0")
	})

	t.Run("explicit user override to 1 is preserved", func(t *testing.T) {
		runSubprocess(t, []string{
			"WAYLAND_DISPLAY=wayland-1",
			"XDG_SESSION_TYPE=wayland",
			webkitenv.EnvDisableDMABufRenderer + "=1",
		}, "1")
	})

	t.Run("x11 leaves wails nvidia workaround intact", func(t *testing.T) {
		runSubprocess(t, []string{
			"XDG_SESSION_TYPE=x11",
			"DISPLAY=:0",
		}, "1")
	})
}
