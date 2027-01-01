//go:build !linux

package webkitenv

// ApplyExplicitSyncWorkaround is a no-op outside Linux.
func ApplyExplicitSyncWorkaround() {}
