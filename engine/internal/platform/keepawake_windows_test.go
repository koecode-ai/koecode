// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// systemExecutionState is the machine's execution state as the power
// manager sees it (CallNtPowerInformation's SystemExecutionState): the
// flags every thread holds, together.
func systemExecutionState(t *testing.T) uint32 {
	t.Helper()
	const systemExecutionStateLevel = 16
	var state uint32
	r, _, _ := windows.NewLazySystemDLL("powrprof.dll").NewProc("CallNtPowerInformation").Call(
		systemExecutionStateLevel, 0, 0, uintptr(unsafe.Pointer(&state)), unsafe.Sizeof(state))
	if r != 0 {
		t.Fatalf("CallNtPowerInformation: status %#x", r)
	}
	return state
}

// On Windows the engine holds the machine awake itself, with no process,
// and lets it go.
func TestKeepAwakeHoldsTheMachineOnWindows(t *testing.T) {
	k := NewKeepAwake(discardLog())
	if k.hold == nil {
		t.Fatal("no hold on Windows")
	}
	k.Set(true)
	if !k.Active() || k.cmd != nil {
		t.Fatalf("active %v, inhibitor %v: want the hold and no process", k.Active(), k.cmd)
	}
	if s := systemExecutionState(t); s&esSystemRequired == 0 {
		t.Fatalf("execution state %#x without ES_SYSTEM_REQUIRED while held", s)
	}
	k.Set(true) // idempotent
	k.Set(false)
	if k.Active() {
		t.Fatal("still held after Set(false)")
	}
	k.Close()
}

// The computer's name is the one it was given, whatever %COMPUTERNAME%
// says.
func TestFriendlyNameOnWindows(t *testing.T) {
	t.Setenv("COMPUTERNAME", "SOMETHING-ELSE")
	if n := friendlyName(); n == "" || n == "SOMETHING-ELSE" {
		t.Fatalf("friendlyName() = %q", n)
	}
}
