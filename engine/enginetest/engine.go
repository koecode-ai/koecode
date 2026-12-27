// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package enginetest

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"
)

// NoRelayMap are the serve flags that keep a test engine off the real relay
// of remote access, which is on by default: a relay map where nothing
// answers. Serve passes them; a test that runs serve itself adds them.
var NoRelayMap = []string{"--tailcat-derp-map", "http://127.0.0.1:9/no-relay-map-in-tests.json"}

var (
	tcpRE = regexp.MustCompile(`TCP with mTLS: (\S+)`)
	// startedRE is the last line serve prints once it listens.
	startedRE = regexp.MustCompile(`(?m)^Log: `)
)

// Engine is a `koecode serve` process and its folders. Its data folder
// survives a stop, so it can serve again.
type Engine struct {
	Bin  string // the koecode binary
	Name string // --name
	Data string // --data-dir
	Sock string // --socket; keep its path short, a Unix socket's is limited
	Dir  string // the working directory of serve
	// Listen is serve's --listen: "" is none, 127.0.0.1:0 any free port on
	// loopback (TCP with mTLS, for pairing and paired devices). With an
	// address, Serve turns connections from the local network on, as the
	// user would: they are off by default.
	Listen string
	// Env is the whole environment of serve and of the clients: the caller
	// leaves out everything of the user's.
	Env []string

	// Proc is the running serve, and TCPAddr its TCP address ("" when it
	// listens on none), once Serve returns.
	Proc    *Process
	TCPAddr string
}

// Serve runs `koecode serve` and waits until it listens.
func (e *Engine) Serve(t testing.TB) {
	t.Helper()
	listen := e.Listen
	if listen == "" {
		listen = "none"
	} else {
		turnOnLocalNetwork(t, e.Data)
	}
	args := append([]string{"serve", "--data-dir", e.Data, "--socket", e.Sock, "--listen", listen, "--name", e.Name, "--debug"},
		NoRelayMap...)
	cmd := exec.Command(e.Bin, args...)
	cmd.Env, cmd.Dir = e.Env, e.Dir
	e.Proc = Start(t, "koecode serve", cmd, Options{Combined: true})
	proc := e.Proc
	t.Cleanup(func() {
		if !proc.Ended() {
			proc.Stop(t) // fails the test when it does not stop on SIGTERM
		}
	})
	e.Proc.WaitFor(t, startedRE)
	e.TCPAddr = ""
	if m := tcpRE.FindStringSubmatch(e.Proc.Out.String()); m != nil {
		e.TCPAddr = m[1]
	}
}

// LocalNetworkFile is the engine's setting of connections from the local
// network in its config folder, the data folder with --data-dir
// (internal/localnet.SettingsFile).
const LocalNetworkFile = "local-network.json"

// turnOnLocalNetwork keeps connections from the local network on in data,
// as the user turns them on: they are off by default, and a port opens
// only with them on.
func turnOnLocalNetwork(t testing.TB, data string) {
	t.Helper()
	if err := os.MkdirAll(data, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, LocalNetworkFile), []byte("{\"enabled\": true}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Logs is serve's output and its log file, for failure messages.
func (e *Engine) Logs() string {
	b, _ := os.ReadFile(filepath.Join(e.Data, "logs", "engine.log"))
	out := ""
	if e.Proc != nil {
		out = e.Proc.Out.String()
	}
	return out + "\n--- engine.log ---\n" + string(b)
}

// ClientArgs is `client <args>` with the engine's socket and data folder;
// --engine and --config-dir in args take it to TCP with mTLS, as a paired
// device.
func (e *Engine) ClientArgs(args ...string) []string {
	full := append([]string{"client"}, args...)
	return append(full, "--data-dir", e.Data, "--socket", e.Sock)
}

// Client runs `koecode client <args>` and returns its exit code and output.
func (e *Engine) Client(t testing.TB, args ...string) (int, string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Bin, e.ClientArgs(args...)...)
	cmd.Env = e.Env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("client %v did not end: %s\n%s", args, out.String(), errb.String())
	}
	return ExitCode(err), out.String(), errb.String()
}

// ClientJSON runs a client command with --json and decodes its output into
// out (nil: ignored), failing the test unless it succeeds.
func (e *Engine) ClientJSON(t testing.TB, out any, args ...string) {
	t.Helper()
	code, stdout, stderr := e.Client(t, append(args, "--json")...)
	if code != 0 {
		t.Fatalf("client %v: code %d\n%s%s\n--- engine ---\n%s", args, code, stdout, stderr, e.Logs())
	}
	if out != nil {
		if err := json.Unmarshal([]byte(stdout), out); err != nil {
			t.Fatalf("client %v: %v\n%s", args, err, stdout)
		}
	}
}

// Window is an open pairing window, as `koecode pair --json` prints it.
type Window struct {
	Address   string   `json:"address"`
	Addresses []string `json:"addresses"`
	Port      int      `json:"port"`
	FP        string   `json:"fp"`
	PIN       string   `json:"pin"`
	Link      string   `json:"link"`
	ExpiresAt int64    `json:"expires_at"`
}

// OpenWindow opens a pairing window with `koecode pair --json`, which
// prints it and returns, leaving it open until it expires or a device pairs.
func (e *Engine) OpenWindow(t testing.TB) Window {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, e.Bin, "pair", "--json", "--data-dir", e.Data, "--socket", e.Sock)
	cmd.Env = e.Env
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("koecode pair --json: %v\n%s%s", err, out.String(), errb.String())
	}
	var w Window
	if err := json.Unmarshal(out.Bytes(), &w); err != nil || w.PIN == "" {
		t.Fatalf("koecode pair --json (%v): %s", err, out.String())
	}
	return w
}

// Paired is the engine as a device paired with it knows it, from
// `koecode client pair --json`.
type Paired struct {
	Name     string `json:"name"`
	FP       string `json:"fp"` // SHA-256 of the engine's public key, hex
	DeviceID string `json:"device_id"`
}

// Pair pairs a new device by PIN over TCP with mTLS, as a phone does, with
// its client folder configDir, and returns the engine as the device knows
// it. The engine must listen (Listen).
func (e *Engine) Pair(t testing.TB, configDir, deviceName string) Paired {
	t.Helper()
	if e.TCPAddr == "" {
		t.Fatal("pairing needs the engine's TCP port: serve it with Listen")
	}
	w := e.OpenWindow(t)
	var p Paired
	e.ClientJSON(t, &p, "pair", "--host", e.TCPAddr, "--pin", w.PIN, "--config-dir", configDir, "--device-name", deviceName)
	if len(p.FP) != 64 || p.DeviceID == "" || p.FP != w.FP {
		t.Fatalf("paired %s: %+v (window %+v)", deviceName, p, w)
	}
	return p
}
