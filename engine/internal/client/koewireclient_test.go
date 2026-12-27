// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package client_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The KoeWire client against a real server on a local socket: welcome, typed
// calls checked against koewire.Methods, events, and resync by boot_id.
func TestKoeWireClientCallsEventsAndResync(t *testing.T) {
	srv, sock := testclient.LocalServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := client.Dial(ctx, client.Options{Socket: sock, DeviceName: "prueba", AppVersion: "1.0"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if c.Welcome == nil || !c.Welcome.Authenticated || c.Welcome.ClientID == "" || c.BootID() == "" || c.Auth.ProtocolVersion != koewire.ProtocolVersion || c.Auth.MinProtocolVersion != koewire.MinProtocolVersion {
		t.Fatalf("auth_status %+v, welcome %+v", c.Auth, c.Welcome)
	}

	ping, err := client.Call(ctx, c, koewire.RPCEnginePing, nil)
	if err != nil || ping.Ts == 0 {
		t.Fatalf("engine.ping: %+v, %v", ping, err)
	}
	devices, err := c.Devices(ctx)
	if err != nil || len(devices) != 0 {
		t.Fatalf("device.list: %v, %v", devices, err)
	}

	// An event, then a resync from before it: replayed with its seq.
	if err := srv.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed("hola")}); err != nil {
		t.Fatal(err)
	}
	f, err := c.Next(ctx)
	if n, ok := f.Msg.(*koewire.EngineNotice); err != nil || !ok || n.Message.Text != "Could not complete the action: hola" || f.Seq == nil {
		t.Fatalf("event %+v, %v", f, err)
	}
	seq := int64(*f.Seq)
	done, replayed, err := c.Resync(ctx, seq-1, c.BootID())
	if err != nil || done.Gap || len(replayed) != 1 || *replayed[0].Seq != uint64(seq) {
		t.Fatalf("resync: %+v, %d frames, %v", done, len(replayed), err)
	}
	// Another boot: a gap, nothing replayed.
	done, replayed, err = c.Resync(ctx, seq-1, "other-boot")
	if err != nil || !done.Gap || len(replayed) != 0 {
		t.Fatalf("resync of another boot: %+v, %d frames, %v", done, len(replayed), err)
	}
}

// Over TCP the engine's certificate is always pinned.
func TestKoeWireClientNeedsAPin(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := client.Dial(ctx, client.Options{Engine: &client.Engine{Hosts: []string{"127.0.0.1"}, Port: 1}})
	if !errors.Is(err, client.ErrNoPin) {
		t.Fatalf("dial without a pin: %v", err)
	}
}
