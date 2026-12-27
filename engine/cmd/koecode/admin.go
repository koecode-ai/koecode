// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The administration commands: koecode pair, status, devices, remote and
// local-network. All of
// them talk to the running engine over its local socket, as any local KoeWire
// client (internal/client), with the schema's rpc methods.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/tailcatnet"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// adminTimeout bounds each request of an administration command.
const adminTimeout = 10 * time.Second

// pairPoll is how often `koecode pair` checks whether a device paired.
var pairPoll = 500 * time.Millisecond

// pairCommand is `koecode pair`: it opens the pairing window, prints
// the PIN, the link and its QR, and waits until a device pairs or the
// window closes. With --json it prints the window as one JSON line
// (pairJSON) and returns at once, leaving the window open until it expires:
// that is what a script needs to pair a device of its own (the iOS app's
// simulator smoke test).
func pairCommand(env *cliEnv, args []string) int {
	r := adminRun(env)
	fs := newLocalFlagSet(env, "pair", &r.o.localFlags)
	asJSON := fs.Bool("json", false, "print the window as one JSON line and return without waiting")
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	// Not withEngine: the wait for a device outlasts the requests' deadline.
	sigCtx, stop := signalContext()
	defer stop()
	ctx, cancel := context.WithTimeout(sigCtx, adminTimeout)
	defer cancel()
	a, err := r.connect(ctx)
	if err != nil {
		return r.fail(err)
	}
	defer a.Close()

	before, err := a.Devices(ctx)
	if err != nil {
		return r.fail(err)
	}
	known := map[string]bool{}
	for _, d := range before {
		known[d.DeviceID] = true
	}
	w, err := openPairingWindow(sigCtx, env.stderr,
		func(ctx context.Context) (*koewire.PairingOpenResult, error) {
			return client.Call(ctx, a, koewire.RPCPairingOpen, nil)
		},
		a.RemoteStatus)
	if err != nil {
		return r.fail(err)
	}
	expires := time.UnixMilli(w.ExpiresAt)
	var msg cliTexts
	var poll func() bool
	if !*asJSON {
		var restore func() error
		msg, poll, restore = pairTerminal(env)
		if restore != nil {
			defer func() {
				if err := restore(); err != nil {
					r.fail(fmt.Errorf("the terminal's settings could not be restored: %w", err))
				}
			}()
		}
		if w.RelayState != nil && *w.RelayState == koewire.RemoteStateStarting {
			fmt.Fprintln(env.stdout, msg.relaystarting)
			fmt.Fprintln(env.stdout, "PIN:", w.Pin)
		}
	}
	for w.RelayState != nil && *w.RelayState == koewire.RemoteStateStarting && time.Now().Before(expires) {
		next, refreshErr := client.Call(sigCtx, a, koewire.RPCPairingOpen, &koewire.PairingOpenParams{RefreshLink: &w.Link})
		if refreshErr != nil {
			if *asJSON {
				return r.fail(refreshErr)
			}
			// A PIN claim closes the window during startup. Check devices below.
			break
		}
		w = next
	}
	if *asJSON {
		line, err := pairWindowJSON(*w)
		if err != nil {
			return r.fail(err)
		}
		fmt.Fprintf(env.stdout, "%s\n", line)
		return 0
	}
	if w.RelayState == nil || *w.RelayState != koewire.RemoteStateStarting {
		if w.RelayState != nil && *w.RelayState == koewire.RemoteStateFailed {
			fmt.Fprintln(env.stdout, msg.relayfailed)
		}
		msg.printPairing(env.stdout, *w, expires)
	}
	var keys <-chan time.Time
	if poll != nil {
		fmt.Fprintln(env.stdout, msg.copy)
		tick := time.NewTicker(60 * time.Millisecond)
		defer tick.Stop()
		keys = tick.C
	}
	devices := time.NewTicker(pairPoll)
	defer devices.Stop()

	for {
		select {
		case <-sigCtx.Done():
			// Ctrl-C closes the window it opened.
			cctx, ccancel := context.WithTimeout(context.Background(), 2*time.Second)
			_, _ = client.Call(cctx, a, koewire.RPCPairingClose, &koewire.PairingCloseParams{Link: &w.Link})
			ccancel()
			fmt.Fprintln(env.stdout, msg.cancelled)
			return 130
		case <-a.Done():
			return r.fail(r.noEngine(a.Err()))
		case <-keys:
			if poll() {
				msg.requestCopy(env.stdout, w.Link)
			}
			continue
		case <-devices.C:
		}
		// The session events the engine broadcast meanwhile are of no use
		// here: drop them instead of keeping them for the whole window.
		a.DropEvents()
		rctx, rcancel := context.WithTimeout(sigCtx, adminTimeout)
		list, err := a.Devices(rctx)
		rcancel()
		if err != nil {
			if sigCtx.Err() != nil {
				continue
			}
			return r.fail(err)
		}
		for _, d := range list {
			if !known[d.DeviceID] {
				fmt.Fprintf(env.stdout, msg.paired+"\n", d.Name, d.DeviceID)
				return 0
			}
		}
		if time.Now().After(expires) {
			fmt.Fprintln(env.stdout, msg.expired)
			return 1
		}
	}
}

// pairJSON is the line `koecode pair --json` prints.
// pairTunnelWait is how long koecode pair waits for remote access that is
// still starting, when the engine has no other way in (connections from the
// local network off): right after an install or a start, the tunnel may need
// longer than the engine's own wait for it in pairing.open.
var pairTunnelWait = 30 * time.Second

// openPairingWindow is pairing.open, asked again every second while the engine
// answers unavailable and its remote access is coming (tunnelComing), for up
// to pairTunnelWait; it says once on say that it waits. Any other answer, or
// remote access in any other state, is the result.
func openPairingWindow(ctx context.Context, say io.Writer,
	open func(context.Context) (*koewire.PairingOpenResult, error),
	remote func(context.Context) (koewire.RemoteStatus, error),
) (*koewire.PairingOpenResult, error) {
	deadline := time.Now().Add(pairTunnelWait)
	said := false
	for {
		w, err := withTimeout(ctx, open)
		re, ok := errors.AsType[*koewire.RPCError](err)
		if err == nil || !ok || re.Code != koewire.RPCErrorCodeUnavailable || !time.Now().Before(deadline) {
			return w, err
		}
		st, serr := withTimeout(ctx, remote)
		if serr != nil || !tunnelComing(st) {
			return nil, err
		}
		if !said {
			fmt.Fprintln(say, "Waiting for remote access to start…")
			said = true
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(time.Second):
		}
	}
}

// tunnelComing reports whether remote access in st comes with a new
// pairing.open: it is starting, or it is on and waits for a device to pair,
// which each pairing.open starts.
func tunnelComing(st koewire.RemoteStatus) bool {
	if st.State == koewire.RemoteStateStarting {
		return true
	}
	return st.Enabled && st.State == koewire.RemoteStateOff && st.Reason != nil && st.Reason.Code == texts.CodeRemoteWaitingForDevice
}

// withTimeout runs call with adminTimeout on top of ctx.
func withTimeout[R any](ctx context.Context, call func(context.Context) (R, error)) (R, error) {
	cctx, cancel := context.WithTimeout(ctx, adminTimeout)
	defer cancel()
	return call(cctx)
}

type pairJSON struct {
	// Address is the first host:port of the link, the one a device tries
	// first; Addresses are all of them, in the link's order. An engine
	// listening on 127.0.0.1 only is reached at 127.0.0.1:Port instead.
	Address   string   `json:"address"`
	Addresses []string `json:"addresses"`
	Port      int      `json:"port"`
	// FP is the SHA-256 of the engine's SPKI that the device pins.
	FP         string               `json:"fp"`
	PIN        string               `json:"pin"`
	Link       string               `json:"link"`
	RelayState *koewire.RemoteState `json:"relay_state,omitempty"`
	// ExpiresAt is when the window closes, in milliseconds since 1970 UTC;
	// Expires is the same instant in RFC 3339.
	ExpiresAt int64  `json:"expires_at"`
	Expires   string `json:"expires"`
}

// pairWindowJSON is the JSON line of an open pairing window.
func pairWindowJSON(res koewire.PairingOpenResult) ([]byte, error) {
	l, err := pairlink.ParseLink(res.Link)
	if err != nil {
		return nil, fmt.Errorf("the engine gave a pairing link that does not read (%s): %w", res.Link, err)
	}
	port := l.Port
	if port == 0 {
		port = pairlink.DefaultPort
	}
	// An engine reached only through Tailcat (--listen none) gives a link
	// with tc and no host: no address then.
	addrs := l.Addrs()
	address := ""
	if len(addrs) > 0 {
		address = addrs[0]
	} else {
		addrs = []string{}
	}
	// Without HTML escaping, so the link's & stays readable in the line.
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	err = enc.Encode(pairJSON{
		RelayState: res.RelayState,
		Address:    address,
		Addresses:  addrs,
		Port:       port,
		FP:         l.FP,
		PIN:        res.Pin,
		Link:       res.Link,
		ExpiresAt:  res.ExpiresAt,
		Expires:    time.UnixMilli(res.ExpiresAt).UTC().Format(time.RFC3339),
	})
	return bytes.TrimSuffix(b.Bytes(), []byte("\n")), err
}

func (msg cliTexts) printPairing(w io.Writer, res koewire.PairingOpenResult, expires time.Time) {
	fmt.Fprintln(w, msg.scan)
	fmt.Fprintln(w)
	pairlink.RenderQR(w, res.Link)
	fmt.Fprintln(w)
	fmt.Fprintf(w, "%s: %s\n", msg.link, res.Link)
	// No PIN without a port on the local network, where it pairs: the
	// code and the link are the way then.
	if res.Pin != "" {
		fmt.Fprintf(w, "PIN: %s\n", res.Pin)
	} else {
		fmt.Fprintln(w, msg.network)
	}
	fmt.Fprintf(w, msg.waiting+"\n", expires.Local().Format("15:04:05"))
}

// statusCommand is `koecode status`: the engine's identity, its
// sessions with their state, the connected devices and the paired ones.
func statusCommand(env *cliEnv, args []string) int {
	r := adminRun(env)
	fs := newLocalFlagSet(env, "status", &r.o.localFlags)
	if fs.Parse(args) != nil || !noArgs(env, fs) {
		return 2
	}
	return r.withEngine(adminTimeout, func(ctx context.Context, a *client.Conn) int {
		info, err := a.Info(ctx)
		if err != nil {
			return r.fail(err)
		}
		sessions, err := a.Sessions(ctx)
		if err != nil {
			return r.fail(err)
		}
		devices, err := a.Devices(ctx)
		if err != nil {
			return r.fail(err)
		}
		printStatus(env.stdout, info, a.Auth.ProtocolVersion, sessions, devices)
		return 0
	})
}

// printStatus prints `koecode status`.
func printStatus(out io.Writer, info *koewire.EngineInfoResult, protocol int64, sessions []koewire.Session, devices []koewire.PairedDevice) {

	eng := info.Engine
	fmt.Fprintf(out, "Engine: %s (engine_id %s)\n", eng.EngineName, eng.EngineID)
	fmt.Fprintf(out, "Version: %s · %s/%s · %s\n", eng.EngineVersion, eng.OS, eng.Arch, protocolName(protocol))
	fmt.Fprintln(out)
	fmt.Fprintf(out, "Sessions (%d):\n", len(sessions))
	if len(sessions) == 0 {
		fmt.Fprintln(out, "  (none)")
	}
	for _, s := range sessions {
		fmt.Fprintf(out, "  %s  %s  %s  %s\n", s.ID, s.Name, sessionStateText(s), s.Path)
	}
	connected := 0
	for _, d := range devices {
		if d.Connected {
			connected++
		}
	}
	fmt.Fprintln(out)
	fmt.Fprintf(out, "Connected devices: %d\n", connected)
	fmt.Fprintf(out, "Paired devices (%d):\n", len(devices))
	printDevices(out, devices)
}

// sessionStateText is a session's state in a word or two, in English: for
// `koecode status` and `koecode client sessions`. It reads the engine's
// classifier (session.StateName and session.WaitOf), which reads an older
// engine's session by its status and activity.
func sessionStateText(s koewire.Session) string {
	switch state := koewire.SessionState(session.StateName(s)); state {
	case koewire.SessionStateWorking:
		if tool := client.Deref(s.CurrentTool); tool != "" {
			return fmt.Sprintf("working (%s)", tool)
		}
		return "working"
	case koewire.SessionStateIdle:
		return "ready"
	case koewire.SessionStateWaitingForBackground:
		return "waiting for its background work"
	case koewire.SessionStateWaitingForUser:
		return waitStateText(s)
	default:
		return string(state)
	}
}

// waitStateText is what a session waiting for the user waits for: a
// permission (also a message it holds for approval), an answer, a dialog
// of its agent, or a block with its reason when the engine knows it.
func waitStateText(s koewire.Session) string {
	switch w, _ := session.WaitOf(s); w {
	case session.WaitPermission:
		return "waiting for permission"
	case session.WaitQuestion:
		return "waiting for an answer"
	}
	if session.InDialog(s) {
		return "waiting for a dialog"
	}
	if w := session.WaitingFor(s); w != nil && w.Reason != nil {
		return "blocked (" + strings.ReplaceAll(string(*w.Reason), "_", " ") + ")"
	}
	return "blocked"
}

func printDevices(out io.Writer, devices []koewire.PairedDevice) {
	if len(devices) == 0 {
		fmt.Fprintln(out, "  (none)")
	}
	for _, d := range devices {
		seen := "never"
		if d.LastSeenAt != nil {
			seen = formatMillis(*d.LastSeenAt)
		}
		conn := ""
		if d.Connected {
			conn = "connected"
		}
		fmt.Fprintln(out, strings.TrimRight(fmt.Sprintf("  %s  %s  paired %s  seen %s  %s", d.DeviceID, d.Name, formatMillis(d.PairedAt), seen, conn), " "))
	}
}

func formatMillis(ms int64) string {
	return time.UnixMilli(ms).Local().Format("2006-01-02 15:04")
}

// devicesCommand is `koecode devices list` and `koecode devices revoke <id>`.
// revoke takes the whole id or a prefix that names one device only.
func devicesCommand(env *cliEnv, args []string) int {
	r := adminRun(env)
	fs := newLocalFlagSet(env, "devices", &r.o.localFlags)
	fs.Usage = subcommandUsage(fs, "usage: koecode devices list | koecode devices revoke <id>")
	// Flags may come before or after the subcommand and the id.
	rest, err := parseArgs(fs, args)
	if err != nil {
		return 2
	}
	if len(rest) == 0 {
		fmt.Fprintln(env.stderr, "usage: koecode devices list | koecode devices revoke <id>")
		return 2
	}
	sub, rest := rest[0], rest[1:]
	switch {
	case sub == "list" && len(rest) == 0:
	case sub == "revoke" && len(rest) == 1:
	default:
		fmt.Fprintln(env.stderr, "usage: koecode devices list | koecode devices revoke <id>")
		return 2
	}

	return r.withEngine(adminTimeout, func(ctx context.Context, a *client.Conn) int {
		if sub == "list" {
			list, err := a.Devices(ctx)
			if err != nil {
				return r.fail(err)
			}
			printDevices(env.stdout, list)
			return 0
		}
		dev, err := a.Revoke(ctx, rest[0])
		if err != nil {
			return r.fail(err)
		}
		fmt.Fprintf(env.stdout, "Device «%s» revoked (%s)\n", dev.Name, dev.DeviceID)
		return 0
	})
}

const remoteUsage = "usage: koecode remote status | koecode remote on | koecode remote off | koecode remote rotate | koecode remote relay koecode|none|URL" +
	"\n  Use the KoeCode relays, disable the tunnel, or supply an HTTPS relay or relay map URL." +
	"\n  At the root URL the engine checks for a relay first, then a map. Other paths must serve a map."

// remoteCommand is `koecode remote status|on|off|rotate|relay`: the engine's
// remote access (Tailcat) through remote.status, remote.set and
// remote.rotate. It never prints the address, a secret that only the
// pairing link carries (koecode pair).
func remoteCommand(env *cliEnv, args []string) int {
	r := adminRun(env)
	fs := newLocalFlagSet(env, "remote", &r.o.localFlags)
	fs.Usage = subcommandUsage(fs, remoteUsage)
	rest, err := parseArgs(fs, args)
	if err != nil {
		return 2
	}
	var relay koewire.Relay
	timeout := 2 * adminTimeout
	if len(rest) == 2 && rest[0] == "relay" {
		switch rest[1] {
		case "koecode":
			relay.Kind = koewire.RelayKindKoecode
		case "none":
			relay.Kind = koewire.RelayKindNone
		default:
			source := tailcatnet.RelaySource{URL: rest[1]}
			if source.Validate() != nil {
				fmt.Fprintln(env.stderr, remoteUsage)
				return 2
			}
			relay = koewire.Relay{Kind: koewire.RelayKindOwn, URL: &source.URL}
			// Allow the engine's full relay verification deadline.
			timeout = 30*time.Second + adminTimeout
		}
	} else if len(rest) != 1 || !slices.Contains([]string{"status", "on", "off", "rotate"}, rest[0]) {
		fmt.Fprintln(env.stderr, remoteUsage)
		return 2
	}
	sub := rest[0]
	// rotate waits for the new tunnel (remote.RotateWait) on top of the
	// usual deadline.
	ctx, cancel := r.context(timeout)
	defer cancel()
	a, err := r.connect(ctx)
	if err != nil {
		return r.fail(err)
	}
	defer a.Close()
	var st koewire.RemoteStatus
	switch sub {
	case "status":
		st, err = a.RemoteStatus(ctx)
	case "on", "off":
		st, err = a.RemoteSet(ctx, sub == "on")
	case "relay":
		st, err = a.RemoteSetRelay(ctx, relay)
	case "rotate":
		st, err = a.RemoteRotate(ctx)
	}
	if err != nil {
		return r.fail(err)
	}
	if sub == "rotate" {
		fmt.Fprintln(env.stdout, "Remote address changed: the old one no longer leads to this engine.")
		fmt.Fprintln(env.stdout, "Paired devices keep their access; new devices need a new link (koecode pair).")
	}
	printRemote(env.stdout, st)
	return 0
}

// printRemote prints a RemoteStatus for `koecode remote`.
func printRemote(out io.Writer, st koewire.RemoteStatus) {
	setting := "off"
	if st.Enabled {
		setting = "on"
	}
	fmt.Fprintf(out, "Remote access: %s\n", setting)
	fmt.Fprintf(out, "State: %s\n", st.State)
	if st.Reason != nil {
		fmt.Fprintf(out, "Reason: %s\n", st.Reason.Text)
	}
	if relay := st.Relay; relay != nil {
		fmt.Fprintf(out, "Relay: %s", relay.Kind)
		if relay.Kind == koewire.RelayKindOwn && relay.URL != nil {
			source := tailcatnet.RelaySource{URL: *relay.URL}
			if display := source.DisplayURL(); display != "" {
				fmt.Fprintf(out, " (%s)", display)
			}
		}
		if st.RelayFixed != nil && *st.RelayFixed {
			fmt.Fprint(out, " (fixed at startup)")
		}
		fmt.Fprintln(out)
	}
	if st.RelayRegion != nil {
		fmt.Fprintf(out, "Relay region: %s\n", *st.RelayRegion)
	}
	if st.State == koewire.RemoteStateRunning && st.Address != nil {
		fmt.Fprintln(out, "Address: ready (the pairing link carries it: koecode pair)")
	}
}

const localNetworkUsage = "usage: koecode local-network status | koecode local-network on | koecode local-network off | koecode local-network address HOST[:PORT]|none" +
	"\n  Save one additional name or IP, or use none to clear it. Bracket IPv6 with a port, e.g. [2001:db8::1]:8765."

// localNetworkCommand is `koecode local-network status|on|off|address`: the user's
// setting of connections from the local network, through
// local_network.status and local_network.set. On, the engine opens its TCP
// port, and pairing windows carry a PIN; off, the default, devices reach
// it through remote access only.
func localNetworkCommand(env *cliEnv, args []string) int {
	r := adminRun(env)
	fs := newLocalFlagSet(env, "local-network", &r.o.localFlags)
	fs.Usage = subcommandUsage(fs, localNetworkUsage)
	rest, err := parseArgs(fs, args)
	if err != nil {
		return 2
	}
	var address string
	if len(rest) == 2 && rest[0] == "address" {
		if rest[1] != "none" {
			if _, _, err := pairlink.ParseAddress(rest[1]); err != nil || rest[1] == "" {
				fmt.Fprintln(env.stderr, localNetworkUsage)
				return 2
			}
			address = rest[1]
		}
	} else if len(rest) != 1 || !slices.Contains([]string{"status", "on", "off"}, rest[0]) {
		fmt.Fprintln(env.stderr, localNetworkUsage)
		return 2
	}
	sub := rest[0]
	return r.withEngine(adminTimeout, func(ctx context.Context, a *client.Conn) int {
		var st koewire.LocalNetworkStatus
		var err error
		switch sub {
		case "status":
			st, err = a.LocalNetworkStatus(ctx)
		case "address":
			st, err = a.LocalNetworkSetAddress(ctx, address)
		default:
			st, err = a.LocalNetworkSet(ctx, sub == "on")
		}
		if err != nil {
			return r.fail(err)
		}
		printLocalNetwork(env.stdout, st)
		return 0
	})
}

// printLocalNetwork prints a LocalNetworkStatus for `koecode local-network`.
func printLocalNetwork(out io.Writer, st koewire.LocalNetworkStatus) {
	setting := "off"
	if st.Enabled {
		setting = "on"
	}
	fmt.Fprintf(out, "Connections from the local network: %s\n", setting)
	port := string(st.Tcp.State)
	if st.Tcp.Address != nil {
		port += " (" + *st.Tcp.Address + ")"
	}
	fmt.Fprintf(out, "TCP port: %s\n", port)
	if st.Addresses != nil {
		if len(st.Addresses) == 0 {
			fmt.Fprintln(out, "Direct addresses: none")
		} else {
			fmt.Fprintln(out, "Direct addresses:")
			for _, addr := range st.Addresses {
				fmt.Fprintf(out, "  %s (%s)\n", net.JoinHostPort(addr.Host, strconv.FormatInt(addr.Port, 10)), addr.Kind)
			}
		}
	}
	if st.AdditionalAddress != nil {
		address := *st.AdditionalAddress
		if address == "" {
			address = "none"
		}
		fmt.Fprintf(out, "Additional address: %s\n", address)
	}
	if a := st.Announcement; a != nil {
		fmt.Fprintf(out, "mDNS announcement: %s\n", a.State)
		if a.Name != nil {
			fmt.Fprintf(out, "Service name: %q\n", *a.Name)
		}
		if a.Reason != nil {
			fmt.Fprintf(out, "Reason: %s\n", a.Reason.Text)
		}
	}
	if !st.Enabled {
		fmt.Fprintln(out, "Pairing with a PIN needs this on. Check remote access with koecode remote status.")
	}
}

// firstKoeWire is the first version of the protocol that is KoeWire.
const firstKoeWire = 4

// protocolName is how `koecode status` names the protocol the engine speaks:
// KoeWire, or the old protocol with its version for an engine older than
// KoeWire.
func protocolName(version int64) string {
	if version >= firstKoeWire {
		return "KoeWire"
	}
	return fmt.Sprintf("old protocol %d", version)
}
