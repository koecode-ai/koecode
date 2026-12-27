// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// `koecode pair --json`: it opens the pairing window as `koecode pair`
// does, prints it as one JSON line and returns at once, with the window
// still open. The iOS app's simulator smoke test reads the line to pair
// the simulator.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil/derptest"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

func TestServePairJSONColdRelay(t *testing.T) {
	region := derptest.Start(t, nil)
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, func(h *serveHooks) {
		h.tailcatRegion = region
	}, []string{serveTCP, serveRemoteUnset})
	code, out, _ := r.cli(t, "pair", "--json")
	var got pairJSON
	if code != 0 || json.Unmarshal([]byte(out), &got) != nil || got.RelayState == nil || *got.RelayState != koewire.RemoteStateRunning {
		t.Fatal("expected one ready pairing window")
	}
	link, err := pairlink.ParseLink(got.Link)
	if err != nil || link.Tailcat == "" || got.PIN == "" || r.engine.pairing.WindowGeneration() != 1 {
		t.Fatal("missing relay or replaced pairing window")
	}
}

func TestServePairJSONPrintsTheWindowAndLeavesItOpen(t *testing.T) {
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}}, nil)

	before := time.Now()
	code, out, errOut := r.cli(t, "pair", "--json")
	if code != 0 {
		t.Fatalf("koecode pair --json = %d, stderr %q", code, errOut)
	}
	if !strings.HasSuffix(out, "\n") || strings.Count(out, "\n") != 1 {
		t.Fatalf("want exactly one line, got %q", out)
	}
	if strings.Contains(out, `\u0026`) || !strings.Contains(out, "&p=") {
		t.Errorf("the link's & is escaped: %s", out)
	}
	var got pairJSON
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("not the pair JSON: %v\n%s", err, out)
	}

	link, err := pairlink.ParseLink(got.Link)
	if err != nil {
		t.Fatalf("link %q: %v", got.Link, err)
	}
	addr := r.engine.tcpAddr
	if want := fmt.Sprintf("127.0.0.1:%d", got.Port); addr != want || link.Port != got.Port {
		t.Errorf("port %d (link %d), engine on %s", got.Port, link.Port, addr)
	}
	if want := fmt.Sprintf("192.0.2.1:%d", got.Port); got.Address != want || len(got.Addresses) != 1 || got.Addresses[0] != want {
		t.Errorf("address %q, addresses %q, want %s", got.Address, got.Addresses, want)
	}
	if got.FP != r.engine.id.FingerprintHex() || link.FP != got.FP {
		t.Errorf("fp %q (link %q), want %q", got.FP, link.FP, r.engine.id.FingerprintHex())
	}
	if !regexp.MustCompile(`^\d{6}$`).MatchString(got.PIN) {
		t.Errorf("pin %q", got.PIN)
	}
	expires := time.UnixMilli(got.ExpiresAt)
	if !expires.After(before) || expires.After(before.Add(time.Hour)) {
		t.Errorf("expires_at %v, now %v", expires, before)
	}
	if want := expires.UTC().Format(time.RFC3339); got.Expires != want {
		t.Errorf("expires %q, want %q", got.Expires, want)
	}

	// The command returned, and the window is still open: a device pairs
	// with the printed PIN on the fixture listener.
	cert, err := testclient.NewCertificate("simulador")
	if err != nil {
		t.Fatal(err)
	}
	opts := testclient.Options{Addr: addr, Certificate: &cert, FP: got.FP}
	ok, e := testclient.Claim(t, opts, testclient.ClaimRequest{PIN: got.PIN, DeviceName: "simulador"})
	if e != nil {
		t.Fatalf("pairing by PIN with the printed PIN: %+v", e)
	}
	if ok.DeviceID == "" {
		t.Fatalf("pairing by PIN %+v", ok)
	}
}

func TestServePairJSONWithoutTCPFailsWithNoLine(t *testing.T) {
	r := startServeFlags(t, t.TempDir(), t.TempDir(), script.Script{}, nil, []string{"--listen", "none"})
	code, out, errOut := r.cli(t, "pair", "--json")
	if code == 0 || out != "" || !strings.Contains(errOut, "error:") {
		t.Fatalf("koecode pair --json without TCP = %d, stdout %q, stderr %q; want a failure and no line", code, out, errOut)
	}
}

// `koecode pair` prints the PIN with the code and the link, and leaves it
// out of a window without one (no port on the local network), saying how
// to have one.
func TestPrintPairingLeavesOutAnEmptyPIN(t *testing.T) {
	link := pairlink.Link{Hosts: []string{"127.0.0.1"}, Port: 8765, FP: strings.Repeat("ab", 32), Token: "t", Name: "motor"}.String()
	var with, without strings.Builder
	cliEN.printPairing(&with, koewire.PairingOpenResult{Pin: "123456", Link: link}, time.Now())
	cliEN.printPairing(&without, koewire.PairingOpenResult{Link: link}, time.Now())
	if !strings.Contains(with.String(), "PIN: 123456\n") {
		t.Fatalf("with a PIN:\n%s", with.String())
	}
	if strings.Contains(without.String(), "PIN:") || !strings.Contains(without.String(), "koecode local-network on") || !strings.Contains(without.String(), "Link: "+link) {
		t.Fatalf("without a PIN:\n%s", without.String())
	}
}
