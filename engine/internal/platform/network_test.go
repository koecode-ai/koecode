// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"log/slog"
	"testing"
	"testing/synctest"
	"time"
)

// fired tells whether ch was closed.
func fired(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestFakeNetwork(t *testing.T) {
	n := NewFakeNetwork(NetOnline)
	s, changed := n.State()
	if s != NetOnline || fired(changed) {
		t.Fatalf("State() = %v, fired %v; want online, waiting", s, fired(changed))
	}
	// The same state again is no change.
	n.Set(NetOnline)
	if fired(changed) {
		t.Fatal("setting the same state woke the waiters")
	}
	n.Set(NetOffline)
	if !fired(changed) {
		t.Fatal("a change did not wake the waiters")
	}
	s, next := n.State()
	if s != NetOffline || fired(next) {
		t.Fatalf("after the change State() = %v, fired %v; want offline, waiting", s, fired(next))
	}
	n.Set(NetUnknown)
	if !fired(next) {
		t.Fatal("going back to unknown did not wake the waiters")
	}
}

func TestUnknownNetwork(t *testing.T) {
	s, changed := UnknownNetwork.State()
	if s != NetUnknown || changed != nil {
		t.Fatalf("UnknownNetwork.State() = %v, %v; want unknown and a nil channel", s, changed)
	}
}

func TestNetStateString(t *testing.T) {
	for s, want := range map[NetState]string{NetUnknown: "unknown", NetOnline: "online", NetOffline: "offline"} {
		if got := s.String(); got != want {
			t.Errorf("%d.String() = %q, want %q", s, got, want)
		}
	}
}

// TestNetworkMonitorReads starts the system's monitor: where this build
// watches the network, the system's first answer (online or offline,
// whatever this machine has) comes within seconds; elsewhere it stays
// unknown. Nothing here changes the machine's network.
func TestNetworkMonitorReads(t *testing.T) {
	m := StartNetwork(slog.New(slog.NewTextHandler(t.Output(), nil)))
	defer m.Close()
	deadline := time.After(10 * time.Second)
	for {
		s, changed := m.State()
		if s != NetUnknown {
			if !networkWatched {
				t.Fatalf("this build has no monitor, yet it read %v", s)
			}
			t.Logf("the system says %v", s)
			return
		}
		if !networkWatched {
			select {
			case <-changed:
				t.Fatal("this build has no monitor, yet its state changed")
			case <-time.After(200 * time.Millisecond):
				return
			}
		}
		select {
		case <-changed:
		case <-deadline:
			t.Fatal("no answer from the system's network monitor in 10 s")
		}
	}
}

// TestNetworkMonitorCloseTwice: Close stops the watch once, and the state
// stays readable after it.
func TestNetworkMonitorCloseTwice(t *testing.T) {
	m := StartNetwork(nil)
	m.Close()
	m.Close()
	m.State()
}

func TestNWPathState(t *testing.T) {
	for status, want := range map[int]NetState{
		0: NetUnknown, // nw_path_status_invalid
		1: NetOnline,  // nw_path_status_satisfied
		2: NetOffline, // nw_path_status_unsatisfied
		3: NetOnline,  // nw_path_status_satisfiable
		4: NetUnknown,
	} {
		if got := NWPathState(status); got != want {
			t.Errorf("NWPathState(%d) = %v, want %v", status, got, want)
		}
	}
}

func TestLinuxNetState(t *testing.T) {
	const (
		unknown = 0
		none    = 1
		portal  = 2
		limited = 3
		full    = 4
	)
	for _, c := range []struct {
		name          string
		nm            uint32
		nmOK          bool
		route, routeK bool
		want          NetState
	}{
		{"NetworkManager full", full, true, true, true, NetOnline},
		{"NetworkManager full, the way out in another table", full, true, false, true, NetOnline},
		{"NetworkManager limited is online", limited, true, false, true, NetOnline},
		{"NetworkManager behind a portal is online", portal, true, false, true, NetOnline},
		{"NetworkManager none and no default route", none, true, false, true, NetOffline},
		{"NetworkManager none, an interface not its own goes out", none, true, true, true, NetOnline},
		{"NetworkManager without a check, a default route", unknown, true, true, true, NetOnline},
		{"NetworkManager without a check, no default route", unknown, true, false, true, NetOffline},
		{"no NetworkManager, a default route", 0, false, true, true, NetOnline},
		{"no NetworkManager, no default route", 0, false, false, true, NetOffline},
		{"no NetworkManager, the table not read", 0, false, false, false, NetUnknown},
		{"NetworkManager none, the table not read", none, true, false, false, NetUnknown},
		{"NetworkManager full, the table not read", full, true, false, false, NetOnline},
	} {
		if got, _ := LinuxNetState(c.nm, c.nmOK, c.route, c.routeK); got != c.want {
			t.Errorf("%s: LinuxNetState = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestConnectivityHintState(t *testing.T) {
	for level, want := range map[uint32]NetState{
		0: NetUnknown, // NetworkConnectivityLevelHintUnknown
		1: NetOffline, // None
		2: NetOnline,  // LocalAccess
		3: NetOnline,  // InternetAccess
		4: NetOnline,  // ConstrainedInternetAccess
		5: NetUnknown, // Hidden
		6: NetUnknown,
	} {
		if got := ConnectivityHintState(level); got != want {
			t.Errorf("ConnectivityHintState(%d) = %v, want %v", level, got, want)
		}
	}
}

func TestFakeNetworkAddressChange(t *testing.T) {
	n := NewFakeNetwork(NetOnline)
	_, state := n.State()
	address := n.AddressChange()
	n.Set(NetOnline)
	if !fired(address) || fired(state) {
		t.Fatal("online to online should wake address subscribers alone")
	}
	next := n.AddressChange()
	if fired(next) {
		t.Fatal("new subscription already fired")
	}
	n.InvalidateAddresses()
	if !fired(next) || fired(state) {
		t.Fatal("a rename should wake address subscribers alone")
	}
}

type fakeNetworkWatch struct {
	report     func(NetState, string)
	invalidate func()
	stops      int
}

func (w *fakeNetworkWatch) start(report func(NetState, string), invalidate func(), _ *slog.Logger) func() {
	w.report, w.invalidate = report, invalidate
	report(NetOnline, "test")
	return func() { w.stops++ }
}

func TestNetworkAddressChangeOnlineBurst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w fakeNetworkWatch
		m := startNetwork(slog.New(slog.DiscardHandler), w.start)
		defer m.Close()
		_, state := m.State()
		address := m.AddressChange()
		w.invalidate()
		w.report(NetOnline, "path")
		time.Sleep(netCoalesce / 2)
		for range 100 {
			w.invalidate()
		}
		if fired(address) {
			t.Fatal("burst delivered before the coalescing interval")
		}
		time.Sleep(netCoalesce / 2)
		synctest.Wait()
		if !fired(address) || fired(state) {
			t.Fatal("expected one address wakeup from the first path signal")
		}
		next := m.AddressChange()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if fired(next) {
			t.Fatal("extra wakeup without a new signal")
		}
	})
}

func TestNetworkHostnameChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w fakeNetworkWatch
		m := startNetwork(slog.New(slog.DiscardHandler), w.start)
		defer m.Close()
		_, state := m.State()
		for range 2 {
			address := m.AddressChange()
			w.invalidate()
			select {
			case <-address:
			case <-time.After(time.Second):
				t.Fatal("hostname notification missed")
			}
			if fired(state) {
				t.Fatal("rename woke a connectivity waiter")
			}
		}
	})
}

func TestNetworkAddressChangeClose(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var w fakeNetworkWatch
		m := startNetwork(slog.New(slog.DiscardHandler), w.start)
		address := m.AddressChange()
		w.invalidate()
		m.Close()
		m.Close()
		w.invalidate()
		time.Sleep(2 * netCoalesce)
		synctest.Wait()
		if !fired(address) || m.AddressChange() != nil || w.stops != 1 || m.pending != nil {
			t.Fatal("close must release subscribers, cancel pending delivery and stop the watch once")
		}
	})
}
