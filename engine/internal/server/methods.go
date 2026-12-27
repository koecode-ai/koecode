// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"koecode.ai/engine/internal/enginename"
	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/pairing"
	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The KoeWire methods (../protocol/schema/koewire), each an rpc.Handle on the session core,
// internal/pairing or internal/term, reached through the Server's
// registry.
//
// The Server registers what is its own (pairing, devices, engine.ping) in
// New; the Dispatcher the rest when it starts.

func init() {
	// What the errors of the layers below answer in KoeWire; the text is the
	// error's own, in English.
	rpc.RegisterCode(session.ErrNotFound, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(session.ErrNoChatItem, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(session.ErrNotRunning, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(session.ErrRunning, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(session.ErrReplaceConflict, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(session.ErrNoPendingQuery, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(session.ErrQuestionOpen, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(session.ErrNoProvider, koewire.RPCErrorCodeUnavailable)
	rpc.RegisterCode(session.ErrTerminalUnavailable, koewire.RPCErrorCodeUnavailable)
	rpc.RegisterCode(provider.ErrInvalidAnswer, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(provider.ErrNotPending, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(session.ErrManagerClosed, koewire.RPCErrorCodeUnavailable)
	rpc.RegisterCode(term.ErrClosed, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(pairing.ErrNoListener, koewire.RPCErrorCodeUnavailable)
	rpc.RegisterCode(pairing.ErrClosed, koewire.RPCErrorCodePairingClosed)
	rpc.RegisterCode(pairing.ErrNoCertificate, koewire.RPCErrorCodeInvalidCredentials)
	rpc.RegisterCode(pairing.ErrWrongPIN, koewire.RPCErrorCodeInvalidCredentials)
	rpc.RegisterCode(pairing.ErrWrongToken, koewire.RPCErrorCodeInvalidCredentials)
	rpc.RegisterCode(pairing.ErrTooManyAttempts, koewire.RPCErrorCodeRateLimited)
	rpc.RegisterCode(pairing.ErrNoToken, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(pairing.ErrInvalidExchange, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(pairing.ErrNoExchange, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(pairing.ErrStore, koewire.RPCErrorCodeUnavailable)
}

// registerMethods registers the Server's own methods on its registry.
func (s *Server) registerMethods() {
	reg := s.reg
	rpc.Handle(reg, koewire.RPCEnginePing, func(rpc.Call, *koewire.EnginePingParams) (*koewire.EnginePingResult, error) {
		return &koewire.EnginePingResult{Ts: time.Now().UnixMilli()}, nil
	})
	rpc.Handle(reg, koewire.RPCPairingClaim, s.pairingClaim)
	rpc.Handle(reg, koewire.RPCPairingPinExchange, s.pairingPinExchange)
	rpc.Handle(reg, koewire.RPCPairingPinConfirm, s.pairingPinConfirm)
	rpc.Handle(reg, koewire.RPCEngineTcpStatus, s.engineTCPStatus)
	rpc.Handle(reg, koewire.RPCLocalNetworkStatus, s.localNetworkStatus)
	rpc.Handle(reg, koewire.RPCLocalNetworkSet, s.localNetworkSet)
	rpc.Handle(reg, koewire.RPCEngineRename, s.engineRename)
	rpc.Handle(reg, koewire.RPCEngineSetColor, s.engineSetColor)
	rpc.Handle(reg, koewire.RPCPairingOpen, s.pairingOpen)
	rpc.Handle(reg, koewire.RPCPairingClose, func(_ rpc.Call, params *koewire.PairingCloseParams) (*koewire.PairingCloseResult, error) {
		switch pw := s.cfg.Pairing; {
		case pw == nil:
		case params != nil && params.Link != nil:
			pw.CloseLink(*params.Link)
		default:
			pw.Close()
		}
		return nil, nil
	})
	rpc.Handle(reg, koewire.RPCDeviceList, func(rpc.Call, *koewire.DeviceListParams) (*koewire.DeviceListResult, error) {
		return &koewire.DeviceListResult{Devices: s.pairedDevices()}, nil
	})
	rpc.Handle(reg, koewire.RPCDeviceRevoke, func(_ rpc.Call, p *koewire.DeviceRevokeParams) (*koewire.DeviceRevokeResult, error) {
		_, ok, err := s.RevokeDevice(p.DeviceID)
		switch {
		case err != nil:
			s.log.Error("cannot revoke device", "device", p.DeviceID, "err", err)
			return nil, err
		case !ok:
			return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no paired device "+p.DeviceID, texts.DeviceNotFound(p.DeviceID))
		}
		return nil, nil
	})
	rpc.Handle(reg, koewire.RPCChatWatch, s.chatWatch)
	rpc.Handle(reg, koewire.RPCLoopbackPorts, s.loopbackPortsCall)
	rpc.Handle(reg, koewire.RPCDeviceRegisterPush, s.registerPush)
	rpc.Handle(reg, koewire.RPCDeviceUnregisterPush, s.unregisterPush)
	s.registerAlertMethods()
	s.registerUpdateMethods()
	rpc.Handle(reg, koewire.RPCDeviceUnpair, func(c rpc.Call, _ *koewire.DeviceUnpairParams) (*koewire.DeviceUnpairResult, error) {
		// The role is device (x-auth): the connection has its device. Once
		// the device leaves the store nothing the connection sends is acted
		// on (revokeDevice halts it), and the answer, then close {revoked}
		// as the schema says, go ahead of what is queued for it
		// (koewireSide.Answer). It is marked before the device goes, so that the
		// cut of its tunnel (EndTunnel) waits for that close instead of
		// making its own.
		conn, err := callConn(c)
		if err == nil {
			conn.unpairCall.Store(&c.ID)
		}
		if _, _, err := s.revokeDevice(c.Principal.DeviceID, conn); err != nil {
			if conn != nil {
				conn.unpairCall.Store(nil)
			}
			s.log.Error("cannot unpair device", "device", c.Principal.DeviceID, "err", err)
			return nil, err
		}
		return nil, nil
	})
}

// koewireEngineInfo is the engine's identity in KoeWire, with the engine_id of its
// identity, its name and its colour as they are now.
func (s *Server) koewireEngineInfo() koewire.EngineInfo {
	info := s.info
	info.EngineID = s.cfg.Identity.EngineID()
	info.EngineName = s.cfg.Names.Name()
	color := s.cfg.Names.Color()
	if color == "" {
		color = enginename.OwnColor(info.EngineID)
	}
	c := koewire.EngineColor(color)
	info.EngineColor = &c
	return info
}

// EngineName is the engine's display name now (engine.rename changes it).
func (s *Server) EngineName() string { return s.cfg.Names.Name() }

// engineRename sets the engine's display name (empty: back to the default
// one), saved before it applies, and tells the clients
// when the name in force changed (engine.changed).
func (s *Server) engineRename(_ rpc.Call, p *koewire.EngineRenameParams) (*koewire.EngineRenameResult, error) {
	var name string
	if p != nil && p.Name != nil {
		name = *p.Name
	}
	s.renameMu.Lock()
	defer s.renameMu.Unlock()
	changed, err := s.cfg.Names.Set(name)
	if errors.Is(err, enginename.ErrInvalid) {
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.EngineNameInvalid(enginename.MaxRunes))
	}
	if err != nil {
		s.log.Error("cannot save the engine's name", "err", err)
		return nil, rpc.Errorf(koewire.RPCErrorCodeInternal, "the engine's name cannot be saved")
	}
	info := s.koewireEngineInfo()
	if changed {
		s.log.Info("engine renamed", "name", info.EngineName)
		if err := s.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineChanged{Engine: info}); err != nil {
			s.log.Error("engine.changed not published", "err", err)
		}
	}
	return &koewire.EngineRenameResult{Engine: info}, nil
}

// engineSetColor chooses the engine's colour (absent: back to its own one),
// saved before it applies, and tells the clients when the
// colour in force changed (engine.changed).
func (s *Server) engineSetColor(_ rpc.Call, p *koewire.EngineSetColorParams) (*koewire.EngineSetColorResult, error) {
	var color string
	if p != nil && p.Color != nil {
		color = string(*p.Color)
	}
	s.renameMu.Lock()
	defer s.renameMu.Unlock()
	before := s.koewireEngineInfo()
	_, err := s.cfg.Names.SetColor(color)
	if errors.Is(err, enginename.ErrInvalidColor) {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%v", err)
	}
	if err != nil {
		s.log.Error("cannot save the engine's colour", "err", err)
		return nil, rpc.Errorf(koewire.RPCErrorCodeInternal, "the engine's colour cannot be saved")
	}
	info := s.koewireEngineInfo()
	if *info.EngineColor != *before.EngineColor {
		s.log.Info("engine colour changed", "color", *info.EngineColor)
		if err := s.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineChanged{Engine: info}); err != nil {
			s.log.Error("engine.changed not published", "err", err)
		}
	}
	return &koewire.EngineSetColorResult{Engine: info}, nil
}

func (s *Server) pairingOpen(c rpc.Call, params *koewire.PairingOpenParams) (*koewire.PairingOpenResult, error) {
	pw := s.cfg.Pairing
	if pw == nil {
		return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "pairing is not available on this engine", texts.PairingUnavailable())
	}
	ctx, cancel := context.WithTimeout(c.Ctx, 5*time.Second)
	defer cancel()
	var w pairing.Window
	var err error
	if params != nil && params.RefreshLink != nil {
		var ok bool
		w, ok = pw.Refresh(ctx, *params.RefreshLink)
		if !ok {
			return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, "pairing window changed", texts.PairingUnavailable())
		}
	} else {
		w, err = pw.Open(ctx)
	}
	if err != nil {
		if !errors.Is(err, pairing.ErrNoListener) {
			s.log.Error("cannot open the pairing window", "err", err)
		}
		return nil, err
	}
	s.log.Info("pairing window opened by a client", "client", c.Principal.ClientID, "role", c.Principal.Role)
	return &koewire.PairingOpenResult{RelayState: new(koewire.RemoteState(w.RelayState)), Pin: w.PIN, Link: w.Link, ExpiresAt: w.ExpiresAt.UnixMilli()}, nil
}

// pairingClaim pairs the certificate of the calling connection. The
// connection is not closed here but once the answer is out: the client
// pins the engine's certificate and reconnects with its own, now trusted.
func (s *Server) pairingClaim(c rpc.Call, p *koewire.PairingClaimParams) (*koewire.PairingClaimResult, error) {
	pw := s.cfg.Pairing
	if pw == nil {
		return nil, pairing.ErrClosed
	}
	conn, err := callConn(c)
	if err != nil {
		return nil, err
	}
	// Only the link's token (pairing.ErrNoToken otherwise): the PIN never
	// travels in pairing.claim, it is the CPace exchange of
	// pairing.pin_exchange and pairing.pin_confirm.
	afterSuccess(c, conn.Close)
	paired, err := pw.Claim(pairing.Claim{
		Token:          p.Token,
		DeviceName:     p.DeviceName,
		CertificateDER: conn.CertificateDER(),
		Remote:         conn.RemoteAddr(),
		Client:         conn.ID(),
		// Through the tunnel, the device gets the tunnel's node key.
		NodeKey: c.Principal.NodeKey,
	})
	if err != nil {
		return nil, err
	}
	return &koewire.PairingClaimResult{
		DeviceID:          paired.Device.ID,
		EngineCertificate: paired.CertificateDER,
		Engine:            s.koewireEngineInfo(),
	}, nil
}

// pinOverTunnel refuses pairing by PIN through the Tailcat tunnel: the PIN
// is for the local network, where the user sees the engine's screen; from
// anywhere else only the link's single-use token pairs.
// The tunnel's listener refuses a connection whose node key it cannot read
// (transport.WrapTunnel), so every client that came through it has one.
func pinOverTunnel(c rpc.Call) error {
	if c.Principal.NodeKey == "" {
		return nil
	}
	return rpc.New(koewire.RPCErrorCodeUnauthorized, "pairing by PIN is only for the local network; use the pairing link")
}

// pairingPinExchange starts pairing by PIN on the calling connection: CPace
// with the certificate this connection was served with and the client's.
// The attempt is counted before the PIN is used and stays with the
// connection until pairing.pin_confirm (or the connection's end, a failed
// attempt). A second exchange while one is pending abandons both.
func (s *Server) pairingPinExchange(c rpc.Call, p *koewire.PairingPinExchangeParams) (*koewire.PairingPinExchangeResult, error) {
	if err := pinOverTunnel(c); err != nil {
		return nil, err
	}
	pw := s.cfg.Pairing
	if pw == nil {
		return nil, pairing.ErrClosed
	}
	conn, err := callConn(c)
	if err != nil {
		return nil, err
	}
	if prev := conn.takePINAttempt(); prev != nil {
		prev.Abandon()
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "a PIN exchange is already pending on this connection")
	}
	a, err := pw.StartPIN(pairing.PINExchange{
		SID:                  p.Sid,
		Share:                p.Share,
		DeviceName:           p.DeviceName,
		ServerCertificateDER: conn.ServedCertificateDER(),
		CertificateDER:       conn.CertificateDER(),
		Remote:               conn.RemoteAddr(),
		Client:               conn.ID(),
	})
	if err != nil {
		return nil, err
	}
	if !conn.setPINAttempt(a) {
		return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "the connection is closed")
	}
	return &koewire.PairingPinExchangeResult{Share: a.Share()}, nil
}

// pairingPinConfirm settles the connection's PIN exchange with the client's
// confirmation. The connection is not closed here but once the answer is
// out, and the client reconnects with its now trusted certificate.
func (s *Server) pairingPinConfirm(c rpc.Call, p *koewire.PairingPinConfirmParams) (*koewire.PairingPinConfirmResult, error) {
	if err := pinOverTunnel(c); err != nil {
		return nil, err
	}
	if s.cfg.Pairing == nil {
		return nil, pairing.ErrClosed
	}
	conn, err := callConn(c)
	if err != nil {
		return nil, err
	}
	afterSuccess(c, conn.Close)
	a := conn.takePINAttempt()
	if a == nil {
		return nil, pairing.ErrNoExchange
	}
	paired, tb, err := a.Confirm(p.Confirmation)
	if err != nil {
		return nil, err
	}
	return &koewire.PairingPinConfirmResult{
		DeviceID:          paired.Device.ID,
		EngineCertificate: paired.CertificateDER,
		Engine:            s.koewireEngineInfo(),
		Confirmation:      tb,
	}, nil
}

// pairedDevices is the trusted devices as device.list returns them. The
// route of a connected device is its latest connection's: tcp, or the
// Tailcat tunnel's path right now.
func (s *Server) pairedDevices() []koewire.PairedDevice {
	latest := map[string]*Conn{}
	clients := map[string]ClientState{}
	for _, c := range s.Conns() {
		if dev, ok := c.Device(); ok {
			if l := latest[dev.ID]; l == nil || c.connectedAt.After(l.connectedAt) {
				latest[dev.ID] = c
			}
			if st := c.Client(); st.Hello {
				clients[dev.ID] = st
			}
		}
	}
	list := s.cfg.Devices.List()
	out := make([]koewire.PairedDevice, 0, len(list))
	for _, d := range list {
		pd := koewire.PairedDevice{
			DeviceID:  d.ID,
			Name:      d.Name,
			PairedAt:  d.AddedAt.UnixMilli(),
			Connected: latest[d.ID] != nil,
		}
		if c := latest[d.ID]; c != nil {
			pd.Route = s.route(c)
		}
		if d.LastSeenAt != nil {
			t := d.LastSeenAt.UnixMilli()
			pd.LastSeenAt = &t
		}
		if st, ok := clients[d.ID]; ok {
			pd.Client = st.ClientInfo()
			pd.DeviceCapabilities = st.DeviceCapabilities
		}
		out = append(out, pd)
	}
	return out
}

// route is the path of a device's connection c (nil when unknown).
func (s *Server) route(c *Conn) *koewire.DeviceRoute {
	var r koewire.DeviceRoute
	switch c.Transport() {
	case TransportTCP:
		r = koewire.DeviceRouteTcp
	case TransportTailcat:
		if s.cfg.TunnelRoute != nil {
			r = s.cfg.TunnelRoute(c.Principal().NodeKey)
		}
	}
	if r == "" {
		return nil
	}
	return &r
}

// register registers the Dispatcher's methods on the server's registry.
func (d *Dispatcher) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCEngineInfo, d.engineInfo)
	rpc.Handle(reg, koewire.RPCProjectList, func(rpc.Call, *koewire.ProjectListParams) (*koewire.ProjectListResult, error) {
		projects := d.mgr.Projects()
		next := session.NextProjectColor(projects)
		return &koewire.ProjectListResult{Projects: projects, NextColor: &next}, nil
	})
	rpc.Handle(reg, koewire.RPCProjectCreate, d.projectCreate)
	rpc.Handle(reg, koewire.RPCProjectSetContext, d.projectSetContext)
	rpc.Handle(reg, koewire.RPCProjectImage, d.projectImage)
	rpc.Handle(reg, koewire.RPCProjectSetImage, d.projectSetImage)
	rpc.Handle(reg, koewire.RPCProjectUpdate, d.projectUpdate)
	rpc.Handle(reg, koewire.RPCProjectDelete, d.projectDelete)
	rpc.Handle(reg, koewire.RPCProjectReorder, d.projectReorder)
	rpc.Handle(reg, koewire.RPCFoldersList, d.foldersList)
	rpc.Handle(reg, koewire.RPCAgentsStarting, func(c rpc.Call, _ *koewire.AgentsStartingParams) (*koewire.AgentsStartingResult, error) {
		return d.mgr.StartingAgents(c.Ctx), nil
	})
	rpc.Handle(reg, koewire.RPCSessionCreate, d.sessionCreate)
	rpc.Handle(reg, koewire.RPCKoeEnsure, d.koeEnsure)
	RegisterKoeAgent(d.ctx, reg, d.mgr, d.log)
	rpc.Handle(reg, koewire.RPCSessionVoiceExchange, d.voiceExchange)
	rpc.Handle(reg, koewire.RPCSessionList, func(rpc.Call, *koewire.SessionListParams) (*koewire.SessionListResult, error) {
		return &koewire.SessionListResult{Sessions: d.mgr.Sessions()}, nil
	})
	rpc.Handle(reg, koewire.RPCSessionQueue, d.sessionQueue)
	rpc.Handle(reg, koewire.RPCSessionSetWebView, d.sessionSetWebView)
	RegisterSessionCalls(reg, d.mgr, SessionCallHooks{
		Ctx:    d.ctx,
		Origin: d.originOf,
		Sent:   func(c rpc.Call, id string) { d.server().notePrompt(id, c) },
	})
	rpc.Handle(reg, koewire.RPCTerminalSubscribe, d.terminalSubscribe)
	rpc.Handle(reg, koewire.RPCTerminalUnsubscribe, d.terminalUnsubscribe)
	rpc.Handle(reg, koewire.RPCTerminalResize, d.terminalResize)
	rpc.Handle(reg, koewire.RPCTerminalDrive, d.terminalDrive)
	rpc.Handle(reg, koewire.RPCTerminalRelease, d.terminalRelease)
	rpc.Handle(reg, koewire.RPCSessionOpenView, d.sessionOpenView)
	rpc.Handle(reg, koewire.RPCTerminalClose, d.terminalClose)
	rpc.Handle(reg, koewire.RPCTerminalPasteImages, d.terminalPasteImages)
}

func (d *Dispatcher) engineInfo(_ rpc.Call, p *koewire.EngineInfoParams) (*koewire.EngineInfoResult, error) {
	srv := d.server()
	fp := srv.cfg.Identity.FingerprintHex()
	res := &koewire.EngineInfoResult{Fingerprint: &fp, Engine: srv.koewireEngineInfo(), Capabilities: srv.KoeWireCapabilities()}
	if p.Debug != nil && *p.Debug {
		res.Debug = &koewire.EngineDebugInfo{
			Goroutines:     int64(runtime.NumGoroutine()),
			RssBytes:       residentBytes(),
			OpenFds:        openFDs(),
			ChildProcesses: int64(len(d.mgr.Host().Processes())),
		}
	}
	return res, nil
}

func (d *Dispatcher) projectCreate(c rpc.Call, p *koewire.ProjectCreateParams) (*koewire.ProjectCreateResult, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "name: empty")
	}
	root, err := expandPath(p.RootDirectory)
	if err == nil && !filepath.IsAbs(root) {
		err = errors.New("not an absolute path")
	}
	if err != nil {
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("bad path %q: %v", p.RootDirectory, err), texts.ProjectBadPath(p.RootDirectory, err.Error()))
	}
	id, err := rpc.NewID(p.ID)
	if err != nil {
		return nil, err
	}
	req := session.NewProjectRequest{ID: id, Name: name, Root: root, MakeRoot: true, Main: session.CreateRequest{Origin: d.originOf(c)}}
	if p.Color != nil {
		req.Color = *p.Color
	}
	if p.Icon != nil {
		req.Icon = *p.Icon
	}
	if p.Agent != nil {
		req.Agent = *p.Agent
	}
	if p.Model != nil {
		req.Model = *p.Model
	}
	if ms := p.MainSession; ms != nil {
		if ms.Name != nil {
			req.Main.Name = *ms.Name
		}
		if ms.Agent != nil {
			req.Main.Agent = *ms.Agent
		}
		if ms.Provider != nil {
			req.Main.Provider = *ms.Provider
		}
		if ms.Model != nil {
			req.Main.Model = *ms.Model
		}
		if ms.Cwd != nil && strings.TrimSpace(*ms.Cwd) != "" {
			// Absolute, or relative to the root (NewProject), as
			// session.create's.
			if req.Main.Cwd, err = expandPath(*ms.Cwd); err != nil {
				return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("bad path %q: %v", *ms.Cwd, err), texts.ProjectBadPath(*ms.Cwd, err.Error()))
			}
		}
		req.Start = ms.Start != nil && *ms.Start
	}
	created, main, err := d.mgr.NewProject(d.ctx, req)
	if main.ID() == "" {
		// Nothing saved: why, as session.create says it for the session.
		var fe *session.FolderError
		switch {
		case errors.As(err, &fe):
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("bad path %q: %v", fe.Path, fe.Err), texts.ProjectBadPath(fe.Path, fe.Err.Error()))
		case errors.Is(err, session.ErrProjectName):
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.ProjectNameNotAllowed())
		}
		if rerr := d.sessionCreateError(err, req.Main); rerr != nil {
			return nil, rerr
		}
		d.log.Error("cannot save project", "err", err)
		return nil, err
	}
	if err != nil {
		// Saved, and its agent did not start: the session says why, as
		// any session whose start failed.
		d.log.Warn("project created; its main session did not start", "project", created.ID, "err", err)
	}
	d.log.Info("project created", "project", created.ID, "path", root, "main_session", main.ID())
	s, ok := d.mgr.Session(main.ID())
	if !ok {
		return nil, session.ErrNotFound // deleted meanwhile
	}
	return &koewire.ProjectCreateResult{Project: created, Session: s}, nil
}

func (d *Dispatcher) sessionCreate(c rpc.Call, p *koewire.SessionCreateParams) (*koewire.SessionCreateResult, error) {
	proj, ok := d.mgr.Project(p.ProjectID)
	if !ok {
		return nil, rpc.Fail(koewire.RPCErrorCodeNotFound, "no project "+p.ProjectID, texts.ProjectNotFound(p.ProjectID))
	}
	cwd, err := sessionCwd(&proj, p.Cwd)
	if err != nil {
		shown := ""
		if p.Cwd != nil {
			shown = *p.Cwd
		}
		return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, fmt.Sprintf("bad path %q: %v", shown, err), texts.ProjectBadPath(shown, err.Error()))
	}
	id, err := rpc.NewID(p.ID)
	if err != nil {
		return nil, err
	}
	req := session.CreateRequest{ID: id, Cwd: cwd, ProjectID: proj.ID, Origin: d.originOf(c)}
	if p.Name != nil {
		req.Name = *p.Name
	}
	if p.PermissionMode != nil {
		req.PermissionMode = *p.PermissionMode
	}
	if p.Provider != nil {
		req.Provider = *p.Provider
	}
	if p.ResumeAgentSessionID != nil {
		req.ResumeAgentSessionID = *p.ResumeAgentSessionID
	}
	if p.Model != nil {
		req.Model = *p.Model
	}
	if p.Agent != nil {
		req.Agent = *p.Agent
	}
	rec, err := d.mgr.Create(d.ctx, req)
	if err != nil {
		// An agent's refusal says so only when nothing was saved.
		var ae *provider.AgentError
		if !errors.As(err, &ae) || rec.ID() == "" {
			if rerr := d.sessionCreateError(err, req); rerr != nil {
				return nil, rerr
			}
		}
		d.log.Error("cannot create session", "project", proj.ID, "err", err)
		return nil, rpc.Fail(koewire.RPCErrorCodeInternal, "cannot start the session: "+err.Error(), startFailedText(err))
	}
	d.log.Info("session created", "session", rec.ID(), "project", proj.ID, "client", c.Principal.ClientID)
	s, ok := d.mgr.Session(rec.ID())
	if !ok {
		return nil, session.ErrNotFound // deleted meanwhile
	}
	return &koewire.SessionCreateResult{Session: s}, nil
}

// sessionCreateError is how KoeWire says why a session of req was not
// made (session.create, and project.create's main session), nothing
// saved; nil for an error it has no answer for.
func (d *Dispatcher) sessionCreateError(err error, req session.CreateRequest) error {
	var ae *provider.AgentError
	switch {
	case errors.As(err, &ae):
		// The catalogue's agent: unknown or of another provider is
		// invalid_params, not installed unavailable.
		code := koewire.RPCErrorCodeInvalidParams
		if errors.Is(err, provider.ErrAgentNotInstalled) {
			code = koewire.RPCErrorCodeUnavailable
		}
		message := ae.Err.Error()
		if req.Agent != "" {
			message = "agent " + req.Agent + ": " + message
		}
		return rpc.Fail(code, message, ae.Text)
	case errors.Is(err, session.ErrKoePermissionMode):
		return KoePermissionModeFixed()
	case errors.Is(err, ids.ErrTaken):
		return err
	case session.IsNameError(err):
		return rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.SessionNameNotAllowed())
	case errors.Is(err, session.ErrNoProvider):
		// Says which agent: "codex" when its CLI is missing or older
		// than the minimum; the catalogue's id when only that was asked
		// (project.create's main_session on an engine without the
		// catalogue).
		agent := string(req.Provider)
		if agent == "" {
			agent = strings.TrimSpace(req.Agent)
		}
		return rpc.Fail(koewire.RPCErrorCodeUnavailable, fmt.Sprintf("%v: this engine cannot run the agent %s", err, agent), texts.ProviderUnavailable(agent))
	}
	return nil
}

// KoePermissionModeFixed is session.ErrKoePermissionMode as KoeWire says it:
// Koe's permission mode is fixed, with its localized text.
func KoePermissionModeFixed() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeInvalidParams, session.ErrKoePermissionMode.Error(), texts.KoePermissionModeFixed())
}

// koeEnsure is Koe: the engine's orchestrator, created and started the
// first time.
func (d *Dispatcher) koeEnsure(c rpc.Call, p *koewire.KoeEnsureParams) (*koewire.KoeEnsureResult, error) {
	dir := ""
	if p.Path != nil {
		dir = *p.Path
	}
	rec, created, err := d.mgr.EnsureKoe(d.ctx, dir)
	if err != nil {
		switch {
		case errors.Is(err, session.ErrKoeFolder):
			return nil, rpc.Fail(koewire.RPCErrorCodeInvalidParams, err.Error(), texts.ProjectBadPath(dir, err.Error()))
		case errors.Is(err, session.ErrKoePermissionMode):
			return nil, KoePermissionModeFixed()
		case errors.Is(err, session.ErrNoProvider):
			// Koe's agent and why it cannot run; Claude Code when no agent
			// can run Koe.
			if ae, ok := errors.AsType[*session.KoeAgentError](err); ok && ae.ID != "" {
				return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, err.Error(), ae.Text())
			}
			return nil, rpc.Fail(koewire.RPCErrorCodeUnavailable, err.Error(), texts.ProviderUnavailable(string(koewire.AgentProviderClaudeCode)))
		case rec.ID() == "":
			d.log.Error("cannot create Koe", "err", err)
			return nil, rpc.Fail(koewire.RPCErrorCodeInternal, "cannot create Koe: "+err.Error(), texts.SessionStartFailed(err.Error()))
		}
		d.log.Error("cannot start Koe", "session", rec.ID(), "err", err)
		return nil, rpc.Fail(koewire.RPCErrorCodeInternal, "cannot start Koe: "+err.Error(), texts.SessionStartFailed(err.Error()))
	}
	if created {
		d.log.Info("Koe created", "session", rec.ID(), "path", rec.Session.FullPath, "client", c.Principal.ClientID)
	}
	s, _ := d.mgr.Session(rec.ID())
	return &koewire.KoeEnsureResult{Session: s, Created: created}, nil
}

// sessionSetWebView shows a page next to the session's chat, or none when
// web_view is absent; every client sees it through session.patch.
func (d *Dispatcher) sessionSetWebView(_ rpc.Call, p *koewire.SessionSetWebViewParams) (*koewire.SessionSetWebViewResult, error) {
	if w := p.WebView; w != nil && strings.TrimSpace(w.URL) == "" {
		return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "web_view.url: empty")
	}
	return nil, d.mgr.SetWebView(p.SessionID, p.WebView)
}

// WatchesChat reports whether the connection clientID gets the chat of the
// session (Server.WatchesChat).
func (d *Dispatcher) WatchesChat(clientID, sessionID string) bool {
	return d.server().WatchesChat(clientID, sessionID)
}

// CallOrigin is who sends call c, for the methods registered outside the
// server (the decision inbox's answers): the rule session.send uses
// (originOf), never a copy of it.
func (d *Dispatcher) CallOrigin(c rpc.Call) provenance.Origin { return d.originOf(c) }

// originOf is who typed what call c sends (Dispatcher.origin): its
// trusted device, or the client by its connection.
func (d *Dispatcher) originOf(c rpc.Call) provenance.Origin {
	if conn, err := callConn(c); err == nil {
		return d.origin(conn)
	}
	p := c.Principal
	if p.Role == rpc.RoleDevice && p.DeviceID != "" {
		return provenance.Device(p.DeviceID, p.DeviceID)
	}
	return localOrigin(p, p.ClientID, string(p.Role))
}
