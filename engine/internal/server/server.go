// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package server speaks KoeWire, the engine's protocol, on the connections of
// internal/transport. A Server owns the authenticated
// connections, the sequence of the events it publishes and their resync
// ring. The calls go to the registry of KoeWire methods; what else an
// authenticated client sends goes to a Handler; pairing goes to
// internal/pairing.
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"os"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/enginename"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/loopback"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/pushrelay"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/transport"
	"koecode.ai/engine/internal/updater"
	"koecode.ai/engine/internal/wire/koewire"
)

// Handler takes what the Server does not handle itself of the
// authenticated connections. Its methods run on the connection's read
// goroutine.
type Handler interface {
	// Message takes a frame that is not an rpc call, an rpc_result or a
	// resync (terminal.in, voice.handoff): the Server answers those.
	Message(c *Conn, f koewire.Frame)
	// Closed is called once when an authenticated connection is gone.
	Closed(c *Conn)
	// DeviceRevoked is called once a paired device was revoked (it left
	// the store and its connections were told to close): it can never
	// come back.
	DeviceRevoked(id string)
}

// noHandler is the Handler of a server given none: it takes nothing, so
// that the server calls its Handler with no check of its own.
type noHandler struct{}

func (noHandler) Message(*Conn, koewire.Frame) {}
func (noHandler) Closed(*Conn)                 {}
func (noHandler) DeviceRevoked(string)         {}

// KeepAlive are the WebSocket ping timings (transport.KeepAlive).
type KeepAlive = transport.KeepAlive

// DefaultKeepAlive are the ping timings of a connection.
var DefaultKeepAlive = transport.DefaultKeepAlive

// Limits of the connections (internal/transport).
const (
	EventLimit                     = transport.EventLimit
	PreAuthQueueSize               = transport.PreAuthQueueSize
	PreAuthReadLimit               = transport.PreAuthReadLimit
	DefaultMaxUnauthenticated      = transport.DefaultMaxUnauthenticated
	DefaultMaxUnauthenticatedPerIP = transport.DefaultMaxUnauthenticatedPerIP
	DefaultUnauthenticatedLimit    = transport.DefaultUnauthenticatedLimit
)

// Config is what a Server needs.
type Config struct {
	// Identity is the engine's key and certificate (TLS and engine_id).
	Identity *identity.Identity
	// Devices is the trusted-devices store.
	Devices *identity.Devices
	// Direct supplies the settings and live inputs of the direct listener.
	Direct *DirectConfig
	// EngineName is the engine's default display name (Hostname when
	// empty), used when Names is nil.
	EngineName string
	// Names is the engine's display name now, which engine.rename changes
	// (an in-memory one with EngineName as its default when nil).
	Names *enginename.Names
	// EngineVersion is the engine's version (auth_status.app_version).
	EngineVersion string
	EngineBuild   *int64
	// Machine is the kind of computer the engine runs on
	// (EngineInfo.machine), read once when it starts; nil when the system
	// does not say.
	Machine *koewire.MachineKind
	// Hostname goes in auth_status with pairing_required (os.Hostname when
	// empty).
	Hostname string
	// SessionOf finds the session a local process belongs to (nil: none
	// does). Such a process is admitted with the session role.
	SessionOf func(pid int) (session string, ok bool)
	// JobOf finds the live plan agent's job a local process belongs to
	// (nil: none does): transport.Config.JobOf.
	JobOf func(pid int) (job string, ok bool)
	// ProcessOf finds whether a local process is a project's process or a
	// run's, and names its owner (nil: none is). Such a client is refused
	// (transport.CloseProjectProcess).
	ProcessOf func(pid int) (owner string, ok bool)
	// DelegatedCgroups is whether the engine runs with delegated cgroups:
	// transport.Config.DelegatedCgroups (a desktop_app client's words are
	// then the user's).
	DelegatedCgroups bool
	// Handler receives the clients' messages (nil: none, as noHandler).
	Handler Handler
	// Pairing is the pairing window (nil: pairing is unavailable).
	Pairing *pairing.Pairing
	// KeepAlive timings (DefaultKeepAlive when zero).
	KeepAlive KeepAlive
	// UnauthenticatedLimit (DefaultUnauthenticatedLimit when zero).
	UnauthenticatedLimit time.Duration
	// MaxUnauthenticated and MaxUnauthenticatedPerIP cap the TCP
	// connections that are not authenticated (the defaults when zero).
	MaxUnauthenticated      int
	MaxUnauthenticatedPerIP int
	// KoeWireResyncBufferSize is how many KoeWire events the server keeps for resync
	// (KoeWireResyncBufferSize when zero).
	KoeWireResyncBufferSize int
	// AllowTLS12 lowers the TLS floor to 1.2 with ECDHE-ECDSA-AES-GCM, kept
	// ready in case a client cannot negotiate TLS 1.3.
	AllowTLS12 bool
	// TunnelRoute is the path of the Tailcat tunnel of a node key right
	// now (tailcat_direct or tailcat_relay) for device.list; "" when it
	// has none. Nil: no tunnel.
	TunnelRoute func(nodeKey string) koewire.DeviceRoute
	// OpeningGrace is how long a connection whose first frame is refused
	// waits for its client to hang up (DefaultOpeningGrace when zero).
	OpeningGrace time.Duration
	// Loopback sets up the engine's one read of its listening sockets,
	// for loopback.ports and the loopback tunnel (loopback.ListenersConfig:
	// the system's reader and loopback.EngineReserved when zero). Its
	// OnChange is the server's.
	Loopback loopback.ListenersConfig
	// Tunnels sets up the loopback tunnels' registry (its Listeners and
	// Logger are the server's): the constants of package loopback when
	// zero; tests shorten its timeouts or replace its dialer.
	Tunnels loopback.TunnelsConfig
	// Logger (discarded when nil). It never receives PINs or keys.
	Logger *slog.Logger
}

// Server speaks KoeWire on the connections of a transport.Server.
type Server struct {
	cfg      Config
	log      *slog.Logger
	tr       *transport.Server
	directMu sync.Mutex
	direct   atomic.Pointer[directSnapshot]
	// info is the engine's identity in KoeWire but its engine_id, which follows
	// cfg.Identity (identity.import replaces it), and its name, which
	// follows cfg.Names (engine.rename): koewireEngineInfo.
	info koewire.EngineInfo

	// reg is the registry of the KoeWire methods.
	reg *rpc.Registry

	// renameMu orders engine.rename calls from different connections, so
	// the last name applied is the last one published.
	renameMu sync.Mutex

	mu    sync.Mutex
	conns map[*Conn]struct{}
	byID  map[string]*Conn
	// lastConnAt is the connectedAt of the last connection registered.
	lastConnAt time.Time
	// prompts is, by session (lower-case id), the client
	// of its last prompt (deviceclients.go).
	prompts map[string]devices.Prompter

	// The sequence and ring of events (with their Topic), under koewiremu, held
	// from the assignment of a seq until the event is queued on every
	// connection. Lock order: koewiremu, then mu.
	koewiremu   sync.Mutex
	koewirering *ring[*koewireEvent]
	// bootID is this run's id (welcome.boot_id).
	bootID string
	// relay is the push relay (SetPushRelay), or nil (push.go).
	relay atomic.Pointer[pushrelay.Relay]
	// relayBroken: the binary has a relay whose registrations could not
	// be opened (SetPushRelayUnavailable).
	relayBroken atomic.Bool
	// alertSettings reads the user's four switches of alerts
	// (SetAlertSettings), or nil (alertscmd.go).
	alertSettings atomic.Pointer[func() koewire.AlertSettings]
	// updates is the engine's update service (SetUpdates), or nil
	// (updates.go).
	updates atomic.Pointer[updater.Service]
	// resyncHook, set by tests only, runs in resyncKoeWire between taking the
	// replay and sending it.
	resyncHook atomic.Pointer[func()]
	// openings are the clients whose refused openings were logged
	// (opening.go).
	openings openingLog

	// loopback is the one read of the listening sockets (loopback.go).
	loopback *loopback.Listeners
	// tunnelMu guards tunnelConns and every Conn's tunnelCounted, and
	// orders the turns of the loopback poll. Lock order: tunnelMu, then
	// the poll's own; never taken under koewiremu or mu.
	tunnelMu    sync.Mutex
	tunnelConns tunnelDevices
	// tunnels is the registry of the loopback tunnels (loopback.go).
	tunnels *loopback.Tunnels
}

// ErrServerClosed is returned by Serve after Close.
var ErrServerClosed = transport.ErrServerClosed

// New makes a Server.
func New(cfg Config) (*Server, error) {
	if cfg.Identity == nil {
		return nil, errors.New("server: no identity")
	}
	if cfg.Devices == nil {
		return nil, errors.New("server: no trusted-devices store")
	}
	if cfg.Direct != nil && (cfg.Direct.Read == nil || cfg.Direct.Apply == nil) {
		return nil, errors.New("server: incomplete direct listener configuration")
	}
	if cfg.Hostname == "" {
		cfg.Hostname, _ = os.Hostname()
	}
	if cfg.EngineName == "" {
		cfg.EngineName = cfg.Hostname
	}
	if cfg.Names == nil {
		cfg.Names = enginename.InMemory(cfg.EngineName)
	}
	if cfg.OpeningGrace <= 0 {
		cfg.OpeningGrace = DefaultOpeningGrace
	}
	if cfg.Handler == nil {
		cfg.Handler = noHandler{}
	}
	log := cfg.Logger
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	s := &Server{
		cfg:         cfg,
		log:         log,
		conns:       map[*Conn]struct{}{},
		byID:        map[string]*Conn{},
		prompts:     map[string]devices.Prompter{},
		reg:         rpc.NewRegistry(log),
		bootID:      ids.UUID(),
		tunnelConns: tunnelDevices{},
	}
	s.reg.SetSeq(s.CurrentKoeWireSeq)
	s.loopback = s.newLoopback(cfg.Loopback)
	s.tunnels = s.newTunnels(cfg.Tunnels)
	if cfg.KoeWireResyncBufferSize <= 0 {
		cfg.KoeWireResyncBufferSize = KoeWireResyncBufferSize
	}
	s.cfg.KoeWireResyncBufferSize = cfg.KoeWireResyncBufferSize
	s.koewirering = newRing[*koewireEvent](cfg.KoeWireResyncBufferSize)
	s.registerMethods()
	s.info = koewire.EngineInfo{
		EngineID:      cfg.Identity.EngineID(),
		EngineName:    cfg.EngineName,
		Kind:          engineKind(),
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
		Machine:       cfg.Machine,
		EngineVersion: cfg.EngineVersion,
		EngineBuild:   cfg.EngineBuild,
	}
	tr, err := transport.New(transport.Config{
		Identity:                cfg.Identity,
		Devices:                 cfg.Devices,
		SessionOf:               cfg.SessionOf,
		JobOf:                   cfg.JobOf,
		ProcessOf:               cfg.ProcessOf,
		DelegatedCgroups:        cfg.DelegatedCgroups,
		Handler:                 s,
		KeepAlive:               cfg.KeepAlive,
		UnauthenticatedLimit:    cfg.UnauthenticatedLimit,
		MaxFrameSize:            KoeWireMaxFrameBytes,
		MaxUnauthenticated:      cfg.MaxUnauthenticated,
		MaxUnauthenticatedPerIP: cfg.MaxUnauthenticatedPerIP,
		AllowTLS12:              cfg.AllowTLS12,
		Connect:                 s.serveConnect,
		Logger:                  log,
	})
	if err != nil {
		return nil, err
	}
	s.tr = tr
	s.RefreshDirect()
	tc := tr.Config()
	s.cfg.KeepAlive, s.cfg.UnauthenticatedLimit = tc.KeepAlive, tc.UnauthenticatedLimit
	s.cfg.MaxUnauthenticated, s.cfg.MaxUnauthenticatedPerIP = tc.MaxUnauthenticated, tc.MaxUnauthenticatedPerIP
	return s, nil
}

func engineKind() koewire.EngineKind {
	switch runtime.GOOS {
	case "darwin":
		return koewire.EngineKindMacHeadless
	case "windows":
		return koewire.EngineKindWindows
	}
	return koewire.EngineKindLinux
}

// Config returns the server's configuration, with its defaults filled in.
func (s *Server) Config() Config { return s.cfg }

// Serve accepts connections on l (from ListenUnix or ListenTLS) until Close.
func (s *Server) Serve(l net.Listener) error { return s.tr.Serve(l) }

// ListenUnix prepares the local socket at path (transport.Server.ListenUnix).
func (s *Server) ListenUnix(path string) (net.Listener, error) { return s.tr.ListenUnix(path) }

// ListenTLS listens on addr (host:port) for TLS clients.
func (s *Server) ListenTLS(addr string) (net.Listener, error) { return s.tr.ListenTLS(addr) }

// WrapTLS serves TLS clients on l, a listener opened elsewhere (Tailcat's
// tunnel): see transport.Server.WrapTLS.
func (s *Server) WrapTLS(l net.Listener) net.Listener { return s.tr.WrapTLS(l) }

// WrapTunnel is WrapTLS for the Tailcat tunnel's listener (see
// transport.Server.WrapTunnel).
func (s *Server) WrapTunnel(l net.Listener, keyOf func(net.Addr) string, bound, admits func(key string) bool) net.Listener {
	return s.tr.WrapTunnel(l, keyOf, bound, admits)
}

// Close stops the listeners, closes every connection (going away) and waits
// for their goroutines.
func (s *Server) Close() error { return s.ShutdownThen("", nil) }

// Shutdown is Close telling the clients why, in the close frame of every
// connection (transport.Server.Shutdown).
func (s *Server) Shutdown(reason string) error { return s.ShutdownThen(reason, nil) }

// ShutdownThen is Shutdown (Close when reason is empty) that runs closing,
// when set, once every connection is closing and before it waits for the
// calls in flight: what holds a call (the engine's turn gate) lets it go
// then, and its answer is never sent.
func (s *Server) ShutdownThen(reason string, closing func()) error {
	err := s.tr.Shutdown(reason)
	// The tunnels left the HTTP server when they were taken over: they
	// close here, with the rest of the connections.
	s.tunnels.Close()
	s.loopback.Close()
	if closing != nil {
		closing()
	}
	s.reg.Wait()
	return err
}

// CloseTunnels tells the clients that came through remote access why they
// are closed, before the tunnel is (transport.Server.CloseTunnels).
func (s *Server) CloseTunnels(ctx context.Context, reason string) {
	s.tr.CloseTunnels(ctx, reason)
}

// Conns returns the authenticated connections that are not being closed.
func (s *Server) Conns() []*Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Conn, 0, len(s.conns))
	for c := range s.conns {
		if c.State() == StateAuthenticated && !c.Closing() {
			out = append(out, c)
		}
	}
	return out
}

// authenticate queues the authenticated auth_status on c and marks it
// authenticated in one step (Conn.open). It gets events once its hello is
// welcomed.
func (s *Server) authenticate(c *Conn) bool {
	data, err := koewireEncode(koewire.NewFrame(s.authStatus(true, nil)), true)
	return err == nil && c.open(StateAuthenticated, data, true)
}

// authStatus is the auth_status the engine sends: always with its versions
// and identity.
func (s *Server) authStatus(authenticated bool, reason *koewire.AuthStatusReason) *koewire.AuthStatus {
	info := s.koewireEngineInfo()
	return &koewire.AuthStatus{
		Authenticated:      authenticated,
		Reason:             reason,
		ProtocolVersion:    koewire.ProtocolVersion,
		MinProtocolVersion: koewire.MinProtocolVersion,
		AppVersion:         s.cfg.EngineVersion,
		Engine:             &info,
	}
}

// sendAuthStatus queues st on c. It goes before the client's hello, which chooses
// the encoding, so it is always MessagePack.
func (c *Conn) sendAuthStatus(st *koewire.AuthStatus) {
	data, err := koewireEncode(koewire.NewFrame(st), true)
	if err != nil {
		c.Close()
		return
	}
	_ = c.tc.Send(data, true) // a failed send has closed the connection
}

func (s *Server) register(c *Conn) {
	s.mu.Lock()
	c.connectedAt = s.connectedTime()
	s.conns[c] = struct{}{}
	s.byID[c.ID()] = c
	s.mu.Unlock()
}

func (s *Server) unregister(c *Conn) {
	s.mu.Lock()
	delete(s.conns, c)
	if s.byID[c.ID()] == c {
		delete(s.byID, c.ID())
	}
	s.mu.Unlock()
	s.uncountTunnelConn(c)
}

// connByID is the open connection with the id (welcome.client_id), or nil.
func (s *Server) connByID(id string) *Conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byID[id]
}

// Registry is the registry of the engine's KoeWire methods. The Dispatcher, and
// the domain packages, register their handlers on it before serving.
func (s *Server) Registry() *rpc.Registry { return s.reg }

// KoeWireCapabilities are the capabilities the engine announces (welcome,
// engine.info): device_rpc, session_move, files_watch, deflate, those of the handlers registered so far, and
// push_relay with a push relay.
func (s *Server) KoeWireCapabilities() []koewire.Capability {
	out := []koewire.Capability{koewire.CapabilityDeviceRPC, koewire.CapabilitySessionMove, koewire.CapabilityFilesWatch, koewire.CapabilityDeflate}
	for _, c := range s.reg.Capabilities() {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	if s.pushRelay() != nil && !slices.Contains(out, koewire.CapabilityPushRelay) {
		out = append(out, koewire.CapabilityPushRelay)
	}
	return out
}

// Open answers a connection the transport admitted (transport.Handler), by
// its principal, with auth_status; the client's first frame must then be a
// KoeWire hello (Conn.Frame). A local client is authenticated; a session's
// process gets session_process and is admitted with the session role (its
// hello authenticates it); a device is
// authenticated; a TLS client without a certificate gets no_certificate and
// is closed; any other may only pair, with auth_status pairing_required.
func (s *Server) Open(tc *transport.Conn) transport.ConnHandler {
	c := newConn(s, tc)
	tc.SetSlowConsumerNotice(slowConsumerNotice(true), true)
	s.register(c)
	peer := tc.Peer()
	switch {
	case peer.Principal.Role == rpc.RoleSession:
		s.log.Info("local client is a session process", "client", c.ID(), "pid", peer.Cred.PID, "session", peer.Principal.Session, "job", peer.Principal.Job)
		reason := koewire.AuthStatusReasonSessionProcess
		c.sendAuthStatus(s.authStatus(false, &reason))
	case peer.Kind == transport.KindLocal:
		s.authenticate(c)
	case peer.Device != nil:
		dev := *peer.Device
		if s.authenticate(c) {
			// A revocation that ran between the transport's lookup and now
			// did not see this connection as the device's: check again.
			if _, still := s.cfg.Devices.Get(dev.ID); !still {
				c.closeKoeWire(koewire.CloseCodeRevoked, "the device was unpaired", true)
			}
		}
	case len(peer.CertificateDER) == 0:
		reason := koewire.AuthStatusReasonNoCertificate
		data, err := koewireEncode(koewire.NewFrame(s.authStatus(false, &reason)), true)
		if err != nil {
			c.Close()
			break
		}
		tc.SendAndClose(data, true)
	default:
		c.setState(StatePairing)
		reason := koewire.AuthStatusReasonPairingRequired
		st := s.authStatus(false, &reason)
		host := s.cfg.Hostname
		st.Hostname = &host
		c.sendAuthStatus(st)
	}
	// Its node key may have lost the tunnel since the transport asked. The
	// connection is registered by now, so either this sees it or EndTunnel
	// sees the connection.
	if !c.Closing() && !tc.KeyAdmitted() {
		tc.GoAway("")
	}
	return c
}
