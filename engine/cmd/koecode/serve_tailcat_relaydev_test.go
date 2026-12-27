// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tailscale/tailcat"
	tskey "tailscale.com/types/key"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/testclient"
)

// relayDeviceEnv names the job file of TestRelayOnlyDeviceChild: set, the
// test binary is a relay-only device in a process of its own.
const relayDeviceEnv = "KOECODE_RELAY_DEVICE_JOB"

// relayDeviceJob is what a relay-only device does: claim the pairing with
// Token when set, then connect through the tunnel to TC with its
// certificate and call Calls.
type relayDeviceJob struct {
	TC, FP, Token, Name string
	NodeKey             []byte   // tskey.NodePrivate, as text
	CertDER             [][]byte // the device's certificate chain
	CertKey             []byte   // its private key, PKCS #8
	Calls               []string
}

// relayDeviceResult is what the device reports: the error code of each
// call ("" when it succeeded) and whether its welcome was authenticated.
type relayDeviceResult struct {
	Authenticated bool
	Codes         map[string]string
}

// relayDevice is a device whose UDP is off, so everything it sends goes
// through the DERP relay. TS_DEBUG_ALWAYS_USE_DERP does that, but it is
// global and read whenever a magicsock socket binds: in this process an
// engine that binds again while it is set swaps its socket for one that
// blocks forever without closing the old one, and its stop then hangs. The
// device therefore runs in a child process (this test binary, running
// TestRelayOnlyDeviceChild). It stays connected until the returned func
// is called, which ends it.
func relayDevice(t *testing.T, job relayDeviceJob, cert tls.Certificate, key tunnelKey) (relayDeviceResult, func()) {
	t.Helper()
	var err error
	job.CertDER = cert.Certificate
	if job.CertKey, err = x509.MarshalPKCS8PrivateKey(cert.PrivateKey); err != nil {
		t.Fatal(err)
	}
	if job.NodeKey, err = key.priv.MarshalText(); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	b, err := json.Marshal(job)
	if err != nil {
		t.Fatal(err)
	}
	jobFile := filepath.Join(dir, "job.json")
	if err := os.WriteFile(jobFile, b, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRelayOnlyDeviceChild$", "-test.count=1", "-test.v")
	cmd.Env = append(os.Environ(), relayDeviceEnv+"="+jobFile, "TS_DEBUG_ALWAYS_USE_DERP=true")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	end := sync.OnceFunc(func() {
		stdin.Close()
		select {
		case <-exited:
		case <-time.After(5 * time.Second):
			// Its Tailcat client may not close: the result is already in.
			_ = cmd.Process.Kill()
			<-exited
		}
		cancel()
	})
	t.Cleanup(end)

	resFile := jobFile + ".result"
	for {
		if b, err := os.ReadFile(resFile); err == nil && len(b) > 0 {
			var res relayDeviceResult
			if err := json.Unmarshal(b, &res); err != nil {
				t.Fatal(err)
			}
			return res, end
		}
		select {
		case err := <-exited:
			exited <- err
			t.Fatalf("the relay-only device ended (%v) before it connected:\n%s", err, out.String())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// TestRelayOnlyDeviceChild is the device of relayDevice; without its job
// it does nothing.
func TestRelayOnlyDeviceChild(t *testing.T) {
	jobFile := os.Getenv(relayDeviceEnv)
	if jobFile == "" {
		t.Skip("run by relayDevice in a process of its own")
	}
	b, err := os.ReadFile(jobFile)
	if err != nil {
		t.Fatal(err)
	}
	var job relayDeviceJob
	if err := json.Unmarshal(b, &job); err != nil {
		t.Fatal(err)
	}
	var k tskey.NodePrivate
	if err := k.UnmarshalText(job.NodeKey); err != nil {
		t.Fatal(err)
	}
	priv, err := x509.ParsePKCS8PrivateKey(job.CertKey)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: job.CertDER, PrivateKey: priv}

	derptest.NoCaptivePortal()
	cl := tailcat.NewClient(tailcat.Addr(job.TC))
	cl.Key = k
	cl.Logf = t.Logf
	// Not closed: a relay-only client's Close may never return, and the
	// process ends with the test.
	opts := testclient.Options{Addr: tailcatAddr, Certificate: &cert, FP: job.FP,
		NetDial: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return cl.DialTCPPort(ctx, pairlink.DefaultPort)
		}}
	if job.Token != "" {
		if _, e := testclient.Claim(t, opts, testclient.ClaimRequest{Token: job.Token, DeviceName: job.Name}); e != nil {
			t.Fatalf("pairing.claim through the relay: %+v", e)
		}
	}
	raw, err := testclient.Dial(testutil.Context(t, 30*time.Second), opts)
	if err != nil {
		t.Fatal(err)
	}
	dev := testclient.ConnectKoeWire(t, raw, true)
	res := relayDeviceResult{Authenticated: dev.Welcome != nil && dev.Welcome.Authenticated, Codes: map[string]string{}}
	for _, m := range job.Calls {
		res.Codes[m] = string(errCode(dev.Call(m, nil)))
	}
	b, err = json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	tmp := jobFile + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, jobFile+".result"); err != nil {
		t.Fatal(err)
	}
	// Connected until the parent closes stdin.
	_, _ = io.Copy(io.Discard, os.Stdin)
	raw.Close()
}
