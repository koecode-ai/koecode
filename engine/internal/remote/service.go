// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"sync"
	"time"

	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/jsonfile"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
)

const (
	// DefaultStartTimeout bounds one try to start the tunnel (the DERP
	// map, the nearest region, the relay).
	DefaultStartTimeout = 30 * time.Second
	// DefaultRetryMin and DefaultRetryMax bound the wait between tries
	// after a failure: it doubles from the first to the second, across
	// failed starts and tunnels that stopped serving alike (Service.retry).
	DefaultRetryMin = 2 * time.Second
	DefaultRetryMax = 5 * time.Minute
	// RotateWait bounds how long remote.rotate waits for the new tunnel
	// to answer with its address.
	RotateWait = 10 * time.Second
)

// Config is what New needs.
type Config struct {
	// ConfigDir holds SettingsFile; StateDir holds the tunnel's keys
	// (tailcatnet.KeyFile).
	ConfigDir, StateDir string
	// Port is the port inside the tunnel (the engine's TLS port).
	Port int
	// Region is a fixed relay of our own (serve --tailcat-derp), over any
	// map.
	Region *tailcfg.DERPRegion
	// DERPMapURL is the relay map of serve --tailcat-derp-map, over the
	// settings' derp_map_url.
	DERPMapURL string
	// Relays is the relay map when neither DERPMapURL nor the settings
	// name one: KoeCode's (tailcatnet.KoeCodeRelays) in the engine. A
	// service given no relay and no map reaches none: each start fails
	// with tailcatnet.ErrNoRelayMap.
	Relays tailcatnet.RelayMap
	// AwaitIdentity: the Mac app's own engine, which serves nothing
	// through the tunnel until it holds the app's identity
	// (IdentityImported).
	AwaitIdentity bool
	// HasIdentity: an AwaitIdentity engine that holds the app's identity
	// already when it starts (imported before a restart).
	HasIdentity bool
	// Serve serves the engine's TLS on the tunnel's listener; it returns
	// when the listener stops serving, with why. keyOf is the node key of a
	// connection's remote address ("" when unknown), and admits whether a
	// connection of a node key may be served now (Service.admits). Its return while the
	// service still holds the node is the tunnel's failure: the node is
	// closed, the state is failed and a new start follows the retries.
	Serve func(l net.Listener, keyOf func(net.Addr) string, admits func(nodeKey string) bool) error
	// Publish sends an event to the clients (remote.changed); nil drops it.
	Publish func(koewire.Message)
	// ForwardNodeKey is the engine's own Tailcat client key
	// (RemoteStatus.forward_node_key); nil is the one in StateDir
	// (tailcatnet.ClientKeyFile), made on first use.
	ForwardNodeKey func() string
	// ForwardDialTimeout bounds the wait for the remote engine of a local
	// forward (DefaultForwardDialTimeout when 0).
	ForwardDialTimeout time.Duration
	// ForwardDial, when set, replaces the dial of a forward's remote
	// engine inside the tunnel, bounded by ctx (ForwardDialTimeout or the
	// forward's close): a test's remote that never answers, so that only
	// the caps close a connection to the port.
	ForwardDial func(ctx context.Context) (net.Conn, error)
	// Devices is the trusted devices store, with their node keys: with it
	// the tunnel admits a key while the pairing window is open
	// (WindowOpen) and otherwise only the devices' keys, and remote.tailcat
	// registers them. Without it, AllowClient decides.
	Devices    *identity.Devices
	WindowOpen func() bool
	// Pairing reports whether a device may be pairing now: a window open
	// or opening (pairing.Pairing.Active), told by PairingChanged. With
	// remote access on by default, the tunnel runs only then or with a
	// device paired (Devices); nil is never.
	Pairing func() bool
	// MaxWindowKeys caps the keys no device has that one window admits
	// (DefaultMaxWindowKeys when 0).
	MaxWindowKeys int
	// AllowClient decides which node keys may open the tunnel when Devices
	// is nil (nil: any).
	AllowClient func(key.NodePublic) bool
	// EndTunnel ends the engine's connections that came through the tunnel
	// with a node key (rpc.Principal.NodeKey), each with the close it is
	// owed, and returns a channel closed once they have all ended
	// (server.Server.EndTunnel): a revoked key's tunnel goes only then, so
	// that the connections inside get their closing frame. nil: they go at
	// once.
	EndTunnel func(nodeKey string) <-chan struct{}
	// EndCaller closes the connection a call came on and returns a channel
	// closed once it has ended (server.Server.EndCaller): remote.set and
	// remote.rotate called through the tunnel they take down close it only
	// then. A frame written in the tunnel is still in its network stack,
	// which closing the tunnel throws away; the client's answer to the
	// close is what says it got the frames before. nil: the tunnel goes at
	// once.
	EndCaller func(rpc.Call) <-chan struct{}
	Logger    *slog.Logger
	// StartTimeout, RetryMin and RetryMax are the Default ones when 0.
	StartTimeout, RetryMin, RetryMax time.Duration
}

// Service is the engine's remote access: the user's setting, the tunnel's
// life (off, starting, running, failed, with retries) and what it tells
// the clients.
type Service struct {
	cfg Config
	log *slog.Logger

	mu sync.Mutex
	// edit serializes remote.set and rotation across network preparation.
	edit      sync.Mutex
	preparing context.CancelFunc
	settings  Settings
	// unread: the settings file could not be read, so settings are not what
	// it holds. Set reads it again.
	unread          bool
	identity        bool
	stopProbe       context.CancelFunc
	probeInterval   time.Duration
	paired, pairing bool
	// pairedMu and pairingMu order the reads of paired and pairing with
	// their stores, so that a later change never leaves an earlier read:
	// two locks, as the devices' hook may run under the pairing's lock.
	pairedMu, pairingMu sync.Mutex
	started, closed     bool
	state               koewire.RemoteState
	reason              *koewire.Text
	node                *tailcatnet.Node
	// attempt, while not nil, is the goroutine that starts the tunnel.
	attempt *attempt
	// retry is the wait before the next try after a failure, 0 for
	// RetryMin: each failure (a start that failed, a tunnel that stopped
	// serving) doubles it up to RetryMax. Only the user's word (SetEnabled,
	// Rotate, IdentityImported) and a tunnel that served for RetryMax or longer
	// reset it, so that a relay that takes the node and drops it is tried
	// at most once per RetryMax, never every RetryMin.
	retry time.Duration
	// starting counts the goroutines that start the tunnel, which write
	// its keys: Close waits for them (closeWait).
	starting sync.WaitGroup
	// serving counts the goroutines that serve a node (serve): Close waits
	// for them too, so that a node's end is judged before Close returns.
	serving sync.WaitGroup
	// keyGen counts the tunnel's keys: Rotate makes new ones. closing are
	// what may still hold a node open with the keys of a generation: a node
	// taken down whose close has not returned, and a cancelled attempt that
	// has not ended (its start may still finish, and it closes what it got).
	// Each is a channel closed once it let the keys go. A start waits for
	// those of the current keys (awaitKeys): two nodes never hold one node
	// key, which would make the relay hand a device's packets to either.
	keyGen  uint64
	closing map[chan struct{}]uint64
	// start and closeNode are Selection.Start and Node.Close; a test
	// records their order through them. waitingForKeys, when set, is told
	// each time a start waits for a close (a test's signal).
	start          func(*tailcatnet.Selection, context.Context, tailcatnet.Config) (*tailcatnet.Node, error)
	closeNode      func(*tailcatnet.Node)
	waitingForKeys func()
	// retrying, when set, is told each wait before a try after a failure
	// (a test's record of the backoff).
	retrying func(time.Duration)
	// changed is closed, and replaced, on each change of state.
	changed chan struct{}

	// admit is the node keys' admission (Config.Devices), nil without it.
	admit *admission
	// fwd are the local forwards (remote.forward).
	fwd *forwards
}

// New reads the setting; nothing starts before Start.
func New(cfg Config) *Service {
	cfg.StartTimeout = cmp.Or(cfg.StartTimeout, DefaultStartTimeout)
	cfg.RetryMin = cmp.Or(cfg.RetryMin, DefaultRetryMin)
	cfg.RetryMax = cmp.Or(cfg.RetryMax, DefaultRetryMax)
	cfg.ForwardDialTimeout = cmp.Or(cfg.ForwardDialTimeout, DefaultForwardDialTimeout)
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Service{cfg: cfg, log: log, identity: !cfg.AwaitIdentity || cfg.HasIdentity, state: koewire.RemoteStateOff, changed: make(chan struct{}),
		closing: map[chan struct{}]uint64{}, start: (*tailcatnet.Selection).Start, closeNode: func(n *tailcatnet.Node) { n.Close() }}
	set, err := ReadSettings(cfg.ConfigDir)
	// A settings file that cannot be read keeps remote access off: it may
	// hold the user's «off», which a broken file must never turn into on.
	// Turning it on again (remote.set) rewrites a damaged file, and reads
	// again one that could not be read.
	s.settings = set
	s.probeInterval = time.Minute
	if err != nil {
		s.settings.Enabled = new(false)
		s.unread = !errors.Is(err, jsonfile.ErrDamaged)
		log.Error("remote access: the settings cannot be read; it stays OFF until it is turned on again", "file", SettingsFile, "err", err)
	}
	s.fwd = newForwards(s)
	if s.cfg.ForwardNodeKey == nil {
		s.cfg.ForwardNodeKey = s.fwd.publicKey
	}
	if cfg.Devices != nil {
		s.paired = len(cfg.Devices.List()) > 0
		s.admit = newAdmission(cfg.Devices, cfg.WindowOpen, s.Node, cfg.EndTunnel, cfg.MaxWindowKeys, s.devicesChanged, log)
		s.cfg.AllowClient = s.admit.allow
	}
	return s
}

// devicesChanged reads again whether a device is paired (a pairing, a
// revocation, the Mac app's hand-over) and applies it.
func (s *Service) devicesChanged() {
	s.pairedMu.Lock()
	defer s.pairedMu.Unlock()
	paired := len(s.cfg.Devices.List()) > 0
	s.mu.Lock()
	s.paired = paired
	closeNode := s.reconcileLocked(nil)
	s.mu.Unlock()
	if closeNode != nil {
		closeNode()
	}
}

// PairingChanged reads again whether a device may be pairing
// (Config.Pairing) and applies it: an Open in course starts the tunnel it
// asks the address of, and a pairing that ends with no device paired puts
// remote access back to waiting.
func (s *Service) PairingChanged() {
	s.pairingMu.Lock()
	defer s.pairingMu.Unlock()
	pairing := s.cfg.Pairing != nil && s.cfg.Pairing()
	s.mu.Lock()
	s.pairing = pairing
	closeNode := s.reconcileLocked(nil)
	s.mu.Unlock()
	if closeNode != nil {
		closeNode()
	}
}

// WindowClosed tells the service the pairing window closed, or that a new
// one replaced it: the tunnels of the keys it let in that no device has
// are cut, and their places (MaxWindowKeys) are free again.
func (s *Service) WindowClosed() {
	if s.admit != nil {
		s.admit.windowClosed()
	}
}

// WindowKeys is how many node keys no device has the current pairing
// window admitted (at most MaxWindowKeys).
func (s *Service) WindowKeys() int {
	if s.admit == nil {
		return 0
	}
	return s.admit.windowKeys()
}

// Start brings the tunnel up when the setting is on, in the background: a
// failure never stops the engine (it tries again on its own).
func (s *Service) Start() {
	s.mu.Lock()
	s.started = true
	closeNode := s.reconcileLocked(nil)
	s.mu.Unlock()
	if closeNode != nil {
		closeNode()
	}
}

// Close stops the tunnel and the local forwards for good (the engine
// stops).
func (s *Service) Close() {
	s.fwd.closeAll()
	s.mu.Lock()
	s.closed = true
	if s.preparing != nil {
		s.preparing()
	}
	closeNode := s.reconcileLocked(nil)
	s.mu.Unlock()
	if closeNode != nil {
		closeNode()
	}
	// A start under way, cancelled above, may still be writing the keys
	// in the state folder: the engine's stop waits for it, for a while,
	// and for the end of the node's serving.
	done := make(chan struct{})
	go func() { s.starting.Wait(); s.serving.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(closeWait):
		s.log.Warn("tailcat: a start did not end after the stop", "waited", closeWait)
	}
}

// closeWait bounds Close's wait for a start that was under way and for the
// end of the node's serving.
const closeWait = 5 * time.Second

// IdentityImported tells an AwaitIdentity engine that it holds the app's
// identity now (identity.import); others ignore it.
func (s *Service) IdentityImported() {
	if !s.cfg.AwaitIdentity {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identity = true
	// The user's import: the next failure waits the shortest.
	s.retry = 0
	s.reconcileLocked(nil)
}

// afterCaller runs takeDown, which closes a tunnel, once the answer to c
// reached its client: at once, unless c came through a tunnel, whose
// connection is then closed and waited for (Config.EndCaller). It runs in
// the hook of c's answer, written or not; the wait always ends. A call
// that takes nothing down (takeDown nil) must not come here: its caller
// keeps its connection.
func (s *Service) afterCaller(c rpc.Call, takeDown func()) {
	if c.Principal != nil && c.Principal.NodeKey != "" && s.cfg.EndCaller != nil {
		<-s.cfg.EndCaller(c)
	}
	takeDown()
}

// SetEnabled stores the user's setting and applies it. Turning it off
// returns the closing of the tunnel in after, for the caller to run once
// it answered: a client that called through the tunnel gets its answer.
// after is nil when no tunnel goes down (on while on, off while off): no
// connection has to end for it.
//
// The file and the setting in memory change together, under s.mu: two
// calls at once never leave one off and the other on.
func (s *Service) SetEnabled(enabled bool) (st koewire.RemoteStatus, after func(), err error) {
	return s.Set(context.Background(), &koewire.RemoteSetParams{Enabled: &enabled})
}

// Rotate gives the engine a new address (remote.rotate): new node key and
// pre-shared key, saved, the relay region and the devices' keys kept (the
// next start picks the region again when it came from another map, see
// tailcatnet.Start). With
// remote access on, a new tunnel starts at once and Rotate waits up to
// wait for it to run (its status then has the address); the old tunnel is
// returned in after, for the caller to close once it answered, so that a
// client that called through it gets its answer. The two may be open
// together: their keys differ. after is nil when no tunnel was running.
// With remote access off it only makes the keys, used once it is on.
func (s *Service) Rotate(wait time.Duration) (st koewire.RemoteStatus, after func(), err error) {
	s.edit.Lock()
	defer s.edit.Unlock()
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return st, nil, net.ErrClosed
	}
	if err := tailcatnet.Rotate(s.cfg.StateDir); err != nil {
		s.mu.Unlock()
		return koewire.RemoteStatus{}, nil, fmt.Errorf("remote access: cannot save the new keys: %w", err)
	}
	// The keys are new: what still holds the old ones does not keep the
	// new node from starting. A try in course may have read either: it
	// counts as holding the new ones until it ended. The running node has
	// the old ones.
	s.keyGen++
	s.retry = 0
	s.cancelAttemptLocked()
	s.stopProbeLocked()
	old := s.node
	s.node = nil
	s.reconcileLocked(nil)
	starting := s.attempt != nil
	s.mu.Unlock()
	s.log.Info("remote access address rotated", "restarted", starting)
	if old != nil {
		after = func() {
			s.closeNode(old)
			s.log.Info("tailcat stopped: old address")
		}
	}
	deadline := time.After(wait)
	for starting {
		s.mu.Lock()
		changed, state := s.changed, s.state
		s.mu.Unlock()
		if state != koewire.RemoteStateStarting {
			break
		}
		select {
		case <-changed:
		case <-deadline:
			starting = false
		}
	}
	return s.Status(), after, nil
}

// Status is where remote access stands (remote.status).
func (s *Service) Status() koewire.RemoteStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.statusLocked()
}

// Address is the engine's Tailcat address while running, "" otherwise: the
// pairing link's tc.
func (s *Service) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != koewire.RemoteStateRunning || s.node == nil {
		return ""
	}
	return s.node.Address()
}

// AwaitAddress is Address once remote access stops starting: while it is
// starting it waits until it runs, stops starting or ctx ends (pairing.open
// without a TCP port, where the tunnel is the only way to pair).
func (s *Service) AwaitAddress(ctx context.Context) string {
	for {
		s.mu.Lock()
		changed, state := s.changed, s.state
		s.mu.Unlock()
		if state != koewire.RemoteStateStarting {
			return s.Address()
		}
		select {
		case <-changed:
		case <-ctx.Done():
			return s.Address()
		}
	}
}

// Route is the path of the tunnel of the device with nodeKey right now:
// tailcat_direct with a direct UDP path, tailcat_relay through a DERP relay
// (also while the path is not known yet), "" without a running tunnel.
func (s *Service) Route(nodeKey string) koewire.DeviceRoute {
	n := s.Node()
	if n == nil {
		return ""
	}
	k, ok := parseNodeKey(nodeKey)
	if !ok {
		return ""
	}
	if direct, ok := n.Direct(k); ok && direct {
		return koewire.DeviceRouteTailcatDirect
	}
	return koewire.DeviceRouteTailcatRelay
}

// Bound reports whether nodeKey is a paired device's: the tunnel's caps do
// not count its connections with the strangers' (transport.WrapTunnel).
func (s *Service) Bound(nodeKey string) bool {
	if s.admit == nil {
		return false
	}
	k, ok := parseNodeKey(nodeKey)
	return ok && s.admit.bound(k)
}

// admits reports whether a connection of nodeKey inside n's tunnel may be
// served now (transport.WrapTunnel): from the moment a device is revoked
// none of its key is, and from the moment n is taken down (off, a rotation)
// none is, though the tunnel stays until the connections it had got their
// close. Without the devices store AllowClient alone decides on the keys.
func (s *Service) admits(n *tailcatnet.Node, nodeKey string) bool {
	if s.Node() != n {
		return false
	}
	if s.admit == nil {
		return true
	}
	k, ok := parseNodeKey(nodeKey)
	return ok && s.admit.admits(k)
}

func parseNodeKey(text string) (k key.NodePublic, ok bool) {
	err := k.UnmarshalText([]byte(text))
	return k, err == nil && !k.IsZero()
}

// Node is the running tunnel, nil when there is none.
func (s *Service) Node() *tailcatnet.Node {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.node
}

func (s *Service) statusLocked() koewire.RemoteStatus {
	relay, fixed := s.relayLocked()
	st := koewire.RemoteStatus{Relay: relay, RelayFixed: &fixed, Enabled: s.settings.On(), State: s.state, Reason: s.reason}
	if s.cfg.ForwardNodeKey != nil {
		st.ForwardNodeKey = s.cfg.ForwardNodeKey()
	}
	if s.node != nil && s.state == koewire.RemoteStateRunning {
		st.Address = new(s.node.Address())
		if r := s.node.RegionCode(); r != "" {
			st.RelayRegion = new(r)
		}
	}
	return st
}

// waitsForDeviceLocked reports whether remote access is on by default
// and has nothing to serve yet: no device paired and none pairing. It then
// opens nothing, no socket on any network, until a pairing begins.
func (s *Service) waitsForDeviceLocked() bool {
	return s.settings.Enabled == nil && !s.paired && !s.pairing
}

// reconcileLocked moves the tunnel towards what the setting, the devices,
// the pairing, the identity and the engine's life ask for: the one place
// that decides whether the tunnel runs. On by default it runs with a
// device paired or one pairing; on or off by the user's word, as the user
// said. It returns the closing of a node taken down, to run without the
// lock, or nil when it took none down. Until it ran, no new node starts
// with the same keys.
func (s *Service) reconcileLocked(prepared *tailcatnet.Selection) func() {
	relay, _ := s.relayLocked()
	none := relay.Kind == koewire.RelayKindNone
	want := !none && s.started && !s.closed && s.settings.On() && !s.waitsForDeviceLocked() && s.identity
	if !want {
		s.cancelAttemptLocked()
		closeNode := s.takeDownLocked("tailcat stopped")
		var reason *koewire.Text
		state := koewire.RemoteStateOff
		switch {
		case s.closed:
		case none:
			reason = new(NoRelayReason())
		case s.waitsForDeviceLocked():
			reason = new(WaitingForDeviceReason())
			if closeNode != nil && s.admit != nil {
				closeAfterDrain := closeNode
				closeNode = func() { s.admit.afterRevocations(closeAfterDrain) }
			}
		case s.settings.On() && !s.identity:
			state, reason = koewire.RemoteStateStarting, new(AwaitingIdentityReason())
		}
		s.setLocked(state, reason)
		return closeNode
	}
	if s.node != nil || s.attempt != nil {
		return nil
	}
	s.setLocked(koewire.RemoteStateStarting, nil)
	s.startAttemptLocked(0, prepared)
	return nil
}

// attempt is one goroutine that starts the tunnel (run).
type attempt struct {
	cancel context.CancelFunc
	// done is closed once run returned, having closed a node it got after
	// it was cancelled.
	done chan struct{}
}

// startAttemptLocked starts the tunnel in the background, after wait.
func (s *Service) startAttemptLocked(wait time.Duration, prepared *tailcatnet.Selection) {
	cfg := s.nodeConfig(s.settings)
	ctx, cancel := context.WithCancel(context.Background())
	a := &attempt{cancel: cancel, done: make(chan struct{})}
	s.attempt = a
	s.starting.Go(func() {
		defer s.release(a.done)
		defer cancel()
		s.run(ctx, wait, cfg, prepared)
	})
}

// cancelAttemptLocked cancels the start in course, if any: until it ended,
// it may hold the current keys.
func (s *Service) cancelAttemptLocked() {
	if s.attempt == nil {
		return
	}
	s.attempt.cancel()
	s.closing[s.attempt.done] = s.keyGen
	s.attempt = nil
}

// takeDownLocked takes the running node, if any, out of the service and
// returns its close, which logs msg; nil without a node. Until that close
// returned, the node holds the current keys.
func (s *Service) takeDownLocked(msg string) func() {
	n := s.node
	if n == nil {
		return nil
	}
	s.stopProbeLocked()
	s.node = nil
	done := make(chan struct{})
	s.closing[done] = s.keyGen
	return func() {
		s.closeNode(n)
		s.log.Info(msg)
		s.release(done)
	}
}

// release says that what done stood for let its keys go.
func (s *Service) release(done chan struct{}) {
	s.mu.Lock()
	delete(s.closing, done)
	s.mu.Unlock()
	close(done)
}

// awaitKeys returns once no node is open with the current keys, or with
// ctx's error. It waits on the closes
// themselves, never on a time.
func (s *Service) awaitKeys(ctx context.Context) error {
	for {
		s.mu.Lock()
		var busy chan struct{}
		for done, gen := range s.closing {
			if gen == s.keyGen {
				busy = done
				break
			}
		}
		s.mu.Unlock()
		if busy == nil {
			return nil
		}
		if s.waitingForKeys != nil {
			s.waitingForKeys()
		}
		select {
		case <-busy:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// setLocked changes the state and tells the clients when it changed.
func (s *Service) setLocked(state koewire.RemoteState, reason *koewire.Text) {
	if s.state == state && textEqual(s.reason, reason) {
		return
	}
	s.state, s.reason = state, reason
	s.publishLocked()
}

func (s *Service) publishLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
	if s.cfg.Publish != nil {
		relay, fixed := s.relayLocked()
		s.cfg.Publish(&koewire.RemoteChanged{Relay: relay, RelayFixed: &fixed, Enabled: s.settings.On(), State: s.state, Reason: s.reason})
	}
}

func textEqual(a, b *koewire.Text) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Code == b.Code && fmt.Sprint(a.Args) == fmt.Sprint(b.Args)
}

// nextRetryLocked is the wait before the try after a failure, and doubles
// the next one up to RetryMax.
func (s *Service) nextRetryLocked() time.Duration {
	wait := cmp.Or(s.retry, s.cfg.RetryMin)
	s.retry = min(wait*2, s.cfg.RetryMax)
	if s.retrying != nil {
		s.retrying(wait)
	}
	return wait
}

// run starts the tunnel, after first and then trying again with the
// service's growing wait after each failure (nextRetryLocked), until it
// runs or ctx is cancelled. Each try waits first for the closes of the
// nodes that hold the same keys.
func (s *Service) run(ctx context.Context, first time.Duration, cfg tailcatnet.Config, prepared *tailcatnet.Selection) {
	if first > 0 {
		select {
		case <-ctx.Done():
			return
		case <-time.After(first):
		}
	}
	for {
		if s.awaitKeys(ctx) != nil {
			return
		}
		n, selection, err := s.startNode(ctx, cfg, prepared)
		prepared = nil
		s.mu.Lock()
		if ctx.Err() != nil {
			s.mu.Unlock()
			if n != nil {
				s.closeNode(n)
			}
			return
		}
		if err == nil {
			s.node, s.attempt = n, nil
			if cfg.Own != nil || cfg.Region != nil {
				s.watchLocked(n, selection)
			}
			s.setLocked(koewire.RemoteStateRunning, nil)
			if s.cfg.Serve != nil {
				s.serving.Go(func() { s.serve(n) })
			}
			s.mu.Unlock()
			s.log.Info("tailcat listening", "port", s.cfg.Port, "region", n.RegionCode(), "address_bytes", len(n.Address()))
			return
		}
		s.setLocked(koewire.RemoteStateFailed, new(FailureReason(err)))
		retry := Retryable(err)
		var wait time.Duration
		if retry {
			wait = s.nextRetryLocked()
		} else {
			s.attempt = nil
		}
		s.mu.Unlock()
		s.log.Warn("tailcat not started", "err", err, "retry", retry, "retry_in", wait)
		if !retry {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// serve serves the engine on n's listener until it stops. A stop the
// service did not ask for (n is still its node) is the tunnel's failure:
// the node is closed, the state is failed with why, and a new start
// follows the service's backoff, once that close returned. A tunnel that
// served for RetryMax or longer was well: its stop starts the backoff
// again from RetryMin.
func (s *Service) serve(n *tailcatnet.Node) {
	began := time.Now()
	err := s.cfg.Serve(n.Listener(), func(a net.Addr) string {
		if k, ok := n.PeerKey(a); ok {
			return k.String()
		}
		return ""
	}, func(nodeKey string) bool { return s.admits(n, nodeKey) })
	s.failed(n, began, tunnelStopped(err))
}

func (s *Service) failed(n *tailcatnet.Node, began time.Time, err error) {
	s.mu.Lock()
	if s.node != n {
		// Taken down by the service (off, the identity's revert, a
		// rotation, the engine's stop): that is not a failure.
		s.mu.Unlock()
		return
	}
	served := time.Since(began)
	if served >= s.cfg.RetryMax {
		s.retry = 0
	}
	closeNode := s.takeDownLocked("tailcat stopped: it no longer served")
	s.setLocked(koewire.RemoteStateFailed, new(FailureReason(err)))
	wait := s.nextRetryLocked()
	s.startAttemptLocked(wait, nil)
	s.mu.Unlock()
	s.log.Warn("tailcat stopped serving", "err", err, "served", served, "retry_in", wait)
	closeNode()
}

// tunnelStopped is the failure of a tunnel whose Serve returned err.
func tunnelStopped(err error) error {
	if err == nil {
		return ErrTunnelStopped
	}
	return fmt.Errorf("%w: %v", ErrTunnelStopped, err)
}

// startNode is one try, its failure in the terms of FailureReason.
func (s *Service) startNode(ctx context.Context, cfg tailcatnet.Config, p *tailcatnet.Selection) (*tailcatnet.Node, *tailcatnet.Selection, error) {
	ctx, cancel := context.WithTimeout(ctx, s.cfg.StartTimeout)
	defer cancel()
	if p == nil {
		var err error
		p, err = tailcatnet.Prepare(ctx, cfg)
		if err != nil {
			return nil, nil, err
		}
	}
	n, err := s.start(p, ctx, cfg)
	return n, p, err
}

// Tailcat reconnects internally, so its listener may survive relay loss.
func (s *Service) watchLocked(n *tailcatnet.Node, p *tailcatnet.Selection) {
	ctx, cancel := context.WithCancel(context.Background())
	s.stopProbe = cancel
	s.serving.Go(func() {
		began := time.Now()
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(s.probeInterval):
				if p.Probe(ctx) != nil {
					s.failed(n, began, tailcatnet.ErrNoRelay)
					return
				}
			}
		}
	})
}

func (s *Service) stopProbeLocked() {
	if s.stopProbe != nil {
		s.stopProbe()
		s.stopProbe = nil
	}
}
