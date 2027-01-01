//go:build linux

package webkitenv

/*
#cgo pkg-config: gtk4 webkitgtk-6.0
#include <gtk/gtk.h>
#include <webkit/webkit.h>
*/
import "C"

import (
	"os"
	"strings"
)

const (
	// EnvDisableDMABufRenderer controls WebKitGTK's DMA-BUF accelerated renderer.
	EnvDisableDMABufRenderer = "WEBKIT_DISABLE_DMABUF_RENDERER"
	// EnvDisableExplicitSync controls NVIDIA's Wayland explicit sync path.
	EnvDisableExplicitSync = "__NV_DISABLE_EXPLICIT_SYNC"
)

// Version represents a semantic major.minor.micro library version.
type Version struct {
	Major uint
	Minor uint
	Micro uint
}

// AtLeast reports whether v is greater than or equal to major.minor.micro.
func (v Version) AtLeast(major, minor, micro uint) bool {
	if v.Major != major {
		return v.Major > major
	}
	if v.Minor != minor {
		return v.Minor > minor
	}
	return v.Micro >= micro
}

// init runs before wails/v3/pkg/application.init() because this package has no
// Wails dependency, is imported by both main and internal/guiapp, and its
// import path sorts before github.com/wailsapp/wails.
//
// Wails v3 sets WEBKIT_DISABLE_DMABUF_RENDERER=1 whenever an NVIDIA GPU renders
// (primarily to prevent X11 blank windows, wails#4985). On Wayland with GTK4 +
// WebKitGTK 6.0, disabling the DMA-BUF renderer forces WebKit into pure CPU
// software rendering, making HiDPI / animated UIs very sluggish.
//
// Keep DMA-BUF enabled on Wayland unless the user explicitly configured
// WEBKIT_DISABLE_DMABUF_RENDERER. Leave X11 untouched so Wails's NVIDIA X11
// workaround continues to apply.
func init() {
	applyWaylandDMABufDefault(os.LookupEnv, os.Setenv, hasNVIDIAModule)
}

// ApplyExplicitSyncWorkaround disables NVIDIA Wayland explicit sync only on
// older GTK4 / WebKitGTK stacks (or explicit GL/NGL GSK overrides) where
// WebKitGTK can commit without an acquire point and trigger Wayland Error 71.
//
// Call this after starting the non-GPU core service so the workaround does not
// leak into child daemons.
func ApplyExplicitSyncWorkaround() {
	applyExplicitSyncWorkaround(
		os.LookupEnv,
		os.Setenv,
		hasNVIDIAModule,
		runtimeGTKVersion(),
		runtimeWebKitVersion(),
	)
}

func hasNVIDIAModule() bool {
	_, err := os.Stat("/sys/module/nvidia")
	return err == nil
}

func runtimeGTKVersion() Version {
	return Version{
		Major: uint(C.gtk_get_major_version()),
		Minor: uint(C.gtk_get_minor_version()),
		Micro: uint(C.gtk_get_micro_version()),
	}
}

func runtimeWebKitVersion() Version {
	return Version{
		Major: uint(C.webkit_get_major_version()),
		Minor: uint(C.webkit_get_minor_version()),
		Micro: uint(C.webkit_get_micro_version()),
	}
}

func isWaylandSession(lookupEnv func(string) (string, bool)) bool {
	if backend, ok := lookupEnv("GDK_BACKEND"); ok {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(backend)), "x11") {
			return false
		}
	}
	if v, ok := lookupEnv("WAYLAND_DISPLAY"); ok && v != "" {
		return true
	}
	if v, ok := lookupEnv("XDG_SESSION_TYPE"); ok && strings.EqualFold(strings.TrimSpace(v), "wayland") {
		return true
	}
	return false
}

func applyWaylandDMABufDefault(
	lookupEnv func(string) (string, bool),
	setenv func(string, string) error,
	hasNVIDIA func() bool,
) bool {
	if !isWaylandSession(lookupEnv) || !hasNVIDIA() {
		return false
	}
	if v, ok := lookupEnv(EnvDisableDMABufRenderer); ok && v != "" {
		return false
	}
	return setenv(EnvDisableDMABufRenderer, "0") == nil
}

func needsExplicitSyncWorkaround(
	lookupEnv func(string) (string, bool),
	hasNVIDIA func() bool,
	gtkVer Version,
	webkitVer Version,
) bool {
	if !isWaylandSession(lookupEnv) || !hasNVIDIA() {
		return false
	}
	if _, configured := lookupEnv(EnvDisableExplicitSync); configured {
		return false
	}
	// If the user explicitly forced GTK4 onto an EGL/GL GSK renderer rather than
	// the default Vulkan renderer (GTK 4.16+), keep the explicit-sync workaround.
	if gsk, ok := lookupEnv("GSK_RENDERER"); ok {
		switch strings.ToLower(strings.TrimSpace(gsk)) {
		case "gl", "ngl":
			return true
		}
	}
	// GTK 4.16+ defaults to Vulkan WSI and WebKitGTK 2.54.3+ includes upstream
	// Wayland explicit-sync fixes; disabling explicit sync there is unnecessary
	// and can disturb Vulkan/Wayland frame presentation timing.
	return !(gtkVer.AtLeast(4, 16, 0) && webkitVer.AtLeast(2, 54, 3))
}

func applyExplicitSyncWorkaround(
	lookupEnv func(string) (string, bool),
	setenv func(string, string) error,
	hasNVIDIA func() bool,
	gtkVer Version,
	webkitVer Version,
) bool {
	if !needsExplicitSyncWorkaround(lookupEnv, hasNVIDIA, gtkVer, webkitVer) {
		return false
	}
	return setenv(EnvDisableExplicitSync, "1") == nil
}
