// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tailcatnet

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"tailscale.com/tailcfg"
	"tailscale.com/types/key"

	"koecode.ai/engine/internal/testutil/derptest"
)

// relayName is the name the proxy tests give their relay. Names under
// .invalid never resolve (RFC 6761), so only a proxy that knows it reaches
// the relay, and reaching it proves the way went through the proxy.
const relayName = "relay.koecode.invalid"

// namedRegion is a test relay on 127.0.0.1:port known only by relayName.
func namedRegion(port int) *tailcfg.DERPRegion {
	return &tailcfg.DERPRegion{RegionID: derptest.RegionID, RegionCode: "test", Nodes: []*tailcfg.DERPNode{{
		Name: "900a", RegionID: derptest.RegionID, HostName: relayName,
		DERPPort: port, STUNPort: -1, InsecureForTests: true,
	}}}
}

// connectProxy is an HTTP proxy that takes CONNECT to relayName:port only,
// and carries it to 127.0.0.1:port; every other request is refused.
type connectProxy struct {
	url string

	mu       sync.Mutex
	tunnels  int  // CONNECTs to the relay carried
	refuse   bool // every CONNECT is answered 403
	refusals int
}

func startConnectProxy(t *testing.T, port int) *connectProxy {
	t.Helper()
	p := &connectProxy{}
	want := net.JoinHostPort(relayName, strconv.Itoa(port))
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		refuse := p.refuse
		if refuse || r.Method != http.MethodConnect || r.Host != want {
			p.refusals++
			p.mu.Unlock()
			http.Error(w, "refused", http.StatusForbidden)
			return
		}
		p.tunnels++
		p.mu.Unlock()
		up, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		down, buf, err := http.NewResponseController(w).Hijack()
		if err != nil {
			up.Close()
			return
		}
		if _, err := down.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
			up.Close()
			down.Close()
			return
		}
		go func() {
			_, _ = io.Copy(up, buf)
			up.Close()
		}()
		_, _ = io.Copy(down, up)
		down.Close()
	})}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { srv.Close() })
	p.url = "http://" + ln.Addr().String()
	return p
}

func (p *connectProxy) counts() (tunnels, refusals int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.tunnels, p.refusals
}

func (p *connectProxy) setRefuse(v bool) {
	p.mu.Lock()
	p.refuse = v
	p.mu.Unlock()
}

// setProxyEnv names proxyURL as the HTTPS proxy, with NO_PROXY noProxy,
// for this test only; "" for both is no proxy at all.
func setProxyEnv(t *testing.T, proxyURL, noProxy string) {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
		t.Setenv(k, "")
	}
	t.Setenv("HTTPS_PROXY", proxyURL)
	t.Setenv("NO_PROXY", noProxy)
}

// The check that a fixed relay answers goes through the proxy Tailcat
// uses: with HTTPS_PROXY a relay reached only through it answers, a proxy
// that refuses it is no relay, and NO_PROXY sends the check straight to
// the relay (which, known only by a name that never resolves, then does
// not answer either).
func TestProbeRelayThroughProxy(t *testing.T) {
	relay := derptest.Start(t, nil)
	region := namedRegion(relay.Nodes[0].DERPPort)
	px := startConnectProxy(t, region.Nodes[0].DERPPort)
	ctx := t.Context()

	setProxyEnv(t, "", "")
	if err := probeRelay(ctx, region); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("no proxy: %v, want ErrNoRelay (the name must not resolve)", err)
	}

	setProxyEnv(t, px.url, "")
	if err := probeRelay(ctx, region); err != nil {
		t.Fatalf("through the proxy: %v", err)
	}
	if tunnels, _ := px.counts(); tunnels != 1 {
		t.Fatalf("%d CONNECTs carried, want 1", tunnels)
	}

	px.setRefuse(true)
	if err := probeRelay(ctx, region); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("a proxy that refuses: %v, want ErrNoRelay", err)
	}
	if _, refusals := px.counts(); refusals != 1 {
		t.Fatalf("%d refusals, want 1", refusals)
	}
	px.setRefuse(false)

	setProxyEnv(t, px.url, ".koecode.invalid")
	if err := probeRelay(ctx, region); !errors.Is(err, ErrNoRelay) {
		t.Fatalf("NO_PROXY: %v, want ErrNoRelay", err)
	}
	if tunnels, _ := px.counts(); tunnels != 1 {
		t.Fatalf("NO_PROXY: %d CONNECTs carried, want still 1", tunnels)
	}
}

// proxyChildEnv tells TestTunnelThroughProxy's child the relay's port.
const proxyChildEnv = "KOECODE_TEST_TAILCAT_PROXY_RELAY_PORT"

// An engine and a device that reach their relay only through an HTTP
// proxy (HTTPS_PROXY, as in a company network that lets no UDP out)
// still get a tunnel: the engine starts, the device's connection carries
// bytes both ways, and the proxy carried the relay connections of both.
// Tailcat reads the proxy environment once per process, so the engine and
// the device run in a child process of this test with the proxy named.
func TestTunnelThroughProxy(t *testing.T) {
	if port := os.Getenv(proxyChildEnv); port != "" {
		tunnelThroughProxyChild(t, port)
		return
	}
	relay := derptest.Start(t, nil)
	port := relay.Nodes[0].DERPPort
	px := startConnectProxy(t, port)

	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestTunnelThroughProxy$", "-test.count=1", "-test.v")
	env := []string{}
	for _, kv := range os.Environ() {
		switch k, _, _ := strings.Cut(kv, "="); k {
		case "HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy", proxyChildEnv:
			continue
		}
		env = append(env, kv)
	}
	cmd.Env = append(env, "HTTPS_PROXY="+px.url, proxyChildEnv+"="+strconv.Itoa(port))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the child: %v\n%s", err, out)
	}
	// The engine's probe and its relay connection, and the device's.
	if tunnels, refusals := px.counts(); tunnels < 3 || refusals != 0 {
		t.Fatalf("the proxy carried %d CONNECTs to the relay and refused %d, want at least 3 and none\n%s", tunnels, refusals, out)
	}
}

// tunnelThroughProxyChild is the child of TestTunnelThroughProxy.
func tunnelThroughProxyChild(t *testing.T, portEnv string) {
	port, err := strconv.Atoi(portEnv)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	const tunnelPort = 8765
	n, err := Start(ctx, Config{StateDir: t.TempDir(), Port: tunnelPort, Region: namedRegion(port)})
	if err != nil {
		t.Fatalf("start behind the proxy: %v", err)
	}
	defer n.Close()
	go func() {
		for {
			c, err := n.Listener().Accept()
			if err != nil {
				return
			}
			go func() {
				defer c.Close()
				_, _ = io.Copy(c, c)
			}()
		}
	}()

	cl := NewClient(n.Address(), key.NewNode(), "", t.Logf)
	defer cl.Close()
	c, err := cl.DialTCPPort(ctx, tunnelPort)
	if err != nil {
		t.Fatalf("dial through the tunnel: %v", err)
	}
	defer c.Close()
	if err := c.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	msg := []byte("through the proxy")
	if _, err := c.Write(msg); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, len(msg))
	if _, err := io.ReadFull(c, got); err != nil || string(got) != string(msg) {
		t.Fatalf("echo %q %v", got, err)
	}
	// The address carries the region without its id: it is told by its
	// node.
	if r := cl.DERPRegion(); r == nil || len(r.Nodes) != 1 || r.Nodes[0].HostName != relayName {
		t.Fatalf("the device's relay region %+v, want the test relay", r)
	}
}

// A proxy URL that is not valid fails the check, and its error never
// carries the URL: the credentials in it would reach the log.
func TestProbeRelayBadProxyKeepsCredentials(t *testing.T) {
	const secret = "s3cr%et"
	setProxyEnv(t, "http://user:"+secret+"@proxy.koecode.invalid:8080", "")
	err := probeRelay(t.Context(), namedRegion(443))
	if !errors.Is(err, ErrNoRelay) {
		t.Fatalf("%v, want ErrNoRelay", err)
	}
	var unwrapped []error
	for e := err; e != nil; e = errors.Unwrap(e) {
		unwrapped = append(unwrapped, e)
	}
	for _, e := range unwrapped {
		if strings.Contains(e.Error(), secret) {
			t.Fatal("the proxy's password is in the error")
		}
	}
}
