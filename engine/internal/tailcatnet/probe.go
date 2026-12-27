// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"cmp"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"golang.org/x/net/http/httpproxy"
	"golang.org/x/net/proxy"
	"tailscale.com/tailcfg"
)

// relayProbeTimeout bounds the check that a fixed relay answers.
const relayProbeTimeout = 5 * time.Second

// probeRelay checks that a fixed relay takes connections: Tailcat itself
// would start without it and only fail to carry anything.
//
// It goes the way Tailcat's own connection to the relay goes, so that an
// engine behind a proxy is not told its relay is down: through the HTTP
// proxy that HTTPS_PROXY (or https_proxy) names for the relay, with NO_PROXY
// honoured, and otherwise straight to the relay, or through the SOCKS5 proxy
// of ALL_PROXY. It reads only the environment: on Windows, Tailcat also uses
// the system's proxy settings, which the probe does not see. Through an HTTP proxy the relay cannot be reached as a bare
// TCP port, so the probe is an HTTPS request, and any HTTP answer from the
// relay counts. The proxy environment is read on each probe.
func probeRelay(ctx context.Context, r *tailcfg.DERPRegion) error {
	var last error
	for _, n := range r.Nodes {
		if n == nil {
			continue
		}
		pctx, cancel := context.WithTimeout(ctx, relayProbeTimeout)
		err := probeNode(pctx, n)
		cancel()
		if err == nil {
			return nil
		}
		last = err
	}
	return fmt.Errorf("%w (%v)", ErrNoRelay, last)
}

// probeNode is probeRelay for one node of the relay.
func probeNode(ctx context.Context, n *tailcfg.DERPNode) error {
	port := n.DERPPort
	if port == 0 {
		port = 443
	}
	// The proxy is asked about the relay by name, as Tailcat asks it.
	byName := net.JoinHostPort(cmp.Or(n.HostName, n.IPv4, n.IPv6), strconv.Itoa(port))
	proxyURL, err := httpproxy.FromEnvironment().ProxyFunc()(&url.URL{Scheme: "https", Host: byName})
	if err != nil {
		// Not wrapped: the error quotes the proxy's URL, credentials and
		// all, and the start's error goes to the log.
		return errors.New("HTTPS_PROXY is not a valid proxy URL")
	}
	if proxyURL != nil {
		return probeThroughProxy(ctx, proxyURL, byName, n.InsecureForTests)
	}
	addr := net.JoinHostPort(cmp.Or(n.IPv4, n.IPv6, n.HostName), strconv.Itoa(port))
	d, ok := proxy.FromEnvironmentUsing(&net.Dialer{}).(proxy.ContextDialer)
	if !ok {
		return fmt.Errorf("the ALL_PROXY dialer cannot be cancelled")
	}
	c, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	return c.Close()
}

// probeThroughProxy asks the relay at hostPort for anything over HTTPS
// through the HTTP proxy proxyURL; insecure skips the relay's certificate
// check, as Tailcat does for a relay marked InsecureForTests.
func probeThroughProxy(ctx context.Context, proxyURL *url.URL, hostPort string, insecure bool) error {
	tr := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: insecure}, //nolint:gosec // G402: only for a relay marked InsecureForTests, as Tailcat itself
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, (&url.URL{Scheme: "https", Host: hostPort, Path: "/derp/probe"}).String(), nil)
	if err != nil {
		return err
	}
	res, err := (&http.Client{Transport: tr}).Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.Body.Close()
}
