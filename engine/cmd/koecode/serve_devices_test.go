// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"testing"
	"time"

	"koecode.ai/engine/internal/devices"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// `koecode serve` builds the device rpc service over
// its server and registry, ready for koecode mcp: a call for a
// session reaches the client that can do it, and its answer comes back.
func TestServeMakesDeviceRPCs(t *testing.T) {
	r := startServe(t, script.Script{})
	svc := r.engine.deviceRPC
	if svc == nil || svc.Timeout != devices.DefaultTimeout {
		t.Fatalf("device rpc service %+v, want one with the default timeout", svc)
	}

	ctx := testutil.Context(t, 10*time.Second)
	raw, err := testclient.Dial(ctx, testclient.Options{Socket: r.sock})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	c := testclient.NewKoeWire(t, raw, true)
	if _, _, err := c.Frame(ctx); err != nil { // auth_status
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindAndroid, DeviceName: "Pixel", AppVersion: "1.0"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC},
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityClipboard}})
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	testutil.Eventually(t, "the client listed", 5*time.Second, func() bool { return len(r.engine.srv.DeviceClients()) == 1 })

	const sid = "6f9619ff-8b86-d011-b42d-00c04fc964ff"
	type answer struct {
		v   any
		tg  devices.Target
		err error
	}
	done := make(chan answer, 1)
	go func() {
		v, tg, err := svc.Call(context.Background(), sid, koewire.MethodClipboardCopy, &koewire.ClipboardCopyParams{Text: "hola"})
		done <- answer{v, tg, err}
	}()
	call, _ := testclient.ExpectKoeWire(t, c, func(m *koewire.RPC) bool { return m.Method == koewire.MethodClipboardCopy })
	if call.Params["session_id"] != sid || call.Params["text"] != "hola" {
		t.Errorf("clipboard.copy params %v", call.Params)
	}
	c.SendKoeWire(&koewire.RPCResult{ID: call.ID, Result: map[string]any{"copied": true}})
	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if res, ok := got.v.(*koewire.ClipboardCopyResult); !ok || !res.Copied || got.tg.ClientID != c.Welcome.ClientID {
			t.Errorf("result %#v to %+v", got.v, got.tg)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the device rpc did not return")
	}
}
