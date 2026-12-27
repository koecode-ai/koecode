// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/identity"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/remote"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

func TestClientPairLinkWrongKey(t *testing.T) {
	data := t.TempDir()
	if err := remote.SaveEnabled(data, false); err != nil {
		t.Fatal(err)
	}
	r := startServeFlags(t, data, t.TempDir(), script.Script{}, nil, []string{serveTCP})
	raw, _, done := openPairing(t, r)
	link, err := pairlink.ParseLink(raw)
	if err != nil {
		t.Fatal(err)
	}
	other, err := identity.LoadOrCreate(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	if link.FP == other.FingerprintHex() || link.Token == "" || link.Tailcat != "" {
		t.Fatal("expected a direct link with a token and a different key")
	}

	wrong, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer wrong.Close()
	link.Hosts = []string{"127.0.0.1", "::1"}
	link.Port = wrong.Addr().(*net.TCPAddr).Port

	checked := make(chan struct{})
	go func() {
		defer close(checked)
		checkWrongKeyServer(t, r, wrong, other, link.Addrs()[1])
	}()
	dir := t.TempDir()
	code, _, stderr := r.clientCLI(t, "pair", link.String(), "--config-dir", dir)
	<-checked
	if code != 0 {
		t.Fatalf("client pair: %d %s", code, stderr)
	}
	waitCode(t, done, "koecode pair")
	saved := clientJSON[[]client.Engine](t, r, "engines", "--config-dir", dir)
	if len(saved) != 1 || saved[0].EngineID != r.engine.id.EngineID() || saved[0].FP != link.FP ||
		saved[0].DeviceID == "" || saved[0].Port != link.Port || !slices.Equal(saved[0].Hosts, []string{"::1", "127.0.0.1"}) {
		t.Fatalf("saved engines: %+v", saved)
	}
}

func checkWrongKeyServer(t *testing.T, r *serveRun, wrong *net.TCPListener, other *identity.Identity, addr string) {
	// byReach races TCP probes. Only the wrong address can win. Open
	// the engine's second listener on ClientHello, before sending the
	// wrong certificate, so the very next dial can reach the engine.
	var presented bool
	cfg := &tls.Config{
		ClientAuth: tls.RequestClientCert,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			wrong.Close()
			good, err := r.engine.srv.ListenTLS(addr)
			if err != nil {
				return nil, err
			}
			go r.engine.srv.Serve(good)
			presented = true
			return other.ServingCertificate(), nil
		},
	}
	deadline := time.Now().Add(10 * time.Second)
	wrong.SetDeadline(deadline)
	for {
		c, acceptErr := wrong.Accept()
		if acceptErr != nil {
			t.Errorf("waiting for the wrong-key TLS attempt: %v", acceptErr)
			return
		}
		c.SetDeadline(deadline)
		conn := tls.Server(c, cfg)
		handshakeErr := conn.Handshake()
		if !presented && errors.Is(handshakeErr, io.EOF) {
			c.Close() // bare TCP probe
			continue
		}
		defer c.Close()
		if !presented {
			t.Errorf("failed to present wrong certificate: %v", handshakeErr)
			return
		}
		if len(conn.ConnectionState().PeerCertificates) != 0 {
			t.Error("wrong server received the client certificate")
		}
		// Even a single application byte (including the WebSocket
		// upgrade) is too much. No frame or token can precede it.
		if n, _ := conn.Read(make([]byte, 1)); n != 0 {
			t.Error("wrong server received application data")
		}
		if handshakeErr == nil || !strings.Contains(handshakeErr.Error(), "remote error: tls: bad certificate") {
			t.Errorf("expected the client's certificate rejection, got %v", handshakeErr)
		}
		return
	}
}
