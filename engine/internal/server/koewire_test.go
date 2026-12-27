// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"bytes"
	"compress/zlib"
	"context"
	"io"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// Native KoeWire (../protocol/schema/koewire/README.md, «Connection»): the choice of protocol by
// hello, welcome, what passes before authentication, the session role,
// events by topic with chat.watch, resync with boot_id, and terminals as
// streams.

func TestKoeWireHelloGetsWelcome(t *testing.T) {
	f := newFixture(t, nil)
	for _, binary := range []bool{true, false} {
		t.Run(map[bool]string{true: "msgpack", false: "json"}[binary], func(t *testing.T) {
			c, st := testclient.HelloKoeWire(t, f.dialLocal(t), binary)
			w, fr := testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
			if fr.Seq != nil {
				t.Errorf("welcome with seq %d", *fr.Seq)
			}
			if !w.Authenticated || w.ProtocolVersion != 5 || w.ClientID == "" || w.DeviceID != nil {
				t.Errorf("welcome %+v", w)
			}
			if w.Capabilities == nil || w.MaxFrameBytes != server.KoeWireMaxFrameBytes || w.LastSeq != int64(f.srv.CurrentKoeWireSeq()) {
				t.Errorf("welcome %+v", w)
			}
			if w.BootID == nil || *w.BootID != f.srv.BootID() || w.Engine.EngineID != f.id.EngineID() {
				t.Errorf("welcome boot_id %v engine %+v", w.BootID, w.Engine)
			}
			if st.Authenticated != true {
				t.Errorf("auth_status %+v", st)
			}
			res := c.Call(koewire.MethodEnginePing, nil)
			ping, err := koewire.RPCEnginePing.ParseResult(res)
			if err != nil || ping.Ts <= 0 {
				t.Errorf("engine.ping %+v %v", res, err)
			}
			// Errors carry a code and an English message.
			res = c.Call("nada.de.nada", nil)
			if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnknownMethod || !strings.Contains(res.Error.Message, "unknown method") {
				t.Errorf("unknown method answered %+v", res.Error)
			}
			res = c.Call(koewire.MethodDeviceRevoke, &koewire.DeviceRevokeParams{DeviceID: "11111111-2222-3333-4444-555555555555"})
			if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound || !strings.Contains(res.Error.Message, "no paired device") {
				t.Errorf("device.revoke of no device answered %+v", res.Error)
			}
		})
	}
}

// The engine says the kind of computer it runs on in every EngineInfo, and
// leaves it out when its system did not say.
func TestKoeWireEngineInfoSaysTheMachine(t *testing.T) {
	laptop := koewire.MachineKindLaptop
	for name, machine := range map[string]*koewire.MachineKind{"laptop": &laptop, "unknown": nil} {
		t.Run(name, func(t *testing.T) {
			f := newDispatchFixtureServer(t, script.Script{}, nil, nil, func(cfg *server.Config) { cfg.Machine = machine })
			c, w := f.koewireWelcome(t)
			info, err := koewire.RPCEngineInfo.ParseResult(c.Call(koewire.MethodEngineInfo, nil))
			if err != nil {
				t.Fatalf("engine.info: %v", err)
			}
			for what, got := range map[string]*koewire.MachineKind{"welcome": w.Engine.Machine, "engine.info": info.Engine.Machine} {
				if (got == nil) != (machine == nil) || got != nil && *got != *machine {
					t.Errorf("%s machine %v, want %v", what, got, machine)
				}
			}
		})
	}
}

// A hello of a newer protocol gets close {protocol_incompatible}, and the
// connection is closed after the grace (this client does not hang up).
func TestKoeWireIncompatibleHelloCloses(t *testing.T) {
	f := newFixture(t, func(cfg *server.Config) { cfg.OpeningGrace = 500 * time.Millisecond })
	c := testclient.NewKoeWire(t, f.dialLocal(t), true)
	authStatus(t, c.Client)
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion + 2, MinProtocolVersion: koewire.ProtocolVersion + 1, Client: koewire.ClientInfo{Kind: koewire.ClientKindWeb, DeviceName: "x", AppVersion: "9"}})
	cl, _ := testclient.ExpectKoeWire[koewire.Close](t, c, nil)
	if cl.Code != koewire.CloseCodeProtocolIncompatible || cl.Message == "" {
		t.Errorf("close %+v", cl)
	}
	if _, err := c.WaitClosed(ctxT(t)); err != nil {
		t.Errorf("not closed: %v", err)
	}
}

// Before authentication only pairing.claim and engine.ping pass (x-auth);
// anything else closes the connection with unauthorized. A claim that
// pairs closes it too, and the client comes back as a device.
func TestKoeWireBeforeAuthentication(t *testing.T) {
	f := newPairingFixture(t, nil)
	cert := newCert(t, "pixel")
	stranger := func() *testclient.KoeWire {
		c, st := testclient.HelloKoeWire(t, f.dialTLS(t, &cert), false)
		if st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonPairingRequired {
			t.Fatalf("auth_status %+v", st)
		}
		c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
		if c.Welcome.Authenticated || c.Welcome.DeviceID != nil || c.Welcome.ClientID == "" {
			t.Fatalf("welcome %+v", c.Welcome)
		}
		return c
	}

	c := stranger()
	if res := c.Call(koewire.MethodEnginePing, nil); res.Error != nil {
		t.Errorf("engine.ping before authentication: %+v", res.Error)
	}
	if res := c.Call(koewire.MethodPairingClaim, &koewire.PairingClaimParams{DeviceName: "Pixel", Token: "AAAAAAAAAAAAAAAAAAAAAA"}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodePairingClosed {
		t.Errorf("pairing.claim without a window: %+v", res)
	}
	c.SendKoeWire(&koewire.RPC{ID: "x", Method: koewire.MethodSessionList})
	cl, _ := testclient.ExpectKoeWire[koewire.Close](t, c, nil)
	if cl.Code != koewire.CloseCodeUnauthorized {
		t.Errorf("close %+v", cl)
	}
	if _, err := c.WaitClosed(ctxT(t)); err != nil {
		t.Errorf("not closed: %v", err)
	}

	// Any other frame closes it as well.
	c = stranger()
	bootID := f.srv.BootID()
	c.SendKoeWire(&koewire.Resync{LastSeq: 0, BootID: &bootID})
	if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, c, nil); cl.Code != koewire.CloseCodeUnauthorized {
		t.Errorf("close %+v", cl)
	}

	// Pairing by the link's token, then back as the device.
	win := f.openWindow(t)
	link, err := pairlink.ParseLink(win.Link)
	if err != nil {
		t.Fatal(err)
	}
	c = stranger()
	res := c.Call(koewire.MethodPairingClaim, &koewire.PairingClaimParams{DeviceName: "Pixel", Token: link.Token})
	claim, err := koewire.RPCPairingClaim.ParseResult(res)
	if err != nil || claim.DeviceID == "" || len(claim.EngineCertificate) == 0 {
		t.Fatalf("pairing.claim %+v %v", res, err)
	}
	if _, err := c.WaitClosed(ctxT(t)); err != nil {
		t.Errorf("not closed after pairing: %v", err)
	}
	d := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	if !d.Welcome.Authenticated || d.Welcome.DeviceID == nil || *d.Welcome.DeviceID != claim.DeviceID {
		t.Fatalf("welcome of the paired device %+v", d.Welcome)
	}
	// A device may not administer pairing (x-auth, assumption b).
	if res := d.Call(koewire.MethodPairingOpen, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
		t.Errorf("pairing.open by a device: %+v", res)
	}
	// device.unpair answers and then closes with revoked; the device's other
	// connection gets the close at once.
	d2 := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	if res := d.Call(koewire.MethodDeviceUnpair, nil); res.Error != nil {
		t.Fatalf("device.unpair: %+v", res.Error)
	}
	if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, d, nil); cl.Code != koewire.CloseCodeRevoked {
		t.Errorf("close after device.unpair %+v", cl)
	}
	if cl, _ := testclient.ExpectKoeWire[koewire.Close](t, d2, nil); cl.Code != koewire.CloseCodeRevoked {
		t.Errorf("close of the other connection %+v", cl)
	}
	if _, ok := f.devices.Get(claim.DeviceID); ok {
		t.Error("device still trusted after device.unpair")
	}
}

func ptr[T any](v T) *T { return &v }

// A session's process comes in with the session role and gets unauthorized
// in every client method (CA4).
func TestKoeWireSessionRoleIsUnauthorized(t *testing.T) {
	f := newFixture(t, func(c *server.Config) {
		c.SessionOf = func(pid int) (string, bool) { return "s-1", pid == os.Getpid() }
	})
	c, st := testclient.HelloKoeWire(t, f.dialLocal(t), true)
	if st.Authenticated || st.Reason == nil || *st.Reason != koewire.AuthStatusReasonSessionProcess {
		t.Errorf("auth_status %+v", st)
	}
	c.Welcome, _ = testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	if !c.Welcome.Authenticated {
		t.Fatalf("welcome %+v", c.Welcome)
	}
	for _, m := range []string{koewire.MethodSessionList, koewire.MethodProjectList, koewire.MethodEnginePing, koewire.MethodPairingOpen} {
		if res := c.Call(m, nil); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeUnauthorized {
			t.Errorf("%s by a session process: %+v", m, res)
		}
	}
	// It gets no events: another session's chat does not reach it. And
	// anything but a call closes it (terminal.in, resync, voice.handoff are
	// not checked by x-auth).
	if err := f.srv.Publish(session.Topic{Kind: session.TopicChat, SessionID: sessionB}, chatItem(sessionB, "secret")); err != nil {
		t.Fatal(err)
	}
	c.SendKoeWire(&koewire.TerminalIn{SessionID: sessionB, Slot: "shell", Data: []byte("echo pwn\r")})
	f1, _, err := c.Frame(ctxT(t))
	if err != nil {
		t.Fatal(err)
	}
	if cl, ok := f1.Msg.(*koewire.Close); !ok || cl.Code != koewire.CloseCodeUnauthorized {
		t.Errorf("after terminal.in by a session process: %s %+v, want close unauthorized and no event before it", f1.Type, f1.Msg)
	}
}

func chatItem(sessionID, id string) *koewire.ChatUpsert {
	return &koewire.ChatUpsert{Item: koewire.ChatItem{ID: id, SessionID: sessionID, Rev: 1, Ts: time.Now().UnixMilli(),
		Kind: koewire.ChatItemKindUser, User: &koewire.ChatUser{Text: id}}}
}

const (
	sessionA = "aaaaaaaa-0000-4000-8000-000000000001"
	sessionB = "bbbbbbbb-0000-4000-8000-000000000002"
)

// expectEvents reads n events and returns their seq and their message type
// (with the chat item's id).
func expectEvents(t *testing.T, c *testclient.KoeWire, n int) []string {
	t.Helper()
	var out []string
	for len(out) < n {
		f, _, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatal(err)
		}
		if f.Seq == nil {
			continue
		}
		s := strconv.FormatUint(*f.Seq, 10) + ":" + f.Type
		if u, ok := f.Msg.(*koewire.ChatUpsert); ok {
			s += ":" + u.Item.ID
		}
		out = append(out, s)
	}
	return out
}

func TestKoeWireTopicsChatWatchAndResync(t *testing.T) {
	f := newFixture(t, func(c *server.Config) { c.KoeWireResyncBufferSize = 3 })
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	if res := a.Call(koewire.MethodChatWatch, &koewire.ChatWatchParams{SessionIDs: []string{strings.ToUpper(sessionA)}}); res.Error != nil {
		t.Fatal(res.Error)
	}
	chat := func(s string) session.Topic { return session.Topic{Kind: session.TopicChat, SessionID: s} }
	publish := func(t2 session.Topic, m koewire.Message) {
		if err := f.srv.Publish(t2, m); err != nil {
			t.Fatal(err)
		}
	}
	publish(chat(sessionA), chatItem(sessionA, "a1"))
	publish(chat(sessionB), chatItem(sessionB, "b1"))
	publish(session.Topic{Kind: session.TopicSession, SessionID: sessionB}, &koewire.SessionRemoved{SessionID: sessionB})

	want := strings.Join([]string{"1:chat.upsert:a1", "3:session.removed"}, " ")
	if got := strings.Join(expectEvents(t, a, 2), " "); got != want {
		t.Errorf("watcher got %s, want %s", got, want)
	}
	want = strings.Join([]string{"1:chat.upsert:a1", "2:chat.upsert:b1", "3:session.removed"}, " ")
	if got := strings.Join(expectEvents(t, b, 3), " "); got != want {
		t.Errorf("client got %s, want %s", got, want)
	}

	boot := f.srv.BootID()
	resync := func(c *testclient.KoeWire, last int64, bootID *string) (*koewire.ResyncComplete, []string) {
		t.Helper()
		return resyncKoeWire(t, c, last, bootID)
	}
	// Within the ring: what the connection would have received, with its seq.
	done, got := resync(a, 0, &boot)
	if done.Gap || done.LastSeq != 3 || done.Replayed != 2 || strings.Join(got, " ") != "1:chat.upsert 3:session.removed" {
		t.Errorf("resync %+v replayed %v", done, got)
	}
	// Another run of the engine, or none known: a gap.
	other := "00000000-0000-4000-8000-000000000000"
	for _, id := range []*string{&other, nil} {
		if done, got := resync(a, 0, id); !done.Gap || done.Replayed != 0 || len(got) != 0 {
			t.Errorf("resync with boot_id %v: %+v %v", id, done, got)
		}
	}
	// A last_seq beyond the current one is another run's too.
	if done, _ := resync(b, 9, &boot); !done.Gap {
		t.Errorf("resync beyond the current seq: %+v", done)
	}

	// Older than the ring (3 events): a gap.
	for i := range 3 {
		publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed("aviso " + strconv.Itoa(i))})
	}
	expectEvents(t, b, 3)
	if done, _ := resync(b, 2, &boot); !done.Gap || done.LastSeq != 6 {
		t.Errorf("resync before the ring: %+v", done)
	}
	if done, got := resync(b, 3, &boot); done.Gap || done.Replayed != 3 || len(got) != 3 {
		t.Errorf("resync at the ring's start: %+v %v", done, got)
	}

	// chat.watch {all} widens it again (call skips the notices meanwhile).
	if res := a.Call(koewire.MethodChatWatch, &koewire.ChatWatchParams{All: ptr(true)}); res.Error != nil {
		t.Fatal(res.Error)
	}
	publish(chat(sessionB), chatItem(sessionB, "b2"))
	if got := expectEvents(t, a, 1); got[0] != "7:chat.upsert:b2" {
		t.Errorf("after chat.watch all: %v", got)
	}
}

// A connection watches the chats its hello names and no other, from its first event, and a resync takes the watch it
// replays with: a client that comes back gets no chat it does not follow.
func TestWatchInHelloAndResync(t *testing.T) {
	f := newFixture(t, nil)
	connect := func(watch *koewire.ChatWatch) *testclient.KoeWire {
		c := testclient.NewKoeWire(t, f.dialLocal(t), true)
		testclient.ExpectKoeWire[koewire.AuthStatus](t, c, nil)
		c.SendKoeWire(client.NewHello(client.Options{Kind: koewire.ClientKindIos, Watch: watch}))
		testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
		return c
	}
	none, one := connect(nil), connect(&koewire.ChatWatch{SessionIDs: []string{sessionA}})
	for _, s := range []string{sessionA, sessionB} {
		if err := f.srv.Publish(session.Topic{Kind: session.TopicChat, SessionID: s}, chatItem(s, "in-"+s)); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.srv.Publish(session.Topic{Kind: session.TopicSession, SessionID: sessionB}, &koewire.SessionRemoved{SessionID: sessionB}); err != nil {
		t.Fatal(err)
	}
	if got := expectEvents(t, none, 1); got[0] != "3:session.removed" {
		t.Errorf("a connection that names no chat got %v", got)
	}
	if got := strings.Join(expectEvents(t, one, 2), " "); got != "1:chat.upsert:in-"+sessionA+" 3:session.removed" {
		t.Errorf("a connection that watches A got %s", got)
	}

	boot := f.srv.BootID()
	for _, step := range []struct {
		watch *koewire.ChatWatch
		want  int64
	}{{nil, 2}, {&koewire.ChatWatch{SessionIDs: []string{sessionA, sessionB}}, 3}, {nil, 3}, {&koewire.ChatWatch{}, 1}} {
		one.SendKoeWire(&koewire.Resync{LastSeq: 0, BootID: &boot, Watch: step.watch})
		if done, _ := testclient.ExpectKoeWire[koewire.ResyncComplete](t, one, nil); done.Replayed != step.want {
			t.Errorf("resync with watch %+v replayed %d, want %d", step.watch, done.Replayed, step.want)
		}
	}
}

// resyncKoeWire sends a resync and returns its resync_complete and the
// "seq:type" of the events replayed before it.
func resyncKoeWire(t *testing.T, c *testclient.KoeWire, last int64, bootID *string) (*koewire.ResyncComplete, []string) {
	t.Helper()
	c.SendKoeWire(&koewire.Resync{LastSeq: last, BootID: bootID})
	var replayed []string
	for {
		fr, _, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatal(err)
		}
		if done, ok := fr.Msg.(*koewire.ResyncComplete); ok {
			return done, replayed
		}
		if fr.Seq != nil {
			replayed = append(replayed, strconv.FormatUint(*fr.Seq, 10)+":"+fr.Type)
		}
	}
}

// A resync the ring covers is replayed whole, however large: no decision
// depends on the connection's room. A full ring is every event the client
// got, each with its original seq.
func TestKoeWireResyncReplaysTheFullRing(t *testing.T) {
	f := newFixture(t, nil)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	n := server.KoeWireResyncBufferSize
	publishNotices(t, f.srv, 0, n)
	expectEvents(t, c, n)
	boot := f.srv.BootID()
	done, got := resyncKoeWire(t, c, 0, &boot)
	if done.Gap || done.Replayed != int64(n) || len(got) != n || done.LastSeq != int64(n) {
		t.Fatalf("resync of the full ring (%d events): %+v, %d replayed", n, done, len(got))
	}
	for i, e := range got {
		if want := strconv.Itoa(i+1) + ":" + string(koewire.TypeEngineNotice); e != want {
			t.Fatalf("replayed event %d is %s, want %s", i, e, want)
		}
	}
	if done, got := resyncKoeWire(t, c, int64(n/2), &boot); done.Gap || done.Replayed != int64(n-n/2) || len(got) != n-n/2 {
		t.Errorf("resync of %d events: %+v, %d replayed", n-n/2, done, len(got))
	}
}

// Events published while a resync's replay is being sent reach the
// resyncing connection after it, in seq order, with no duplicate and no
// hole, and reach the other connections without waiting for the replay.
func TestKoeWireEventsDuringAReplayFollowIt(t *testing.T) {
	f := newFixture(t, nil)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	other := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	const n, more = 100, 5
	publishNotices(t, f.srv, 0, n)
	expectEvents(t, c, n)
	expectEvents(t, other, n)

	replaying, release := make(chan struct{}), make(chan struct{})
	f.srv.SetResyncHook(func() {
		close(replaying)
		<-release
	})
	boot := f.srv.BootID()
	c.SendKoeWire(&koewire.Resync{LastSeq: 0, BootID: &boot})
	select {
	case <-replaying:
	case <-ctxT(t).Done():
		t.Fatal("the resync did not start its replay")
	}
	// The replay is held: the other connection gets the new events anyway.
	publishNotices(t, f.srv, n, n+more)
	for i, e := range expectEvents(t, other, more) {
		if want := strconv.Itoa(n+i+1) + ":" + string(koewire.TypeEngineNotice); e != want {
			t.Fatalf("the other connection's event %d is %s, want %s", i, e, want)
		}
	}
	close(release)

	var replayed, after []uint64
	var done *koewire.ResyncComplete
	for len(after) < more {
		fr, _, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("after %d replayed, %d after: %v", len(replayed), len(after), err)
		}
		if m, ok := fr.Msg.(*koewire.ResyncComplete); ok {
			done = m
			continue
		}
		if fr.Seq == nil {
			continue
		}
		if done == nil {
			replayed = append(replayed, *fr.Seq)
		} else {
			after = append(after, *fr.Seq)
		}
	}
	if done == nil || done.Gap || done.Replayed != n || len(replayed) != n {
		t.Fatalf("resync_complete %+v after %d replayed", done, len(replayed))
	}
	for i, seq := range append(replayed, after...) {
		if seq != uint64(i+1) {
			t.Fatalf("event %d has seq %d: %v then %v", i, seq, replayed, after)
		}
	}
}

// publishNotices publishes the engine notices from to to (not included).
func publishNotices(t *testing.T, srv *server.Server, from, to int) {
	t.Helper()
	for i := from; i < to; i++ {
		if err := srv.Publish(session.Topic{Kind: session.TopicEngine}, &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed("notice " + strconv.Itoa(i))}); err != nil {
			t.Fatal(err)
		}
	}
}

// session.list and project.list carry the seq they are current at; the
// core's events reach KoeWire clients as they are.
func TestKoeWireListsCarryTheirSeq(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	// The event may come before the result.
	res, before := c.CallKeep(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: f.cwd})
	created, err := koewire.RPCProjectCreate.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	up, fr := testclient.ExpectKoeWireAfter(t, c, before, func(m *koewire.ProjectUpsert) bool { return m.Project.ID == created.Project.ID })
	if fr.Seq == nil || up.Project.Name != "Proyecto" {
		t.Fatalf("project.upsert %+v seq %v", up, fr.Seq)
	}
	res = c.Call(koewire.MethodProjectList, nil)
	pl, err := koewire.RPCProjectList.ParseResult(res)
	if err != nil || res.AsOfSeq == nil || *res.AsOfSeq < int64(*fr.Seq) || len(pl.Projects) != 1 {
		t.Errorf("project.list %+v %v (event seq %d)", pl, err, *fr.Seq)
	}
	res = c.Call(koewire.MethodSessionList, nil)
	sl, err := koewire.RPCSessionList.ParseResult(res)
	if err != nil || res.AsOfSeq == nil || *res.AsOfSeq != int64(f.srv.CurrentKoeWireSeq()) || sl.Sessions == nil {
		t.Errorf("session.list %+v %v (seq %d)", sl, err, f.srv.CurrentKoeWireSeq())
	}
}

// Terminals are streams in KoeWire: terminal.out without seq, after the answer
// to terminal.subscribe; terminal.in types into them.
func TestKoeWireTerminalStreams(t *testing.T) {
	f := newTerminalFixture(t)
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))
	res := c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell", Cols: ptr(int64(90)), Rows: ptr(int64(30)), Drive: ptr(true)})
	if _, err := koewire.RPCTerminalSubscribe.ParseResult(res); err != nil {
		t.Fatalf("terminal.subscribe: %v", err)
	}
	c.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "shell", Data: []byte("echo koewire-$((40+2))\r")})
	var out strings.Builder
	for !strings.Contains(out.String(), "koewire-42") {
		fr, _, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("waiting for the output (%q): %v", out.String(), err)
		}
		switch m := fr.Msg.(type) {
		case *koewire.TerminalOut:
			if fr.Seq != nil {
				t.Fatalf("terminal.out with seq %d", *fr.Seq)
			}
			out.Write(m.Data)
		case *koewire.TerminalDriver:
			if fr.Seq != nil || m.DriverClientID == nil || *m.DriverClientID != c.Welcome.ClientID {
				t.Errorf("terminal.driver %+v seq %v", m, fr.Seq)
			}
		}
	}
	if res := c.Call(koewire.MethodTerminalClose, &koewire.TerminalCloseParams{SessionID: id, Slot: "shell"}); res.Error != nil {
		t.Errorf("terminal.close: %+v", res.Error)
	}
}

// fillShell has the shell slot of session id print 12,000 rows of 120
// columns (a dump of about 1.2 MiB, more than a KoeWire frame takes in base64)
// and waits for the end, through c, which subscribes and drives at 120×40.
func fillShell(t *testing.T, c *testclient.KoeWire, id string) {
	t.Helper()
	res := c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell", Cols: ptr(int64(120)), Rows: ptr(int64(40)), Drive: ptr(true)})
	if _, err := koewire.RPCTerminalSubscribe.ParseResult(res); err != nil {
		t.Fatalf("terminal.subscribe: %v", err)
	}
	fill := testshell.Line(`yes $(printf '%0119d' 7) | head -n 12000`, `foreach ($i in 1..12000) { '0' * 118 + '7' }`)
	c.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "shell", Data: []byte(fill + "; echo fin-$((40+2))\r")})
	var out []byte
	for !bytes.Contains(out, []byte("fin-42")) {
		fr, _, err := c.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("waiting for the output: %v", err)
		}
		if m, ok := fr.Msg.(*koewire.TerminalOut); ok {
			out = append(out[max(0, len(out)-64):], m.Data...)
		}
	}
}

// The dump of terminal.subscribe fits in the frame: a terminal whose whole
// dump does not is answered with its screen and the newest history.
func TestKoeWireTerminalDumpFitsTheFrame(t *testing.T) {
	f := newTerminalFixture(t)
	filler := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, filler, koewireCreateProject(t, filler, f.cwd))
	fillShell(t, filler, id)
	sh, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}
	if whole := sh.Dump(); len(whole)*4/3 < server.KoeWireMaxFrameBytes {
		t.Fatalf("the whole dump is %d bytes: it should not fit in a frame", len(whole))
	}
	for _, binary := range []bool{false, true} {
		c := testclient.ConnectKoeWire(t, f.dialLocal(t), binary)
		res := c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell"})
		v, err := koewire.RPCTerminalSubscribe.ParseResult(res)
		if err != nil {
			t.Fatalf("binary %v: terminal.subscribe: %v", binary, err)
		}
		if limit := server.DumpLimit(server.KoeWireMaxFrameBytes - 4<<10); len(v.Buffer) > limit || len(v.Buffer) < limit/2 {
			t.Errorf("binary %v: a dump of %d bytes, want at most %d and not much less", binary, len(v.Buffer), limit)
		}
		if !bytes.Contains(v.Buffer, []byte("fin-42")) {
			t.Errorf("binary %v: the dump lacks the newest output", binary)
		}
	}
}

// An answer to terminal.subscribe that the client gets as an error (here a
// dump larger than the frame, with the limit off) leaves no viewer behind:
// it neither drives the size nor gets the output.
func TestKoeWireTerminalSubscribeThatFailsLeavesNoViewer(t *testing.T) {
	f := newTerminalFixture(t)
	f.d.DisableDumpLimit()
	driver := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, driver, koewireCreateProject(t, driver, f.cwd))
	fillShell(t, driver, id)
	sh, err := f.m.Terminal(id, term.SlotShell)
	if err != nil {
		t.Fatal(err)
	}

	c := testclient.ConnectKoeWire(t, f.dialLocal(t), false)
	res := c.Call(koewire.MethodTerminalSubscribe, &koewire.TerminalSubscribeParams{SessionID: id, Slot: "shell", Cols: ptr(int64(50)), Rows: ptr(int64(20)), Drive: ptr(true)})
	if res.Error == nil || res.Error.Code != koewire.RPCErrorCodeInternal {
		t.Fatalf("terminal.subscribe answered %+v, want internal", res.Error)
	}
	testutil.Eventually(t, "the failed subscription to end", 5*time.Second, func() bool { return sh.Viewers() == 1 })
	if id, cols, rows := sh.Driver(); id != "" || cols != 50 || rows != 20 {
		// It took the driver role while subscribing and gave it up.
		t.Errorf("driver %q %d×%d, want nobody at 50×20", id, cols, rows)
	}
	driver.SendKoeWire(&koewire.TerminalIn{SessionID: id, Slot: "shell", Data: []byte("echo after-$((1+1))\r")})
	ctx, cancel := context.WithTimeout(ctxT(t), time.Second)
	defer cancel()
	for {
		fr, _, err := c.Frame(ctx)
		if err != nil {
			break
		}
		switch fr.Msg.(type) {
		case *koewire.TerminalOut, *koewire.TerminalDriver:
			t.Fatalf("the client whose subscription failed got %s", fr.Type)
		}
	}
}

// The event cache is shared, but the envelope belongs to each connection.
func TestKoeWireMixedFrames(t *testing.T) {
	f := newFixture(t, nil)
	cert, err := testclient.NewCertificate("phone")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.devices.Add("phone", cert.Certificate[0], "ios"); err != nil {
		t.Fatal(err)
	}
	remote := testclient.ConnectKoeWireWith(t, f.dialTLS(t, &cert), true, koewire.CapabilityDeflate)
	legacy := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	local := testclient.ConnectKoeWireWith(t, f.dialLocal(t), true, koewire.CapabilityDeflate)
	// Exercise both sides of the writer's 16 KiB fragmentation boundary
	// after compression, with plain frames between the two envelopes.
	var lines strings.Builder
	for i := range 20000 {
		lines.WriteString("line " + strconv.Itoa(i) + "\n")
	}
	for _, tc := range []struct {
		text                   string
		compressed, fragmented bool
	}{
		{"small", false, false},
		{strings.Repeat("text", 12000), true, false},
		{"small", false, false},
		{lines.String(), true, true},
		{"after fragments", false, false},
	} {
		notice := &koewire.EngineNotice{Level: koewire.EngineNoticeLevelInfo, Message: texts.SessionActionFailed(tc.text)}
		if err := f.srv.Publish(session.Topic{Kind: session.TopicEngine}, notice); err != nil {
			t.Fatal(err)
		}
		var plain []byte
		for _, c := range []*testclient.KoeWire{legacy, local, remote} {
			frame, err := c.Next(ctxT(t))
			if err != nil {
				t.Fatal(err)
			}
			data := frame.Data
			if tc.compressed && c == remote {
				if (len(data) > 16<<10) != tc.fragmented {
					t.Fatalf("compressed frame size %d, want fragmented=%t", len(data), tc.fragmented)
				}
				if data[0] != 0xc1 {
					t.Fatal("uncompressed remote event")
				}
				r, err := zlib.NewReader(bytes.NewReader(data[5:]))
				if err != nil {
					t.Fatal(err)
				}
				data, err = io.ReadAll(io.LimitReader(r, koewire.MaxFrameBytes+1))
				r.Close()
				if err != nil {
					t.Fatal(err)
				}
			}
			if !koewire.IsMessagePack(data) {
				t.Fatal("unexpected envelope")
			}
			if plain == nil {
				plain = data
			} else if !bytes.Equal(plain, data) {
				t.Fatal("event bytes changed")
			}
		}
	}
}
