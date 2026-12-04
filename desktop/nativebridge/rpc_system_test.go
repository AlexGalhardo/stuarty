package nativebridge

import (
	"testing"

	desktopservice "github.com/AlexGalhardo/stuarty/desktop/service"
)

func TestNativeBridgeSystemServiceAndUpdater(t *testing.T) {
	s := unlockSession(t)
	mem := &desktopservice.MemoryRegistrar{}
	s.registrar = mem

	// 1. Default background service settings are off.
	var initial desktopservice.Settings
	callOK(t, s, "desktop.service_get", nil, &initial)
	if initial.KeepRunning || initial.StartAtSignIn {
		t.Fatalf("expected background service off by default, got %+v", initial)
	}

	// 2. Enable KeepRunning + StartAtSignIn via MemoryRegistrar (never touches host registry).
	var saved desktopservice.Settings
	callOK(t, s, "desktop.service_set", desktopservice.Settings{
		KeepRunning:   true,
		StartAtSignIn: true,
		Asked:         true,
	}, &saved)
	if !saved.KeepRunning || !saved.StartAtSignIn || !mem.On {
		t.Fatalf("expected registrar enabled, got %+v (mem.On=%v)", saved, mem.On)
	}

	// 3. Disabling KeepRunning automatically disables StartAtSignIn and unregisters.
	var cleared desktopservice.Settings
	callOK(t, s, "desktop.service_set", desktopservice.Settings{
		KeepRunning:   false,
		StartAtSignIn: true,
		Asked:         true,
	}, &cleared)
	if cleared.StartAtSignIn || mem.On {
		t.Fatalf("expected registrar disabled when KeepRunning=false, got %+v", cleared)
	}

	// 4. Updater status & check perform zero outbound requests when unconfigured.
	var status updateStatusResult
	callOK(t, s, "desktop.update_status", updateCheckRequest{}, &status)
	if status.Version == "" || status.State != "idle" {
		t.Fatalf("unexpected update status: %+v", status)
	}
	var checked updateStatusResult
	callOK(t, s, "desktop.update_check", updateCheckRequest{}, &checked)
	if checked.State != "not_configured" {
		t.Fatalf("expected not_configured on dev build, got %+v", checked)
	}
}
