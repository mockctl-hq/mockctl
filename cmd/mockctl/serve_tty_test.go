package main

import "testing"

func TestServe_TTY_PanicRecovery_TerminalRestore(t *testing.T) {
	restored := false
	var recovered any

	func() {
		defer func() { recovered = recover() }()
		func() {
			defer recoverTTYPanic(nil, func() { restored = true })
			panic("simulated handler panic")
		}()
	}()

	if !restored {
		t.Error("expected terminal restore hook to run before panic propagated")
	}
	if recovered == nil {
		t.Error("expected panic to bubble up after restoration")
	}
}
