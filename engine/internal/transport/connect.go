// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package transport

import (
	"net"
	"net/http"
	"time"

	"koecode.ai/engine/internal/identity"
)

// serveConnect hands a CONNECT to Config.Connect when it is the first
// request of a TLS connection of a trusted device served with the
// engine's identity as it is now, and closes it without an answer
// otherwise. It never takes an unauthenticated place (those are for
// pairing over the WebSocket), and once the certificate is trusted the
// connection stops counting as pending for its address, as a device's
// WebSocket does: a device's tunnels never fill MaxTCPPendingPerIP or the
// Tailcat tunnel's MaxTunnelPendingPerKey.
func (s *Server) serveConnect(w http.ResponseWriter, r *http.Request, nc net.Conn, first bool) {
	lc := limitConnOf(nc)
	var dev identity.Device
	why := ""
	switch {
	case lc == nil:
		why = "not a TLS listener"
	case s.cfg.Connect == nil:
		why = "not served"
	case !first:
		why = "not the connection's first request"
	case r.TLS == nil || len(r.TLS.PeerCertificates) == 0:
		why = "no certificate"
	default:
		d, ok := s.cfg.Devices.Lookup(r.TLS.PeerCertificates[0].Raw)
		switch {
		case !ok:
			why = "unknown certificate"
		case servedWith(nc) != s.cfg.Identity.ServingCertificate():
			why = "identity replaced"
		}
		dev = d
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		s.log.Info("loopback tunnel refused", "remote", r.RemoteAddr, "why", "connection cannot be taken over")
		panic(http.ErrAbortHandler)
	}
	conn, rw, err := hj.Hijack()
	if err != nil {
		s.log.Debug("connect hijack failed", "remote", r.RemoteAddr, "err", err)
		return
	}
	if why == "" && !lc.attach(nil) {
		why = "listener retired"
	}
	if why != "" {
		args := []any{"remote", r.RemoteAddr, "why", why}
		if dev.ID != "" {
			args = append(args, "device", dev.ID)
		}
		s.log.Info("loopback tunnel refused", args...)
		closeHijacked(conn)
		return
	}
	lc.admitted()
	// net/http left the header read's deadline; the tunnel has its own.
	_ = conn.SetDeadline(time.Time{})
	kind := lc.kind
	if kind == "" {
		kind = KindTCP
	}
	served := servedWith(nc)
	s.cfg.Connect(ConnectRequest{Device: dev, Conn: conn, Reader: rw.Reader, Request: r, Kind: kind,
		Current: func() bool { return served == s.cfg.Identity.ServingCertificate() }})
}

// closeHijacked closes a connection taken over from the HTTP server
// without an answer, and without waiting on its TLS close alert.
func closeHijacked(c net.Conn) {
	if nc, ok := c.(interface{ NetConn() net.Conn }); ok {
		_ = nc.NetConn().Close()
	}
	_ = c.Close()
}
