// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

import (
	"log/slog"
	"sync"
	"time"
)

// The system's network: the engine's one reading of whether this machine
// has a network to reach the internet through, and when that changes.
// Each system says it through an API of its own, watched for changes,
// never by reading another program's output:
//
//   - macOS: Network.framework's path monitor (nw_path_monitor), with cgo.
//   - Linux: NetworkManager's Connectivity over D-Bus, and whether the
//     kernel's main routing table has a default route (rtnetlink): offline
//     only when neither sees a way out (LinuxNetState).
//   - Windows: the IP Helper's connectivity hint
//     (GetNetworkConnectivityHint, NotifyNetworkConnectivityHintChange).
//
// A build without cgo on macOS, a Windows older than 10 2004, another
// system, or a system that does not answer reads NetUnknown, and whoever uses the reading behaves as with no
// monitor at all. Offline is a sure absence of a network, never a guess:
// a machine whose network is up but leads nowhere (a router with no way
// out to the internet, a captive portal, a firewall) reads online, and
// only the agent's own failure tells that case.

// NetState is what the system says of the machine's network.
type NetState uint8

const (
	// NetUnknown: the system does not say (no monitor, or no reading yet).
	NetUnknown NetState = iota
	// NetOnline: the machine has a network to go out through.
	NetOnline
	// NetOffline: the machine has none (no interface up, no route out).
	NetOffline
)

func (s NetState) String() string {
	switch s {
	case NetOnline:
		return "online"
	case NetOffline:
		return "offline"
	default:
		return "unknown"
	}
}

// Network is the reading of the system's network. A nil Network is not
// valid: UnknownNetwork is the one that never knows.
type Network interface {
	// State is the state now and a channel closed at its next change,
	// read together, so no change between the two is missed. A Network
	// that never changes gives a nil channel, which never fires.
	State() (NetState, <-chan struct{})
}

// UnknownNetwork never knows the state of the network: the reading of a
// system without a monitor.
var UnknownNetwork Network = unknownNetwork{}

type unknownNetwork struct{}

func (unknownNetwork) State() (NetState, <-chan struct{}) { return NetUnknown, nil }

// netCell holds a state and wakes the waiters of its changes. Its zero
// value is NetUnknown.
type netCell struct {
	mu        sync.Mutex
	state     NetState
	changed   chan struct{}
	addresses chan struct{}
	closed    bool
}

func (c *netCell) State() (NetState, <-chan struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.changed == nil {
		c.changed = make(chan struct{})
	}
	return c.state, c.changed
}

// set changes the state, and tells whether it changed.
func (c *netCell) set(s NetState) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s == c.state {
		return false
	}
	c.state = s
	if c.changed != nil {
		close(c.changed)
		c.changed = nil
	}
	return true
}

// AddressChange returns a channel closed when interface addresses or host
// names may have changed, even with the same connectivity. Subscribe before
// each snapshot, including the first. Close wakes subscribers and subsequent
// calls return nil. Consumers compare snapshots to detect actual changes.
func (c *netCell) AddressChange() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.closed && c.addresses == nil {
		c.addresses = make(chan struct{})
	}
	return c.addresses
}

func (c *netCell) invalidateLocked() {
	if c.addresses != nil {
		close(c.addresses)
		c.addresses = nil
	}
}

// FakeNetwork is a Network a test sets by hand.
type FakeNetwork struct{ netCell }

// NewFakeNetwork is a FakeNetwork in state s.
func NewFakeNetwork(s NetState) *FakeNetwork {
	f := &FakeNetwork{}
	f.set(s)
	return f
}

// Set simulates a path update. It always invalidates addresses and wakes
// connectivity waiters only when the state changes.
func (f *FakeNetwork) Set(s NetState) {
	f.InvalidateAddresses()
	f.set(s)
}

// InvalidateAddresses simulates a name or interface notification alone.
func (f *FakeNetwork) InvalidateAddresses() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.invalidateLocked()
}

// NWPathState reads Network.framework's nw_path_status_t: satisfied (1)
// is online, and so is satisfiable (3), a path a new connection brings up
// (a VPN on demand, a cellular link); unsatisfied (2) is offline; invalid
// (0) and anything newer say nothing.
func NWPathState(status int) NetState {
	switch status {
	case 1, 3:
		return NetOnline
	case 2:
		return NetOffline
	default:
		return NetUnknown
	}
}

// NetworkManager's NMConnectivityState values.
const (
	nmConnectivityUnknown = 0
	nmConnectivityNone    = 1
)

// LinuxNetState reads Linux's two sources together: NetworkManager's
// Connectivity (nm, when nmOK: NetworkManager answered) and whether the
// kernel's main routing table has a default route that is not down
// (route, when routeOK: the table was read). Either source alone can say
// offline wrongly: NetworkManager when the interface that goes out is not
// its own (ifupdown, systemd-networkd), the main table when the way out
// is in another (policy routing). So the machine is offline only when
// neither sees a way out: no default route, and NetworkManager, if it
// runs and has checked, says none. NetworkManager's portal and limited
// connectivity are online: a check host that is blocked would read the
// same, and offline is never a guess. An unread table says nothing, nor
// does NetworkManager without a check (unknown).
func LinuxNetState(nm uint32, nmOK, route, routeOK bool) (NetState, string) {
	nmSays := nmOK && nm != nmConnectivityUnknown
	switch {
	case nmSays && nm != nmConnectivityNone:
		return NetOnline, "NetworkManager"
	case routeOK && route:
		return NetOnline, "default route"
	case !routeOK:
		return NetUnknown, "default route"
	case nmSays:
		return NetOffline, "NetworkManager and default route"
	default:
		return NetOffline, "default route"
	}
}

// ConnectivityHintState reads Windows's NL_NETWORK_CONNECTIVITY_LEVEL_HINT:
// none (1) is offline; local access (2), internet access (3) and
// constrained internet access (4) are online, local access too since
// Windows tells it by probing a host of its own, which a network that
// blocks it reads the same; unknown (0), hidden (5) and anything newer
// say nothing.
func ConnectivityHintState(level uint32) NetState {
	switch level {
	case 1:
		return NetOffline
	case 2, 3, 4:
		return NetOnline
	default:
		return NetUnknown
	}
}

// NetworkMonitor is the system's Network, watched from StartNetwork until
// Close.
type NetworkMonitor struct {
	netCell
	pending   *time.Timer
	stop      func()
	closeOnce sync.Once
}

// StartNetwork starts watching the system's network. It reads NetUnknown
// until the system's first answer, which comes at once where the system
// gives one, and for good where it gives none. Each change is logged.
func StartNetwork(log *slog.Logger) *NetworkMonitor {
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return startNetwork(log, watchNetwork)
}

// networkWatch signals at the source, before any delayed state readings
// or suppression of repeated states.
type networkWatch func(report func(NetState, string), invalidate func(), log *slog.Logger) (stop func())

func startNetwork(log *slog.Logger, watch networkWatch) *NetworkMonitor {
	m := &NetworkMonitor{}
	m.stop = watch(func(s NetState, source string) {
		if m.set(s) {
			log.Info("network: "+s.String(), "source", source)
		}
	}, m.addressSignal, log)
	return m
}

// Bound the delay from the first signal even if more keep arriving.
func (m *NetworkMonitor) addressSignal() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.addresses == nil || m.pending != nil {
		return
	}
	m.pending = time.AfterFunc(netCoalesce, func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		m.pending = nil
		m.invalidateLocked()
	})
}

// Close stops watching; the state stays as it was last read.
func (m *NetworkMonitor) Close() {
	m.closeOnce.Do(func() {
		m.stop()
		m.mu.Lock()
		defer m.mu.Unlock()
		m.closed = true
		if m.pending != nil {
			m.pending.Stop()
			m.pending = nil
		}
		m.invalidateLocked()
	})
}

const (
	// netStopWait bounds how long Close waits for a system's watch to end.
	netStopWait = 2 * time.Second
	// netCoalesce gathers a burst of changes (an interface brings up its
	// addresses and routes one by one) into one reading.
	netCoalesce = 100 * time.Millisecond
)
