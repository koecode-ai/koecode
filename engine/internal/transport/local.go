// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"errors"
	"fmt"
	"net"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/rpc"
)

// peerCredentials reads a Unix peer's credentials; tests replace it.
var peerCredentials = platform.PeerCredentials

// peerProcs is the process table the peer is looked up in; tests replace it.
var peerProcs = platform.SystemProcs

// peerInfo is the peer's process: as read with its credentials when they
// carry it (Windows, one handle for both), else looked up by its pid.
func peerInfo(cred platform.PeerCred) (platform.ProcInfo, error) {
	if cred.Proc != nil {
		return *cred.Proc, nil
	}
	return peerProcs.Info(cred.PID)
}

// peerCommand reads the peer's executable, for the log; tests replace it.
var peerCommand = platform.ProcessCommand

// HeaderClient is the header of the WebSocket upgrade with which a local
// client declares what it is. Its only value with an effect
// is ClientDesktopApp; any other, or none, is today's local client. It is
// ignored on TCP.
const HeaderClient = "Koe-Client"

// ClientDesktopApp is the value of HeaderClient of the KoeCode desktop app
// (Linux, Windows): the ClientKind it says in hello, koewire.ClientKindDesktopApp.
// It is spelled out because internal/transport knows no protocol
// (internal/deps_test.go); internal/server's tests check the two agree.
const ClientDesktopApp = "desktop_app"

// localConn is an accepted local connection with its peer's credentials,
// read at accept time (always with a pid), and the start time of the
// peer's process then (0 for an Elevated peer, whose process is not read).
type localConn struct {
	net.Conn
	cred  platform.PeerCred
	start uint64
}

// localListener accepts only peers of the engine's own user; the others are
// closed at once, before any byte is read.
type localListener struct {
	net.Listener
	srv *Server
}

func (l *localListener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		cred, err := peerCredentials(c)
		if errors.Is(err, platform.ErrPeerGone) {
			// Nobody left to serve: a probe of whether an engine answers
			// (the Mac app's while it starts one, a second «koecode serve»).
			l.srv.log.Debug("local client hung up before it was accepted", "uid", cred.UID)
			c.Close()
			continue
		}
		if err != nil {
			l.srv.log.Warn("local client without credentials, rejected", "err", err)
			c.Close()
			continue
		}
		if !cred.SameUser() {
			l.srv.log.Warn("local client of another user, rejected", "uid", cred.UID, "pid", cred.PID)
			c.Close()
			continue
		}
		// The role is judged by the peer's process, so the engine must see
		// it. A peer without a pid cannot be judged and is refused rather
		// than taken for cli: on Linux, SO_PEERCRED gives pid 0 to a peer in
		// a pid namespace the engine's cannot see (an engine in a container
		// or sandbox, a client outside it), where no session, job or project
		// check could run.
		if cred.PID <= 0 {
			l.srv.log.Warn("local client whose pid the engine cannot see, rejected", "uid", cred.UID, "pid", cred.PID)
			c.Close()
			continue
		}
		// Its process must still be there to be judged: one gone already is
		// refused. An elevated client on Windows is not read: the engine
		// may not open its process, and it is judged by its pid alone
		// (platform.PeerCred.Elevated).
		if cred.Elevated {
			return &localConn{Conn: c, cred: cred}, nil
		}
		info, err := peerInfo(cred)
		if err != nil || info.Zombie {
			l.srv.log.Warn("local client whose process is gone, rejected", "pid", cred.PID, "err", err)
			c.Close()
			continue
		}
		return &localConn{Conn: c, cred: cred, start: info.Start}, nil
	}
}

// ListenUnix listens on the local socket at path (platform.ListenLocal,
// whose error wraps platform.ErrLocalInUse when another engine answers
// there) and admits only peers of the engine's own user.
func (s *Server) ListenUnix(path string) (net.Listener, error) {
	l, staleRemoved, err := platform.ListenLocal(path)
	if err != nil {
		return nil, err
	}
	if staleRemoved {
		s.log.Info("stale socket removed", "path", path)
	}
	return &localListener{Listener: l, srv: s}, nil
}

// CloseProjectProcess is the reason of the close (policy violation) that
// refuses a local client that is a project process (Config.ProcessOf).
const CloseProjectProcess = "project_process"

// admitLocal judges a local client of the engine's user: a process of one
// of the engine's sessions (by ancestry) has the session role, a process of
// a live plan agent's job (Config.JobOf) too, with its job and no session,
// the Mac app (by its code signature) mac_app, and anyone else cli; a cli
// that declared itself the desktop app (declared, the Koe-Client header)
// gets desktop_app on a system that gives it (platform.GrantsDesktopApp:
// Linux), and speaks as the user only when the engine runs with delegated
// cgroups (Config.DelegatedCgroups). The declaration is judged last, once
// every other check made the client a cli: a session's, a job's or a
// project's process never gets desktop_app. Any
// other process the engine runs for a project or a run is refused, with
// closeReason CloseProjectProcess: an agent can define and start one, and
// must not reach the engine through it with more than its session's
// authority. It
// fails closed: the judgement holds only if the process that connected is
// still the one accepted once it is made (the ancestry of a pid that exited
// reads as no session's, and a child it forked could be inside one);
// otherwise the client is refused rather than taken for cli. An elevated
// client of the user on Windows (platform.PeerCred.Elevated), whose
// process the engine may not open, is judged by its pid alone, against
// the jobs' lists of processes (platform.RootOf); once judged, its pid
// must still be one the engine may not open.
//
// A process has one owner at most, the nearest group the engine started
// above it (its cgroup first, on Linux): the engine starts every session,
// plan agent and project process itself, never one inside another, so the
// checks cannot both match. The session one runs first, then the job's.
func (s *Server) admitLocal(c *Conn, lc *localConn, declared bool) (ok bool, closeReason string) {
	c.peer.Kind = KindLocal
	c.peer.Cred = lc.cred
	c.peer.Remote = fmt.Sprintf("unix:pid=%d", lc.cred.PID)
	p := &c.peer.Principal
	p.Role, p.Local = rpc.RoleCLI, true
	if f := s.cfg.SessionOf; f != nil {
		if id, ok := f(lc.cred.PID); ok {
			p.Role, p.Session = rpc.RoleSession, id
		}
	}
	if f := s.cfg.JobOf; f != nil && p.Role != rpc.RoleSession {
		if id, ok := f(lc.cred.PID); ok {
			p.Role, p.Job = rpc.RoleSession, id
		}
	}
	if f := s.cfg.ProcessOf; f != nil && p.Role != rpc.RoleSession {
		if owner, ok := f(lc.cred.PID); ok {
			s.log.Warn("local client is a project process, refused", "client", c.id, "pid", lc.cred.PID, "owner", owner)
			p.Role = ""
			return false, CloseProjectProcess
		}
	}
	if p.Role != rpc.RoleSession {
		c.peer.Signing = platform.CodeSigningRole(lc.cred)
		if c.peer.Signing == platform.RoleMacApp {
			p.Role = rpc.RoleMacApp
		}
	}
	// Still the process accepted: the same creation time; for an elevated
	// client, still one the engine may not open (one that exited, or a
	// pid now of a process it can open, is not the client).
	info, err := peerProcs.Info(lc.cred.PID)
	if lc.cred.Elevated && !errors.Is(err, platform.ErrProcessDenied) ||
		!lc.cred.Elevated && (err != nil || info.Zombie || info.Start != lc.start) {
		s.log.Warn("local client whose process is gone, rejected", "client", c.id, "pid", lc.cred.PID, "err", err)
		p.Role, p.Session, p.Job = "", "", ""
		return false, ""
	}
	if declared {
		s.declaredDesktopApp(c, lc)
	}
	switch {
	case p.Role == rpc.RoleSession && p.Job != "":
		s.log.Info("local client is a plan agent's process", "client", c.id, "pid", lc.cred.PID, "job", p.Job)
	case p.Role == rpc.RoleSession:
		s.log.Info("local client is a session process", "client", c.id, "pid", lc.cred.PID, "session", p.Session)
	case p.Role == rpc.RoleDesktopApp:
		// Who got the role, to audit it: its executable, its
		// cgroup, and whether its words are the user's.
		exe, _, _ := peerCommand(lc.cred.PID)
		s.log.Info("local client is the desktop app", "client", c.id, "pid", lc.cred.PID, "exe", exe,
			"cgroup", peerProcs.Cgroup(lc.cred.PID), "delegated_cgroups", s.cfg.DelegatedCgroups, "user_origin", p.UserOrigin)
	case lc.cred.Elevated:
		s.log.Info("local client is elevated", "client", c.id, "pid", lc.cred.PID, "role", p.Role, "integrity", fmt.Sprintf("%#x", lc.cred.Integrity))
	default:
		s.log.Info("local client connected", "client", c.id, "pid", lc.cred.PID, "role", p.Role)
	}
	return true, ""
}

// declaredDesktopApp judges a local client admitted so far that declared
// itself the desktop app: only a cli becomes desktop_app (a session's or a
// job's process stays session, and the Mac app mac_app), and only on a
// system that gives the role. Otherwise the declaration gives nothing, and
// is logged.
func (s *Server) declaredDesktopApp(c *Conn, lc *localConn) {
	p := &c.peer.Principal
	if p.Role != rpc.RoleCLI || !platform.GrantsDesktopApp {
		s.log.Info("local client declared itself the desktop app; not given the role", "client", c.id, "pid", lc.cred.PID, "role", p.Role)
		return
	}
	p.Role, p.UserOrigin = rpc.RoleDesktopApp, s.cfg.DelegatedCgroups
}
