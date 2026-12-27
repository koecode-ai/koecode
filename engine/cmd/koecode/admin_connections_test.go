// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"koecode.ai/engine/internal/discovery"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

func checkConnectionCommand(t *testing.T, r *serveRun, args []string, want ...string) {
	t.Helper()
	code, out, errOut := r.cli(t, args...)
	if code != 0 {
		t.Fatalf("%v: %d %s", args, code, errOut)
	}
	rest := out
	for _, part := range want {
		var ok bool
		_, rest, ok = strings.Cut(rest, part)
		if !ok {
			t.Fatalf("%v: missing or out of order %q in %s", args, part, out)
		}
	}
}

func TestAddressCommand(t *testing.T) {
	data, cwd := t.TempDir(), t.TempDir()
	start := func() *serveRun {
		return startServeFlags(t, data, cwd, script.Script{}, func(h *serveHooks) {
			h.hosts = func(context.Context) pairlink.LinkHosts {
				return pairlink.LinkHosts{Hostname: "studio", IPs: []string{"192.0.2.1", "2001:db8::1"}}
			}
		}, []string{serveTCP, serveRemoteUnset, serveLocalNetworkUnset})
	}
	r := start()
	checkConnectionCommand(t, r, []string{"local-network", "address", "office.example"}, "network: off", "Direct addresses: none", "Additional address: office.example")
	checkConnectionCommand(t, r, []string{"local-network", "on"}, "office.example:")
	checkConnectionCommand(t, r, []string{"local-network", "address", "new.example:123"}, "network: on", "new.example:123 (additional)")
	for _, value := range []string{"", "localhost", "127.0.0.1", "a,b", "bad host", "x:65536", "https://secret@host/path", "a\nb"} {
		if code, out, msg := r.cli(t, "local-network", "address", value); code != 2 || strings.Contains(out+msg, "secret") {
			t.Fatalf("invalid address: %d %s%s", code, out, msg)
		}
	}
	r.stopServe(t)
	r = start()
	port := fmt.Sprint(portOfAddr(r.engine.tcpAddr))
	checkConnectionCommand(t, r, []string{"local-network", "status"}, "network: on", "studio.local:"+port+" (local_name)", "studio:"+port+" (short_name)", "new.example:123 (additional)", "192.0.2.1:"+port+" (ip)", "[2001:db8::1]:"+port+" (ip)", "mDNS announcement: off")
	checkConnectionCommand(t, r, []string{"local-network", "address", "none"}, "network: on", "Additional address: none")
	r.stopServe(t)
	r = start()
	checkConnectionCommand(t, r, []string{"local-network", "status"}, "Additional address: none")
}

func TestConnectionStatusAnnouncement(t *testing.T) {
	for _, state := range []discovery.State{discovery.Announced, discovery.Denied} {
		t.Run(string(state), func(t *testing.T) {
			r, c, _ := discoveryServe(t, state, 0)
			if code, _, msg := r.cli(t, "pair", "--json"); code != 0 {
				t.Fatal(msg)
			}
			waitAnnouncement(t, c, state)
			detail := "Service name: \"Office\""
			if state == discovery.Denied {
				detail = texts.AnnouncementDenied().Text
			}
			checkConnectionCommand(t, r, []string{"local-network", "status"}, "mDNS announcement: "+string(state), detail)
		})
	}
}

func TestRelayCommand(t *testing.T) {
	withRelayRoots(t, testRelayCommand)
}

func testRelayCommand(t *testing.T) {
	relay := newTestRelay(t)
	origin := relay.origin
	data, cwd := t.TempDir(), t.TempDir()
	start := func() *serveRun {
		return startServeFlags(t, data, cwd, script.Script{}, nil, []string{serveRemoteUnset, serveLocalNetworkUnset})
	}
	r := start()
	status := []string{"remote", "status"}
	waiting := texts.RemoteWaitingForDevice().Text
	checkConnectionCommand(t, r, status, "Remote access: on", waiting, "Relay: koecode")
	checkConnectionCommand(t, r, []string{"remote", "relay", "none"}, "Remote access: on", "State: off", texts.RemoteNoRelay().Text, "Relay: none")
	r.stopServe(t)
	r = start()
	checkConnectionCommand(t, r, status, "State: off", texts.RemoteNoRelay().Text, "Relay: none")
	checkConnectionCommand(t, r, []string{"remote", "relay", origin}, waiting, "Relay: own", origin)
	for _, value := range []string{"", "own", "http://host", "https://user:secret@host", "https://host/" + strings.Repeat("x", 2048), origin + "/missing?key=secret"} {
		if code, out, msg := r.cli(t, "remote", "relay", value); code == 0 || msg == "" || strings.Contains(out+msg, "secret") {
			t.Fatalf("invalid relay: %d %s%s", code, out, msg)
		}
	}
	r.stopServe(t)
	r = start()
	checkConnectionCommand(t, r, status, waiting, "Relay: own", origin)
	code, out, msg := r.cli(t, "remote", "relay", relay.url+"/private-map?token=secret")
	if code != 0 || !strings.Contains(out, relay.url+"/private-map") || strings.Contains(out+msg, "secret") {
		t.Fatalf("map: %d %s%s", code, out, msg)
	}
	checkConnectionCommand(t, r, []string{"remote", "relay", "koecode"}, waiting, "Relay: koecode")
}

func TestConnectionStatusSecrets(t *testing.T) {
	for _, raw := range []string{"https://user:secret@host", "https://host/#secret", "https://host:99999/secret"} {
		var out strings.Builder
		printRemote(&out, koewire.RemoteStatus{Relay: &koewire.Relay{Kind: koewire.RelayKindOwn, URL: &raw}})
		if strings.Contains(out.String(), "secret") {
			t.Error("invalid relay URL printed")
		}
	}
	var out strings.Builder
	printRemote(&out, koewire.RemoteStatus{State: koewire.RemoteStateRunning, Address: new("secret"), RelayFixed: new(true), Relay: &koewire.Relay{Kind: koewire.RelayKindOwn, URL: new("https://relay.example/map?token=secret")}})
	if strings.Contains(out.String(), "secret") || !strings.Contains(out.String(), "Relay: own (https://relay.example/map) (fixed at startup)") || !strings.Contains(out.String(), "Address: ready") {
		t.Fatal(out.String())
	}
}
