// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e

package e2e

// What the Android app needs of the engine over KoeWire, checked by the
// engine on its own: a KoeWire client (internal/client, as a device
// paired over TCP+mTLS) against `koecode serve` with fakeclaude. Pairing by
// link and by PIN, one client with two engines, session.create, a whole turn
// with its patches and chat.upsert, a permission answered with
// permission.answer, pages of chat.history with before and after, and the
// engine stopped and started again (resync with gap by boot_id, and a
// reload). Also: a process of a session, on the local socket, gets
// unauthorized for session.list.

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// koewireDevice is a client's configuration (its identity and paired engines),
// as a phone keeps it.
type koewireDevice struct {
	name string
	cfg  *client.Config
}

func newKoeWireDevice(t *testing.T, name string) *koewireDevice {
	t.Helper()
	cfg, err := client.OpenConfig(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &koewireDevice{name: name, cfg: cfg}
}

func koewirectx(t *testing.T) context.Context {
	return testutil.Context(t, commandTimeout)
}

// pairLink pairs with e by its QR link (the engine's fp pinned from it).
func (d *koewireDevice) pairLink(t *testing.T, e *engine) client.Engine {
	t.Helper()
	link, _, pairing := e.openPairing(t)
	eng, err := client.PairLink(koewirectx(t), d.cfg, loopbackLink(t, e, link), d.name, "e2e")
	if err != nil {
		t.Fatalf("pair by link: %v\n%s", err, e.logs())
	}
	if code := pairing.Wait(t); code != 0 {
		t.Fatalf("koecode pair ended with %d\n%s", code, pairing.Err.String())
	}
	return eng
}

// pairPIN pairs with e by its PIN (trust on first use, then pinned).
func (d *koewireDevice) pairPIN(t *testing.T, e *engine) client.Engine {
	t.Helper()
	_, pin, pairing := e.openPairing(t)
	eng, err := client.PairPIN(koewirectx(t), d.cfg, e.tcpAddr, pin, d.name, "e2e")
	if err != nil {
		t.Fatalf("pair by PIN: %v\n%s", err, e.logs())
	}
	if code := pairing.Wait(t); code != 0 {
		t.Fatalf("koecode pair ended with %d\n%s", code, pairing.Err.String())
	}
	e.assertPINNotLogged(t, pin)
	return eng
}

// dial connects to a paired engine over TCP+mTLS and
// checks the KoeWire handshake; the connection is closed at the end of the test.
func (d *koewireDevice) dial(t *testing.T, eng client.Engine) *client.Conn {
	t.Helper()
	cert, err := d.cfg.Identity(d.name)
	if err != nil {
		t.Fatal(err)
	}
	c, err := client.Dial(koewirectx(t), client.Options{Engine: &eng, Certificate: &cert, DeviceName: d.name, AppVersion: "e2e"})
	if err != nil {
		t.Fatalf("dial %s: %v", eng.Name, err)
	}
	t.Cleanup(func() { c.Close() })
	if !c.Auth.Authenticated || c.Auth.ProtocolVersion != 5 || c.Auth.MinProtocolVersion != 5 {
		t.Fatalf("auth_status %+v", c.Auth)
	}
	w := c.Welcome
	if w.ProtocolVersion != 5 || !w.Authenticated || w.Engine.EngineID != eng.EngineID || w.ClientID == "" ||
		client.Deref(w.DeviceID) != eng.DeviceID || c.BootID() == "" || w.MaxFrameBytes <= 0 {
		t.Fatalf("welcome %+v (engine %+v)", w, eng)
	}
	return c
}

func call[P, R any](t *testing.T, c *client.Conn, m koewire.RPCMethod[P, R], params *P) *R {
	t.Helper()
	r, err := client.Call(koewirectx(t), c, m, params)
	if err != nil {
		t.Fatalf("%s: %v", m.Name(), err)
	}
	return r
}

// asOfSeq is the seq of the engine's last event, as its answers say.
func asOfSeq(t *testing.T, c *client.Conn) int64 {
	t.Helper()
	res, err := c.RPC(koewirectx(t), koewire.MethodSessionList, nil)
	if err != nil || res.AsOfSeq == nil {
		t.Fatalf("session.list %+v: %v", res, err)
	}
	return *res.AsOfSeq
}

func ptr[T any](v T) *T { return &v }

// TestE2EKoeWirePairingTwoEngines: pairing by QR link and by PIN, and one client
// with two engines (two serve processes in their own directories) at once.
func TestE2EKoeWirePairingTwoEngines(t *testing.T) {
	e1 := newEngine(t, script.Script{})
	e1.name, e1.listen = "motor-uno", "127.0.0.1:0"
	e1.start(t)
	e2 := newEngine(t, script.Script{})
	e2.name, e2.listen = "motor-dos", "127.0.0.1:0"
	e2.start(t)

	d := newKoeWireDevice(t, "android de prueba")
	eng1 := d.pairLink(t, e1)
	eng2 := d.pairPIN(t, e2)
	if eng1.EngineID == "" || eng1.EngineID == eng2.EngineID || eng1.Name != e1.name || eng2.Name != e2.name {
		t.Fatalf("paired engines %+v %+v", eng1, eng2)
	}
	saved, err := d.cfg.Engines()
	if err != nil || len(saved) != 2 || saved[0].EngineID != eng1.EngineID || saved[1].EngineID != eng2.EngineID {
		t.Fatalf("saved engines %+v %v", saved, err)
	}

	// Both connected at once, each with its own boot and its own projects.
	c1, c2 := d.dial(t, eng1), d.dial(t, eng2)
	if c1.BootID() == c2.BootID() {
		t.Fatalf("two engines with the same boot_id %s", c1.BootID())
	}
	for _, c := range []struct {
		conn *client.Conn
		e    *engine
	}{{c1, e1}, {c2, e2}} {
		call(t, c.conn, koewire.RPCEnginePing, nil)
		call(t, c.conn, koewire.RPCProjectCreate,
			&koewire.ProjectCreateParams{Name: "Proyecto de " + c.e.name, RootDirectory: c.e.cwd})
	}
	for _, c := range []struct {
		conn *client.Conn
		e    *engine
	}{{c1, e1}, {c2, e2}} {
		list := call(t, c.conn, koewire.RPCProjectList, nil)
		if len(list.Projects) != 1 || list.Projects[0].Name != "Proyecto de "+c.e.name {
			t.Fatalf("projects of %s: %+v", c.e.name, list.Projects)
		}
		info := call(t, c.conn, koewire.RPCEngineInfo, nil)
		if info.Engine.EngineName != c.e.name {
			t.Fatalf("engine.info of %s: %+v", c.e.name, info.Engine)
		}
	}

	// A paired device does not open pairing windows (only the Mac and the
	// local CLI manage devices: ../protocol/schema/koewire/README.md, «Who may call a
	// method»).
	var re *koewire.RPCError
	if _, err := client.Call(koewirectx(t), c1, koewire.RPCPairingOpen, &koewire.PairingOpenParams{}); !errors.As(err, &re) || re.Code != koewire.RPCErrorCodeUnauthorized {
		t.Fatalf("pairing.open from a device: %v", err)
	}
}

// snapshot follows one session through its session.* events.
type snapshot struct{ s koewire.Session }

func (sn *snapshot) apply(f koewire.Frame) {
	switch m := f.Msg.(type) {
	case *koewire.SessionUpsert:
		if strings.EqualFold(m.Session.ID, sn.s.ID) && m.Session.Rev >= sn.s.Rev {
			sn.s = m.Session
		}
	case *koewire.SessionPatch:
		if strings.EqualFold(m.SessionID, sn.s.ID) && m.Rev > sn.s.Rev {
			sn.s = *koewire.Patched(&sn.s, m)
		}
	}
}

// createSession is project.create (once per engine) and session.create;
// it returns once the session.* events show the session ready, with
// chat.watch on it.
func createSession(t *testing.T, e *engine, c *client.Conn, name string) koewire.Session {
	t.Helper()
	projects := call(t, c, koewire.RPCProjectList, nil).Projects
	var projectID string
	if len(projects) > 0 {
		projectID = projects[0].ID
	} else {
		projectID = call(t, c, koewire.RPCProjectCreate,
			&koewire.ProjectCreateParams{Name: "Proyecto", RootDirectory: e.cwd}).Project.ID
	}
	res := call(t, c, koewire.RPCSessionCreate,
		&koewire.SessionCreateParams{ProjectID: projectID, Name: ptr(name)})
	if res.Session.Name != name || client.Deref(res.Session.ProjectID) != projectID || res.Session.ID == "" {
		t.Fatalf("session.create %+v", res.Session)
	}
	call(t, c, koewire.RPCChatWatch, &koewire.ChatWatchParams{SessionIDs: []string{res.Session.ID}})
	sn := &snapshot{s: res.Session}
	for !client.Ready(&sn.s) {
		f, err := c.Next(koewirectx(t))
		if err != nil {
			t.Fatalf("session %s not ready (%s %s): %v\n%s", name, sn.s.Status, sn.s.Activity, err, e.logs())
		}
		sn.apply(f)
	}
	return sn.s
}

// turnLog is what a client saw of one turn: the session's patches and the
// chat items, in order, with their seq.
type turnLog struct {
	frames []koewire.Frame
}

func (l *turnLog) patches() []*koewire.SessionPatch {
	var out []*koewire.SessionPatch
	for _, f := range l.frames {
		if m, ok := f.Msg.(*koewire.SessionPatch); ok {
			out = append(out, m)
		}
	}
	return out
}

func (l *turnLog) items() []koewire.ChatItem {
	var out []koewire.ChatItem
	for _, f := range l.frames {
		if m, ok := f.Msg.(*koewire.ChatUpsert); ok {
			out = append(out, m.Item)
		}
	}
	return out
}

// checkSeq checks that every event of the log carries a seq, increasing.
func (l *turnLog) checkSeq(t *testing.T) {
	t.Helper()
	var last uint64
	for _, f := range l.frames {
		if f.Seq == nil || *f.Seq <= last {
			t.Fatalf("%s with seq %v after %d", f.Type, f.Seq, last)
		}
		last = *f.Seq
	}
}

// TestE2EKoeWireSessionTurnPermissionHistory: session.create, a whole turn with
// its patches and chat.upsert, a permission answered with permission.answer,
// and pages of chat.history with before and after.
func TestE2EKoeWireSessionTurnPermissionHistory(t *testing.T) {
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{
		{
			{Tool: &script.ToolCall{Name: "Read", Input: map[string]any{"file_path": "/etc/hosts"}}},
			script.Say("Hecho: {{prompt}}"),
			script.Stop(),
		},
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("Listado"),
			script.Stop(),
		},
		{script.Say("Tercero: {{prompt}}"), script.Stop()},
	}})
	d := newKoeWireDevice(t, "android de prueba")
	c := d.dial(t, d.pairPIN(t, e))

	// First, session.create.
	s := createSession(t, e, c, "verificación B")

	// A whole turn, followed by its session.patch and chat.upsert.
	log := &turnLog{}
	turn, err := c.SendPrompt(koewirectx(t), s, "hola", true, func(f koewire.Frame) { log.frames = append(log.frames, f) })
	if err != nil {
		t.Fatalf("turn: %v\n%s", err, e.logs())
	}
	if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: hola" || turn.ItemID == "" {
		t.Fatalf("turn %+v", turn)
	}
	log.checkSeq(t)
	var working, idle bool
	for _, p := range log.patches() {
		if a := p.Changes.Activity; a != nil {
			working = working || *a == koewire.SessionActivityWorking
			idle = idle || (working && *a == koewire.SessionActivityIdle)
		}
	}
	if !working || !idle {
		t.Fatalf("the patches do not go working → idle: %+v", log.patches())
	}
	var user, tool, reply bool
	for _, it := range log.items() {
		switch {
		case it.User != nil:
			user = user || (it.ID == turn.ItemID && it.User.Text == "hola")
		case it.Tool != nil:
			tool = tool || (it.Tool.Name == "Read" && it.Tool.State == koewire.ChatToolStateSucceeded)
		case it.Assistant != nil:
			reply = reply || it.Assistant.Text == "Hecho: hola"
		}
	}
	if !user || !tool || !reply {
		t.Fatalf("chat.upsert of the turn: user %v, tool %v, reply %v\n%+v", user, tool, reply, log.items())
	}

	// A permission, answered with permission.answer when the session's
	// pending_permission shows it.
	sn := &snapshot{s: s}
	answered := false
	log = &turnLog{}
	turn, err = c.SendPrompt(koewirectx(t), s, "lista", true, func(f koewire.Frame) {
		log.frames = append(log.frames, f)
		sn.apply(f)
		pp := sn.s.PendingPermission
		if answered || pp == nil || sn.s.Activity != koewire.SessionActivityWaitingPermission {
			return
		}
		answered = true
		if pp.Tool != "Bash" {
			t.Errorf("pending permission %+v", pp)
		}
		res, err := client.Call(koewirectx(t), c, koewire.RPCPermissionAnswer,
			&koewire.PermissionAnswerParams{SessionID: s.ID, RequestID: pp.RequestID, Decision: koewire.PermissionAnswerParamsDecisionAllow})
		if err != nil || res == nil {
			t.Errorf("permission.answer: %v", err)
		}
	})
	if err != nil {
		t.Fatalf("turn with a permission: %v\n%s", err, e.logs())
	}
	if !answered || turn.Outcome != client.OutcomeFinished || turn.Response != "Listado" || len(turn.Permissions) != 1 {
		t.Fatalf("turn with a permission (answered %v) %+v", answered, turn)
	}
	allowed := false
	for _, it := range log.items() {
		if it.Permission != nil && it.Permission.Outcome != nil {
			allowed = allowed || *it.Permission.Outcome == koewire.ChatPermissionOutcomeAllowed
		}
	}
	if !allowed {
		t.Fatalf("no chat.upsert of the allowed permission:\n%+v", log.items())
	}
	if sn.s.PendingPermission != nil {
		t.Fatalf("the permission is still pending: %+v", sn.s.PendingPermission)
	}

	// Pages of chat.history. The newest page, the one before it, and what
	// changed after the newest page's cursor.
	history := func(p koewire.ChatHistoryParams) *koewire.ChatHistoryResult {
		t.Helper()
		p.SessionID = s.ID
		h, err := c.History(koewirectx(t), p)
		if err != nil {
			t.Fatalf("chat.history %+v: %v", p, err)
		}
		return h
	}
	ids := func(items []koewire.ChatItem) string {
		var out []string
		for _, it := range items {
			out = append(out, it.ID)
		}
		return strings.Join(out, " ")
	}
	all := history(koewire.ChatHistoryParams{Limit: ptr(int64(200))}).Items
	n := len(all)
	if h := historyText(koewire.ChatHistoryResult{Items: all}); n < 6 || !strings.HasPrefix(h, "user:hola\nassistant:Hecho: hola\nuser:lista\nassistant:Listado") {
		t.Fatalf("the whole chat (%d items):\n%s", n, h)
	}
	newest := history(koewire.ChatHistoryParams{Limit: ptr(int64(2))})
	if ids(newest.Items) != ids(all[n-2:]) || !newest.HasMore || newest.Cursor == nil {
		t.Fatalf("newest page %+v, want %s", newest, ids(all[n-2:]))
	}
	older := history(koewire.ChatHistoryParams{Before: newest.Cursor, Limit: ptr(int64(2))})
	if ids(older.Items) != ids(all[n-4:n-2]) || older.HasMore != (n > 4) || older.Cursor == nil {
		t.Fatalf("page before %+v, want %s", older, ids(all[n-4:n-2]))
	}
	oldest := history(koewire.ChatHistoryParams{Before: older.Cursor, Limit: ptr(int64(200))})
	if ids(oldest.Items) != ids(all[:n-4]) || oldest.HasMore {
		t.Fatalf("the rest before %+v, want %s", oldest, ids(all[:n-4]))
	}
	if _, err := c.SendPrompt(koewirectx(t), s, "otro", true, nil); err != nil {
		t.Fatalf("third turn: %v", err)
	}
	after := history(koewire.ChatHistoryParams{After: newest.Cursor})
	if h := historyText(*after); !strings.Contains(h, "user:otro") || !strings.Contains(h, "assistant:Tercero: otro") ||
		strings.Contains(h, "user:hola") || after.Cursor == nil {
		t.Fatalf("page after the newest one:\n%s", h)
	}
	for _, it := range after.Items {
		if it.Rev <= 0 {
			t.Fatalf("item without rev in the page after: %+v", it)
		}
	}
}

// TestE2EKoeWireRestartGap: the engine stopped and started again. A client that
// resyncs with the old boot_id gets gap (a new run, not a replay) and
// reloads: the session is still there, stopped, with its history.
func TestE2EKoeWireRestartGap(t *testing.T) {
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{{script.Say("Respuesta: {{prompt}}"), script.Stop()}}})
	// The engine keeps its port across the restart, as a real one does
	// (the device dials the address it paired with).
	e.listen = e.tcpAddr
	d := newKoeWireDevice(t, "android de prueba")
	eng := d.pairPIN(t, e)
	c := d.dial(t, eng)
	s := createSession(t, e, c, "reinicio")
	before := asOfSeq(t, c)
	if turn, err := c.SendPrompt(koewirectx(t), s, "primero", true, nil); err != nil || turn.Response != "Respuesta: primero" {
		t.Fatalf("turn %+v: %v", turn, err)
	}
	boot := c.BootID()
	lastSeq := asOfSeq(t, c)
	if lastSeq <= before {
		t.Fatalf("seq %d after the turn, %d before it", lastSeq, before)
	}

	// The same run replays what a client missed, without gap.
	replay := d.dial(t, eng)
	call(t, replay, koewire.RPCChatWatch, &koewire.ChatWatchParams{SessionIDs: []string{s.ID}})
	done, frames, err := replay.Resync(koewirectx(t), before, boot)
	if err != nil || done.Gap || done.Replayed == 0 || len(frames) == 0 {
		t.Fatalf("resync in the same run: %+v, %d frames, %v", done, len(frames), err)
	}
	for _, f := range frames {
		if f.Seq == nil || int64(*f.Seq) <= before {
			t.Fatalf("replayed %s with seq %v (asked after %d)", f.Type, f.Seq, before)
		}
	}

	// Stop: the live connection ends. Start again on the same data and port.
	if code := e.stop(t); code != 0 {
		t.Fatalf("the engine ended with %d:\n%s", code, e.logs())
	}
	select {
	case <-c.Done():
	case <-koewirectx(t).Done():
		t.Fatal("the connection outlived the engine")
	}
	e.start(t)
	if e.tcpAddr != e.listen {
		t.Fatalf("the engine came back on %s, not %s", e.tcpAddr, e.listen)
	}
	// The session, open when the engine stopped, comes back: its start is
	// live events, not a replay, so the resync below waits for it.
	e.waitState(t, s.ID, "ready")

	// The pinned certificate still holds; the welcome names a new run.
	c = d.dial(t, eng)
	if c.BootID() == boot {
		t.Fatalf("the restarted engine kept boot_id %s", boot)
	}
	call(t, c, koewire.RPCChatWatch, &koewire.ChatWatchParams{All: ptr(true)})
	done, frames, err = c.Resync(koewirectx(t), lastSeq, boot)
	if err != nil || !done.Gap || done.Replayed != 0 || len(frames) != 0 {
		t.Fatalf("resync after the restart: %+v, %d frames, %v", done, len(frames), err)
	}

	// The reload: session.list and chat.history.
	list := call(t, c, koewire.RPCSessionList, nil)
	found := false
	for _, x := range list.Sessions {
		if strings.EqualFold(x.ID, s.ID) {
			found = true
			if x.Name != s.Name || x.Status != koewire.SessionStatusRunning {
				t.Fatalf("session after the restart %+v", x)
			}
		}
	}
	if seq := asOfSeq(t, c); !found || seq < done.LastSeq {
		t.Fatalf("session.list after the restart (seq %d, resync %d): %+v", seq, done.LastSeq, list.Sessions)
	}
	h, err := c.History(koewirectx(t), koewire.ChatHistoryParams{SessionID: s.ID})
	if err != nil {
		t.Fatal(err)
	}
	if txt := historyText(*h); !strings.Contains(txt, "user:primero") || !strings.Contains(txt, "assistant:Respuesta: primero") {
		t.Fatalf("history after the restart:\n%s", txt)
	}
}

// TestE2EKoeWireSessionProcessUnauthorized: a process started inside a session
// connects on the local socket with the session role: it is admitted, and
// session.list answers unauthorized.
func TestE2EKoeWireSessionProcessUnauthorized(t *testing.T) {
	tmp := t.TempDir()
	e := newEngine(t, script.Script{})
	out, code := filepath.Join(tmp, "child.out"), filepath.Join(tmp, "child.code")
	cmd := shellQuote(filepath.Join(binDir, "koecode")) + " client sessions --json --socket " + shellQuote(e.sock) +
		" --data-dir " + shellQuote(e.data) + " > " + shellQuote(out) + " 2>&1; echo $? > " + shellQuote(code)
	sc := script.Script{Turns: [][]script.Step{{
		{Spawn: []string{"/bin/sh", "-c", cmd}},
		script.Say("lanzado"),
		script.Stop(),
	}}}
	if err := sc.Write(e.script); err != nil {
		t.Fatal(err)
	}
	e.start(t)
	s := e.newSession(t, "dentro")

	// From outside a session the same command lists the sessions: the
	// project's main one and this one.
	list := clientJSON[[]koewire.Session](t, e, "sessions")
	if len(list) != 2 || !slices.ContainsFunc(list, func(x koewire.Session) bool { return strings.EqualFold(x.ID, s.ID) }) {
		t.Fatalf("sessions %+v", list)
	}
	if turn := clientJSON[client.Turn](t, e, "send", "dentro", "conecta", "--wait"); turn.Outcome != client.OutcomeFinished {
		t.Fatalf("turn %+v", turn)
	}
	testutil.Eventually(t, "the client started from the session", waitTimeout, func() bool {
		return strings.TrimSpace(readFile(code)) != ""
	})
	got := readFile(out)
	if strings.TrimSpace(readFile(code)) != "1" || !strings.Contains(got, "the engine answered unauthorized") {
		t.Fatalf("the session's client ended with %s:\n%s\nfakeclaude:\n%s", strings.TrimSpace(readFile(code)), got, readFile(e.fakeLog))
	}
}

// Writing to a closed session, by KoeWire: session.send to a stopped session
// starts it, continuing its conversation, and the prompt reaches it once,
// even sent twice with the same message_id; it shows in the chat with that
// id, and the agent answers.
func TestE2EKoeWireSendToAClosedSession(t *testing.T) {
	e := startEngineTCP(t, script.Script{Turns: [][]script.Step{
		// Each agent process counts its own turns: the one started for the
		// prompt answers with the first.
		{script.Say("Respuesta: {{prompt}}"), script.Stop()},
		{script.Say("Respuesta: {{prompt}}"), script.Stop()},
	}})
	d := newKoeWireDevice(t, "android de prueba")
	c := d.dial(t, d.pairPIN(t, e))
	s := createSession(t, e, c, "cerrada")
	e.waitState(t, s.ID, "ready")
	if turn, err := c.SendPrompt(koewirectx(t), s, "hola", true, nil); err != nil || turn.Response != "Respuesta: hola" {
		t.Fatalf("first turn %+v %v\n%s", turn, err, e.logs())
	}
	call(t, c, koewire.RPCSessionClose, &koewire.SessionCloseParams{SessionID: s.ID})
	e.waitState(t, s.ID, "stopped")

	msg := client.NewMessageID()
	for range 2 {
		res := call(t, c, koewire.RPCSessionSend,
			&koewire.SessionSendParams{SessionID: s.ID, MessageID: msg, Text: "sigue"})
		if res.ItemID != msg {
			t.Fatalf("session.send to the closed session: item %q, want %q", res.ItemID, msg)
		}
	}
	e.waitState(t, s.ID, "ready")
	var agent string
	for _, x := range call(t, c, koewire.RPCSessionList, &koewire.SessionListParams{}).Sessions {
		if x.ID == s.ID {
			agent = client.Deref(x.AgentSessionID)
		}
	}
	limit := int64(50)
	var user, reply bool
	deadline := time.Now().Add(waitTimeout)
	for !user || !reply {
		if time.Now().After(deadline) {
			t.Fatalf("the chat after the send: user %v, reply %v\n%s", user, reply, readFile(e.fakeLog))
		}
		time.Sleep(50 * time.Millisecond)
		user, reply = false, false
		for _, it := range call(t, c, koewire.RPCChatHistory, &koewire.ChatHistoryParams{SessionID: s.ID, Limit: &limit}).Items {
			user = user || (it.ID == msg && it.User != nil && it.User.Text == "sigue")
			reply = reply || (it.Assistant != nil && it.Assistant.Text == "Respuesta: sigue")
		}
	}
	log := readFile(e.fakeLog)
	if agent == "" || !strings.Contains(log, "start --resume "+agent) {
		t.Errorf("not started again with its conversation %q:\n%s", agent, log)
	}
	if n := strings.Count(log, " prompt "); n != 2 {
		t.Errorf("%d prompts typed, want 2 (the message sent twice typed once):\n%s", n, log)
	}
}
