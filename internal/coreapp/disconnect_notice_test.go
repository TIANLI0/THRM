package coreapp

import (
	"sync/atomic"
	"testing"
)

func TestUnexpectedDisconnect(t *testing.T) {
	a := &CoreApp{}
	if !a.unexpectedDisconnect(true) || a.unexpectedDisconnect(false) {
		t.Fatal("notify only on an actual connection loss")
	}
	for _, flag := range []*atomic.Bool{&a.autoReconnectSuppressed, &a.systemSuspended, &a.shutdownInProgress, &a.stopping} {
		flag.Store(true)
		if a.unexpectedDisconnect(true) {
			t.Fatal("unexpected warning during intentional disconnect")
		}
		flag.Store(false)
	}
}
