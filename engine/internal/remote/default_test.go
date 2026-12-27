// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"sync/atomic"
	"testing"
	"time"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/wire/koewire"
)

// newDefaultService is a service with no settings file (remote access on by
// default), over the test relay, with a devices store and a pairing flag
// the test moves. It is started.
func newDefaultService(t *testing.T, configDir string) (*Service, *identity.Devices, *atomic.Bool, *tunnelLog) {
	t.Helper()
	devices, _, err := identity.OpenDevices(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	pairing := &atomic.Bool{}
	s := New(Config{
		ConfigDir: configDir,
		StateDir:  t.TempDir(),
		Port:      4100,
		Region:    derptest.Start(t, nil),
		Serve:     acceptUntilClosed,
		Devices:   devices,
		Pairing:   pairing.Load,
		RetryMin:  10 * time.Millisecond,
		RetryMax:  20 * time.Millisecond,
	})
	log := &tunnelLog{}
	log.install(s)
	t.Cleanup(s.Close)
	s.Start()
	return s, devices, pairing, log
}

// assertWaiting checks that s is on by default and waits for a device:
// off, with that reason, and with no node open.
func assertWaiting(t *testing.T, s *Service) {
	t.Helper()
	st := s.Status()
	if !st.Enabled || st.State != koewire.RemoteStateOff || st.Reason == nil || st.Reason.Code != WaitingForDeviceReason().Code {
		t.Fatalf("remote access is %+v, want on, off and waiting for a device", st)
	}
	if s.Node() != nil {
		t.Fatal("a node is open while remote access waits for a device")
	}
}

// On by default, an engine with no device paired opens nothing until a
// pairing begins: it says it waits for a device. A pairing starts the
// tunnel, and a pairing that ends with no device paired takes it down.
func TestDefaultWaitsForAPairing(t *testing.T) {
	s, _, pairing, log := newDefaultService(t, t.TempDir())
	assertWaiting(t, s)
	log.mu.Lock()
	starts := log.starts
	log.mu.Unlock()
	if starts != 0 {
		t.Fatalf("%d tunnel starts with no device paired nor pairing", starts)
	}

	pairing.Store(true)
	s.PairingChanged()
	waitState(t, s, koewire.RemoteStateRunning)

	pairing.Store(false)
	s.PairingChanged()
	waitState(t, s, koewire.RemoteStateOff)
	assertWaiting(t, s)
}

// A device paired keeps the tunnel after the pairing ends; its removal,
// with no other device, puts remote access back to waiting.
func TestDefaultRunsWhileADeviceIsPaired(t *testing.T) {
	s, devices, pairing, _ := newDefaultService(t, t.TempDir())
	pairing.Store(true)
	s.PairingChanged()
	waitState(t, s, koewire.RemoteStateRunning)

	dev, err := devices.Add("phone", []byte("certificate of the phone"), "ios")
	if err != nil {
		t.Fatal(err)
	}
	pairing.Store(false)
	s.PairingChanged()
	if st := s.Status(); st.State != koewire.RemoteStateRunning {
		t.Fatalf("remote access is %s with a device paired, want running", st.State)
	}

	if _, _, err := devices.Remove(dev.ID); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, koewire.RemoteStateOff)
	assertWaiting(t, s)
}

// An engine that has a device paired starts its tunnel at once.
func TestDefaultStartsWithADevicePaired(t *testing.T) {
	devices, _, err := identity.OpenDevices(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devices.Add("phone", []byte("certificate of the phone"), "android"); err != nil {
		t.Fatal(err)
	}
	s := New(Config{
		ConfigDir: t.TempDir(),
		StateDir:  t.TempDir(),
		Port:      4100,
		Region:    derptest.Start(t, nil),
		Serve:     acceptUntilClosed,
		Devices:   devices,
	})
	t.Cleanup(s.Close)
	s.Start()
	waitState(t, s, koewire.RemoteStateRunning)
}

// The user's word rules over the default: turned off, a pairing does not
// start the tunnel (and no reason is told); turned on, it runs with no
// device paired nor pairing.
func TestUsersWordRulesOverTheDefault(t *testing.T) {
	s, _, pairing, _ := newDefaultService(t, t.TempDir())
	if _, _, err := s.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	pairing.Store(true)
	s.PairingChanged()
	if st := s.Status(); st.Enabled || st.State != koewire.RemoteStateOff || st.Reason != nil || s.Node() != nil {
		t.Fatalf("turned off, a pairing left remote access %+v", st)
	}

	pairing.Store(false)
	s.PairingChanged()
	if _, _, err := s.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	waitState(t, s, koewire.RemoteStateRunning)
}

// The user's word is kept: an engine started again with remote access
// turned on runs it with no device paired.
func TestUsersOnIsKeptAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	if err := SaveEnabled(dir, true); err != nil {
		t.Fatal(err)
	}
	s, _, _, _ := newDefaultService(t, dir)
	waitState(t, s, koewire.RemoteStateRunning)
}
