// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"log/slog"
	"maps"
	"sync"

	"tailscale.com/types/key"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/tailcatnet"
)

// DefaultMaxWindowKeys bounds the node keys that no device has which the
// tunnel admits during one pairing window (Config.MaxWindowKeys): enough
// to pair several devices from one code, and a stranger who reads the
// code cannot hold more tunnels than that. A new window (a new code)
// frees the places.
const DefaultMaxWindowKeys = 16

// admission decides which node keys open the tunnel (Tailcat's
// AllowClient): the keys of the paired devices, and while the pairing
// window is open up to maxSeen others; with no device and the window
// closed, none. It is asked for each new key, so it reads a set in
// memory, refreshed on every change of the devices store.
type admission struct {
	devices *identity.Devices
	// nodeKeys reads the devices' keys (devices.NodeKeys).
	nodeKeys   func() map[string]string
	windowOpen func() bool
	node       func() *tailcatnet.Node
	// end ends the engine's connections through the tunnel with a node key
	// (Config.EndTunnel); nil when there is none to wait for.
	end func(nodeKey string) <-chan struct{}
	log *slog.Logger
	// maxSeen caps seen (DefaultMaxWindowKeys).
	maxSeen int

	// refreshing orders the reads of the devices' keys with their stores
	// (refresh): an earlier read stored last would admit again a key
	// revoked meanwhile.
	refreshing sync.Mutex

	mu sync.Mutex
	// The last device may take the whole listener down. Keep it alive
	// until the connections of every removed key got their closing frame.
	pending int
	drained chan struct{}
	// keys are the paired devices' node keys.
	keys map[key.NodePublic]bool
	// seen are the keys let in while the window was open that no device
	// had then, at most maxSeen: the window's close, or a new window, cuts
	// those still unbound and frees their places.
	seen map[key.NodePublic]bool
	// full says the refusal for a full seen was logged in this window.
	full bool
	// window counts the windows closed or replaced (windowClosed): allow
	// reads the window open without a.mu, and a key it saw open is let in
	// only if no window closed meanwhile, so a close between the two never
	// leaves a stranger's key in the next window's places.
	window uint64
}

// newAdmission is the admission of devices' keys, read again on each change
// of devices; then, when not nil, runs after each of those reads.
func newAdmission(devices *identity.Devices, windowOpen func() bool, node func() *tailcatnet.Node, end func(string) <-chan struct{}, maxSeen int, then func(), log *slog.Logger) *admission {
	if maxSeen <= 0 {
		maxSeen = DefaultMaxWindowKeys
	}
	a := &admission{devices: devices, nodeKeys: devices.NodeKeys, windowOpen: windowOpen, node: node, end: end, log: log, maxSeen: maxSeen, seen: map[key.NodePublic]bool{}}
	a.refresh()
	devices.OnChange(func() {
		a.refresh()
		if then != nil {
			then()
		}
	})
	return a
}

// allow is the AllowClient predicate.
func (a *admission) allow(k key.NodePublic) bool {
	a.mu.Lock()
	known := a.keys[k]
	a.mu.Unlock()
	if known {
		return true
	}
	if a.windowOpen == nil {
		return false
	}
	// A window that closes while it is read is read again: the key goes
	// to the window that is open now, if any.
	for range 3 {
		a.mu.Lock()
		window := a.window
		a.mu.Unlock()
		// Without a.mu: the window has its own lock, and the store's
		// changes (refresh) can come while that one is held.
		if !a.windowOpen() {
			return false
		}
		a.mu.Lock()
		if a.window == window {
			defer a.mu.Unlock()
			return a.admitLocked(k)
		}
		a.mu.Unlock()
	}
	return false
}

// admitLocked lets k in the open window when it has a place. Called with
// a.mu held.
func (a *admission) admitLocked(k key.NodePublic) bool {
	if a.seen[k] || a.keys[k] {
		return true
	}
	if len(a.seen) >= a.maxSeen {
		if !a.full {
			a.full = true
			a.log.Warn("tailcat: the pairing window admits no more new node keys; a new code frees the places", "keys", len(a.seen))
		}
		return false
	}
	a.seen[k] = true
	return true
}

// windowKeys is how many keys no device has the window admitted.
func (a *admission) windowKeys() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.seen)
}

// bound reports whether k is a paired device's.
func (a *admission) bound(k key.NodePublic) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.keys[k]
}

// admits reports whether a connection inside the tunnel of k may be served
// now: k is a paired device's, or the open window let it in. Tailcat asks
// allow only for a client it does not know, and it knows a revoked one until
// its tunnel is cut, which waits for the connections in it to end
// (cutOnceEnded): the engine asks this for each connection meanwhile. It
// lets no new key in.
func (a *admission) admits(k key.NodePublic) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.keys[k] || a.seen[k]
}

// refresh reloads the devices' keys and cuts the tunnels of the keys no
// device has any more (revoked, or replaced by another key). It runs on
// every change of the store, so every way to revoke a device
// (device.revoke, device.unpair, koecode devices revoke) cuts its tunnel.
// The key is refused at once, also for a new connection in the tunnel it
// has (admits); its tunnel goes once every connection
// through it has ended (cutOnceEnded), so that each gets its
// close {revoked} first.
func (a *admission) refresh() {
	a.refreshing.Lock()
	defer a.refreshing.Unlock()
	keys := map[key.NodePublic]bool{}
	for text := range a.nodeKeys() {
		var k key.NodePublic
		if err := k.UnmarshalText([]byte(text)); err != nil || k.IsZero() {
			a.log.Warn("a trusted device has a node key that cannot be read; ignored", "err", err)
			continue
		}
		keys[k] = true
	}
	a.mu.Lock()
	var gone []key.NodePublic
	for k := range a.keys {
		if !keys[k] {
			gone = append(gone, k)
		}
	}
	if len(gone) > 0 && a.node != nil {
		if a.pending == 0 {
			a.drained = make(chan struct{})
		}
		a.pending += len(gone)
	}
	a.keys = keys
	// A key that paired a device no longer takes a place of the window.
	for k := range a.seen {
		if keys[k] {
			delete(a.seen, k)
		}
	}
	a.mu.Unlock()
	a.cutOnceEnded(gone)
}

// cutOnceEnded drops the tunnel of each key once the engine's connections
// through it have ended (end), closed with close {revoked} when nobody
// was closing them. In the background: refresh runs under the callers'
// locks.
func (a *admission) cutOnceEnded(keys []key.NodePublic) {
	if len(keys) == 0 || a.node == nil {
		return
	}
	for _, k := range keys {
		go func() {
			if a.end != nil {
				<-a.end(k.String())
			}
			a.disconnect([]key.NodePublic{k})
			a.mu.Lock()
			a.pending--
			if a.pending == 0 {
				close(a.drained)
				a.drained = nil
			}
			a.mu.Unlock()
		}()
	}
}

// afterRevocations runs closeNode outside the store hook when the
// transport still owes a close (or the answer to device.unpair).
func (a *admission) afterRevocations(closeNode func()) {
	a.mu.Lock()
	done := a.drained
	a.mu.Unlock()
	if done == nil {
		closeNode()
		return
	}
	go func() {
		<-done
		closeNode()
	}()
}

// windowClosed cuts the tunnels of the keys let in during the window that
// no device has, and frees their places: the window closed, or a new one
// replaced it (its link has another token, so those keys cannot pair).
func (a *admission) windowClosed() {
	a.mu.Lock()
	seen := a.seen
	a.seen = map[key.NodePublic]bool{}
	a.full = false
	a.window++
	var unbound []key.NodePublic
	for k := range maps.Keys(seen) {
		if !a.keys[k] {
			unbound = append(unbound, k)
		}
	}
	a.mu.Unlock()
	if len(unbound) > 0 && a.node != nil {
		// In the background: the callers may hold the pairing window's
		// or the store's lock, and Tailcat asks allow under its own.
		go a.disconnect(unbound)
	}
}

// disconnect drops the tunnels of keys now. It takes Tailcat's lock, so
// it never runs under a lock allow may need.
func (a *admission) disconnect(keys []key.NodePublic) {
	n := a.node()
	if n == nil {
		return
	}
	cut := 0
	for _, k := range keys {
		if n.Disconnect(k) {
			cut++
		}
	}
	if cut > 0 {
		a.log.Info("tailcat tunnels cut: their keys are no longer admitted", "tunnels", cut)
	}
}
