// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

// In-process tests of the protocol → session API mapping: a
// session.Manager driving fakeclaude in a real PTY, served by a Server with
// a Dispatcher, and test clients on the local socket.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/messages"

	"koecode.ai/engine/internal/domain/knowledge"
	"koecode.ai/engine/internal/domain/tasks"
	"koecode.ai/engine/internal/server"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/fakeprovider"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

type dispatchFixture struct {
	*fixture
	m *session.Manager
	d *server.Dispatcher
	// tasks is the task store registered on the server's registry.
	tasks *tasks.Store
	// knowledge is the knowledge base registered on the server's registry.
	knowledge *knowledge.Store
	home      string
	cwd       string
	log       string
}

func newDispatchFixture(t *testing.T, sc script.Script) *dispatchFixture {
	t.Helper()
	return newDispatchFixtureWith(t, sc, nil)
}

// newDispatchFixtureWith is newDispatchFixture with the session config
// edited first.
func newDispatchFixtureWith(t *testing.T, sc script.Script, edit func(*session.Config)) *dispatchFixture {
	t.Helper()
	return newDispatchFixtureConfig(t, sc, edit, nil)
}

// newDispatchFixtureConfig is newDispatchFixtureWith with the dispatcher's
// config edited too.
func newDispatchFixtureConfig(t *testing.T, sc script.Script, edit func(*session.Config), editDispatcher func(*server.DispatcherConfig)) *dispatchFixture {
	t.Helper()
	return newDispatchFixtureServer(t, sc, edit, editDispatcher, nil)
}

// newDispatchFixtureServer is newDispatchFixtureConfig with the server's
// config edited too.
func newDispatchFixtureServer(t *testing.T, sc script.Script, edit func(*session.Config), editDispatcher func(*server.DispatcherConfig), editServer func(*server.Config)) *dispatchFixture {
	t.Helper()
	fake := fakeprovider.New(t, sc)
	cfg := session.Config{StateDir: t.TempDir(), Providers: fake.Providers(), Grace: 2 * time.Second}
	if edit != nil {
		edit(&cfg)
	}
	m, err := session.NewManager(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Shutdown(context.Background()) })
	dcfg := server.DispatcherConfig{Sessions: m}
	if editDispatcher != nil {
		editDispatcher(&dcfg)
	}
	d := server.NewDispatcher(dcfg)
	f := newFixture(t, func(c *server.Config) {
		c.Handler = d
		if editServer != nil {
			editServer(c)
		}
	})
	d.Start(f.srv)
	t.Cleanup(d.Close)
	// The delivery queue of what the engine sends a session on its own
	// (its held items included), as cmd/koecode starts it.
	msgs, err := messages.New(messages.Config{Sessions: m, Input: m, Events: m, Deliver: m.DeliverMessage, Held: m, Publisher: m})
	if err != nil {
		t.Fatal(err)
	}
	msgs.Start()
	t.Cleanup(msgs.Close)
	// The domain areas, as cmd/koecode/serve.go registers them.
	ts, err := tasks.Register(f.srv.Registry(), tasks.Deps{
		Dir: filepath.Join(cfg.StateDir, tasks.DirName), Publisher: m, Sessions: m.Sessions,
	})
	if err != nil {
		t.Fatal(err)
	}
	ks, err := knowledge.Register(f.srv.Registry(), knowledge.Deps{
		Dir: filepath.Join(cfg.StateDir, knowledge.DirName), Publisher: m,
		ProjectExists: func(id string) bool { _, ok := m.Project(id); return ok },
	})
	if err != nil {
		t.Fatal(err)
	}
	return &dispatchFixture{fixture: f, m: m, d: d, tasks: ts, knowledge: ks, home: fake.Home, cwd: t.TempDir(), log: fake.Log}
}

// createSessionKoeWire creates a session in projectID by session.create and
// waits until it runs; it returns its id.
func (f *dispatchFixture) createSessionKoeWire(t *testing.T, c *testclient.KoeWire, projectID string) string {
	t.Helper()
	name := "sesión"
	out, err := koewire.RPCSessionCreate.ParseResult(c.Call(koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: projectID, Name: &name}))
	if err != nil {
		t.Fatal(err)
	}
	if out.Session.ProjectID == nil || *out.Session.ProjectID != projectID || out.Session.FullPath == "" {
		t.Fatalf("session %+v", out.Session)
	}
	waitSessionRunning(t, c, out.Session.ID)
	return out.Session.ID
}

// waitSessionRunning is the session as session.list gives it once its
// status is running.
func waitSessionRunning(t *testing.T, c *testclient.KoeWire, id string) koewire.Session {
	t.Helper()
	var last koewire.Session
	deadline := time.Now().Add(10 * time.Second)
	for {
		list, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(list.Sessions, func(s koewire.Session) bool { return s.ID == id })
		if i < 0 {
			t.Fatalf("session.list without %s: %+v", id, list.Sessions)
		}
		if last = list.Sessions[i]; last.Status == koewire.SessionStatusRunning {
			return last
		}
		if time.Now().After(deadline) {
			t.Fatalf("session never ran: %+v", last)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestHelloRecordsTheClient(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.NewKoeWire(t, f.dialLocal(t), true)
	if st, _ := authStatus(t, c.Client); !st.Authenticated {
		t.Fatalf("auth_status %+v", st)
	}
	tablet := true
	c.SendKoeWire(&koewire.Hello{ProtocolVersion: koewire.ProtocolVersion, MinProtocolVersion: koewire.MinProtocolVersion,
		Client:             koewire.ClientInfo{Kind: koewire.ClientKindAndroid, IsTablet: &tablet, DeviceName: "Tableta", AppVersion: "2.0.1"},
		Capabilities:       []koewire.Capability{koewire.CapabilityDeviceRPC},
		DeviceCapabilities: []koewire.DeviceCapability{koewire.DeviceCapabilityClipboard}})
	testclient.ExpectKoeWire[koewire.Welcome](t, c, nil)
	// A round trip so the hello was handled.
	c.Call(koewire.MethodEnginePing, nil)
	conns := f.srv.Conns()
	if len(conns) != 1 {
		t.Fatalf("%d connections", len(conns))
	}
	st := conns[0].Client()
	if !st.Hello || st.Kind != "android" || !st.IsTablet || st.DeviceName != "Tableta" || st.AppVersion != "2.0.1" ||
		st.ProtocolVersion != 5 || !st.Has("device_rpc") || len(st.DeviceCapabilities) != 1 {
		t.Fatalf("client state %+v", st)
	}
}

func TestEngineAndProjectRPCs(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)

	yes := true
	info, err := koewire.RPCEngineInfo.ParseResult(c.Call(koewire.MethodEngineInfo, &koewire.EngineInfoParams{Debug: &yes}))
	if err != nil {
		t.Fatal(err)
	}
	if info.Fingerprint == nil || *info.Fingerprint != f.id.FingerprintHex() {
		t.Fatal("engine.info fingerprint differs from the pairing identity")
	}
	if info.Engine.EngineID != f.id.EngineID() || len(info.Capabilities) == 0 ||
		info.Debug == nil || info.Debug.Goroutines == 0 || info.Debug.RssBytes == 0 {
		t.Fatalf("engine.info %+v (debug %+v)", info, info.Debug)
	}
	ping, err := koewire.RPCEnginePing.ParseResult(c.Call(koewire.MethodEnginePing, nil))
	if err != nil || ping.Ts < time.Now().Add(-time.Minute).UnixMilli() {
		t.Fatalf("engine.ping %+v, %v", ping, err)
	}

	sub := filepath.Join(f.cwd, "nuevo")
	res, before := c.CallKeep(koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "Nuevo", RootDirectory: sub})
	created, err := koewire.RPCProjectCreate.ParseResult(res)
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(sub); err != nil || !fi.IsDir() {
		t.Fatalf("project folder not created: %v", err)
	}
	if created.Project.Name != "Nuevo" || created.Project.Color == "" || created.Project.Icon == "" ||
		created.Project.RootDirectory == nil || *created.Project.RootDirectory != sub {
		t.Fatalf("project %+v", created.Project)
	}
	testclient.ExpectKoeWireAfter(t, c, before, func(m *koewire.ProjectUpsert) bool { return m.Project.ID == created.Project.ID })

	list, err := koewire.RPCProjectList.ParseResult(c.Call(koewire.MethodProjectList, nil))
	if err != nil || len(list.Projects) != 1 || list.Projects[0].ID != created.Project.ID {
		t.Fatalf("project.list %+v, %v", list, err)
	}

	missing, opencode := "no-existe", koewire.AgentProviderOpencode
	for _, tc := range []struct {
		method string
		params any
		code   koewire.RPCErrorCode
	}{
		{koewire.MethodProjectCreate, &koewire.ProjectCreateParams{Name: "x", RootDirectory: "relativa"}, koewire.RPCErrorCodeInvalidParams},
		{koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: "00000000-0000-4000-8000-000000000000"}, koewire.RPCErrorCodeNotFound},
		{"nope.nothing", nil, koewire.RPCErrorCodeUnknownMethod},
		{koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: created.Project.ID, Cwd: &missing}, koewire.RPCErrorCodeInvalidParams},
		{koewire.MethodSessionCreate, &koewire.SessionCreateParams{ProjectID: created.Project.ID, Provider: &opencode}, koewire.RPCErrorCodeUnavailable},
	} {
		res := c.Call(tc.method, tc.params)
		if res.Error == nil || res.Error.Code != tc.code || res.Error.Message == "" {
			t.Fatalf("%s %+v: %+v, want %s", tc.method, tc.params, res, tc.code)
		}
	}
}

func TestSessionRename(t *testing.T) {
	f := newDeviceFixture(t, 1)
	cert, _ := pairedCert(t, f.fixture, "Phone")
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	id := f.id
	for _, pair := range []struct {
		from, to *testclient.KoeWire
		name     string
	}{{a, b, "Review"}, {b, a, "Ready"}} {
		res := pair.from.Call(koewire.MethodSessionRename, &koewire.SessionRenameParams{SessionID: id, Name: " " + pair.name + " "})
		if res.Error != nil {
			t.Fatalf("session.rename %+v", res.Error)
		}
		testclient.ExpectKoeWire(t, pair.to, func(m *koewire.SessionPatch) bool {
			return m.SessionID == id && m.Changes.Name != nil && *m.Changes.Name == pair.name
		})
	}
}

// session.move from the Mac and from a phone: to a project, to another and to
// none, each seen by the other client. A main session and Koe stay, and what
// does not exist is not_found. The engine announces that it serves it.
func TestSessionMove(t *testing.T) {
	f := newDeviceFixture(t, 1)
	cert, _ := pairedCert(t, f.fixture, "Phone")
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	b := testclient.ConnectKoeWire(t, f.dialTLS(t, &cert), true)
	if !slices.Contains(b.Welcome.Capabilities, koewire.CapabilitySessionMove) {
		t.Errorf("capabilities = %v", b.Welcome.Capabilities)
	}
	var ids []string
	for _, name := range []string{"Shop", "Blog"} {
		p, _, err := f.m.NewProject(t.Context(), session.NewProjectRequest{Name: name, Root: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, p.ID)
	}
	loose, err := f.m.Create(t.Context(), session.CreateRequest{Name: "Loose", Cwd: t.TempDir(), NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	id := loose.ID()
	for _, step := range []struct {
		from, to *testclient.KoeWire
		project  *string
	}{{a, b, &ids[0]}, {b, a, &ids[1]}, {a, b, nil}} {
		if res := step.from.Call(koewire.MethodSessionMove, &koewire.SessionMoveParams{SessionID: id, ProjectID: step.project}); res.Error != nil {
			t.Fatalf("session.move %+v", res.Error)
		}
		testclient.ExpectKoeWire(t, step.to, func(m *koewire.SessionPatch) bool {
			if step.project == nil {
				return m.SessionID == id && slices.Contains(m.Unset, "project_id")
			}
			return m.SessionID == id && m.Changes.ProjectID != nil && *m.Changes.ProjectID == *step.project
		})
	}

	koe, err := f.m.Create(t.Context(), session.CreateRequest{Name: session.KoeName, Cwd: t.TempDir(), Orchestrator: true, NoStart: true})
	if err != nil {
		t.Fatal(err)
	}
	shop, _ := f.m.Project(ids[0])
	unknown := "00000000-0000-4000-8000-000000000000"
	for name, tc := range map[string]struct {
		session string
		project *string
		code    koewire.RPCErrorCode
	}{
		"a main session":           {*shop.MainSessionID, &ids[1], koewire.RPCErrorCodeInvalidParams},
		"a main session, to none":  {*shop.MainSessionID, nil, koewire.RPCErrorCodeInvalidParams},
		"Koe":                      {koe.ID(), &ids[0], koewire.RPCErrorCodeInvalidParams},
		"Koe, to none":             {koe.ID(), nil, koewire.RPCErrorCodeInvalidParams},
		"an unknown project":       {id, &unknown, koewire.RPCErrorCodeNotFound},
		"an unknown session":       {unknown, &ids[0], koewire.RPCErrorCodeNotFound},
		"an empty id, not to none": {id, new(string), koewire.RPCErrorCodeInvalidParams},
	} {
		if res := a.Call(koewire.MethodSessionMove, &koewire.SessionMoveParams{SessionID: tc.session, ProjectID: tc.project}); res.Error == nil || res.Error.Code != tc.code {
			t.Errorf("%s: %+v, want %s", name, res.Error, tc.code)
		}
	}
}

// A session's life by rpc: a finished turn puts it in the inbox and
// session.dismiss takes it out; session.close stops it, and a prompt to it
// then starts it again and reaches it; session.start runs it again and
// session.delete forgets it.
func TestSessionLifecycle(t *testing.T) {
	turn := []script.Step{script.Say("vale"), script.Stop()}
	f := newDispatchFixture(t, script.Script{Turns: [][]script.Step{turn, turn}})
	c := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	other := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	id := f.createSessionKoeWire(t, c, koewireCreateProject(t, c, f.cwd))

	if res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M1", Text: "hola"}); res.Error != nil {
		t.Fatalf("session.send %+v", res.Error)
	}
	for _, cl := range []*testclient.KoeWire{c, other} {
		testclient.ExpectKoeWire(t, cl, func(m *koewire.ChatUpsert) bool {
			return m.Item.SessionID == id && m.Item.Assistant != nil && m.Item.Assistant.Text == "vale"
		})
	}
	testutil.Eventually(t, "the session in the inbox", 5*time.Second, func() bool {
		rec, _ := f.m.Store().Session(id)
		return rec.Session.AwaitingReplySince != nil
	})
	if res := c.Call(koewire.MethodSessionDismiss, &koewire.SessionDismissParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.dismiss %+v", res.Error)
	}
	if rec, _ := f.m.Store().Session(id); rec.Session.AwaitingReplySince != nil {
		t.Fatalf("still awaiting %+v", rec.Session.AwaitingReplySince)
	}

	if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.close %+v", res.Error)
	}
	// A prompt to a closed session starts it and reaches it (the app's
	// behaviour); sent again, the same message is not typed twice.
	waitSessionStopped(t, f, id)
	for range 2 {
		res := rpctest.Decode[koewire.SessionSendResult](t, c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: id, MessageID: "M2", Text: "otra"}))
		if res.ItemID != "M2" {
			t.Fatalf("session.send to a closed session: item %q", res.ItemID)
		}
	}
	waitSessionRunning(t, c, id)
	testclient.ExpectKoeWire(t, c, func(m *koewire.ChatUpsert) bool {
		return m.Item.SessionID == id && m.Item.Assistant != nil && m.Item.Assistant.Text == "vale"
	})
	if res := c.Call(koewire.MethodSessionClose, &koewire.SessionCloseParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.close %+v", res.Error)
	}
	waitSessionStopped(t, f, id)
	if res := c.Call(koewire.MethodSessionSend, &koewire.SessionSendParams{SessionID: "00000000-0000-4000-8000-000000000000", MessageID: "M3", Text: "x"}); res.Error == nil || res.Error.Code != koewire.RPCErrorCodeNotFound {
		t.Fatalf("session.send to an unknown session %+v", res)
	}
	if res := c.Call(koewire.MethodSessionStart, &koewire.SessionStartParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.start %+v", res.Error)
	}
	waitSessionRunning(t, c, id)

	if res := c.Call(koewire.MethodSessionDelete, &koewire.SessionDeleteParams{SessionID: id}); res.Error != nil {
		t.Fatalf("session.delete %+v", res.Error)
	}
	testclient.ExpectKoeWire(t, other, func(m *koewire.SessionRemoved) bool { return m.SessionID == id })
	testutil.Eventually(t, "the session to leave the store", 5*time.Second, func() bool { _, ok := f.m.Store().Session(id); return !ok })
	// The project's main session, made with it, stays.
	if list, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, nil)); err != nil || len(list.Sessions) != 1 || list.Sessions[0].ID == id {
		t.Fatalf("session.list after delete %+v %v", list, err)
	}
}

// waitSessionStopped waits until the manager no longer runs id.
func waitSessionStopped(t *testing.T, f *dispatchFixture, id string) {
	t.Helper()
	testutil.Eventually(t, "the session stopped", 10*time.Second, func() bool {
		return !slices.Contains(f.m.Running(), id)
	})
}
