// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// In-process tests of `koecode client` against `koecode serve`
// running fakeclaude: the non-interactive subcommands on the local socket
// with --json (a turn with a tool, a permission granted and one denied, a
// question, cancel, history, close), and pairing by link and by PIN, with
// the paired clients over TCP+mTLS and a revocation.

import (
	"encoding/json"
	"koecode.ai/engine/internal/domain/plans"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/pairlink"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/private"
	"koecode.ai/engine/internal/wire/koewire"
)

// clientCLI runs `koecode client <args>` on the local socket of r.
func (r *serveRun) clientCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb lockedBuffer
	env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &out, stderr: &errb}
	full := append([]string{"client"}, args...)
	full = append(full, "--data-dir", r.data, "--socket", r.sock)
	code := dispatch(env, full)
	return code, out.String(), errb.String()
}

// clientJSON runs a client command with --json and decodes its output.
func clientJSON[T any](t *testing.T, r *serveRun, args ...string) T {
	t.Helper()
	code, out, errOut := r.clientCLI(t, append(args, "--json")...)
	var v T
	if code != 0 {
		t.Fatalf("client %v: code %d\n%s%s", args, code, out, errOut)
	}
	if err := json.Unmarshal([]byte(out), &v); err != nil {
		t.Fatalf("client %v: %v\n%s", args, err, out)
	}
	return v
}

// sendAsync runs `send --wait --json` in the background.
func sendAsync(t *testing.T, r *serveRun, session, text string) <-chan client.Turn {
	t.Helper()
	done := make(chan client.Turn, 1)
	// A failed assertion can skip waitTurn. Join the command before the
	// subtest ends, with the same deadline as waitTurn.
	t.Cleanup(func() { <-done })
	go func() {
		defer close(done)
		code, out, errOut := r.clientCLI(t, "send", session, text, "--wait", "--json", "--timeout", turnWait.String())
		var turn client.Turn
		if code != 0 || json.Unmarshal([]byte(out), &turn) != nil {
			t.Errorf("send %q: code %d\n%s%s", text, code, out, errOut)
		}
		done <- turn
	}()
	return done
}

const turnWait = 30 * time.Second

func waitTurn(t *testing.T, ch <-chan client.Turn) client.Turn {
	t.Helper()
	select {
	case turn := <-ch:
		return turn
	case <-time.After(turnWait):
		t.Fatal("the turn did not end")
	}
	return client.Turn{}
}

// waitState polls `sessions --json` until the session's state is want.
func waitState(t *testing.T, r *serveRun, id, want string) {
	t.Helper()
	testutil.Eventually(t, "session state "+want, 20*time.Second, func() bool {
		code, out, _ := r.clientCLI(t, "sessions", "--json")
		if code != 0 {
			return false
		}
		var list []koewire.Session
		if json.Unmarshal([]byte(out), &list) != nil {
			return false
		}
		for _, s := range list {
			if s.ID == id {
				return sessionStateText(s) == want || strings.HasPrefix(sessionStateText(s), want+" ")
			}
		}
		return false
	})
}

func TestClientLocalSubcommands(t *testing.T) {
	interrupted := map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "text", "text": "[Request interrupted by user]"},
	}}}
	sc := script.Script{Turns: [][]script.Step{
		// 1: a tool and a reply.
		{
			{Tool: &script.ToolCall{Name: "Read", Input: map[string]any{"file_path": "/etc/hosts"}}},
			script.Say("Hecho: {{prompt}}"),
			script.Stop(),
		},
		// 2: a permission, granted.
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "ls"}, Permission: true}},
			script.Say("Listado"),
			script.Stop(),
		},
		// 3: a permission, denied (the CLI aborts the turn).
		{
			{Tool: &script.ToolCall{Name: "Bash", Input: map[string]any{"command": "rm -rf /tmp/x"}, Permission: true}},
			script.Say("no debería llegar"),
			script.Stop(),
		},
		// 4: a question (the fake says the key it got: option 1 is key 2).
		{
			{Tool: &script.ToolCall{Name: "AskUserQuestion", Question: true, Input: map[string]any{"questions": []any{map[string]any{
				"question": "¿Qué color?", "header": "Color", "multiSelect": false,
				"options": []any{map[string]any{"label": "Rojo"}, map[string]any{"label": "Azul"}},
			}}}, After: []script.Step{script.Say("Elegiste {{answer}}")}}},
			script.Stop(),
		},
		// 5: a long turn, cancelled.
		{
			script.Say("Empiezo"),
			{AwaitKey: true,
				Cases:   map[string][]script.Step{"\x1b": {{Transcript: interrupted}}},
				Default: []script.Step{script.Say("no cancelado"), script.Stop()}},
		},
	}}
	r := startServe(t, sc)

	info := clientJSON[koewire.EngineInfoResult](t, r, "info")
	if info.Engine.EngineID != r.engine.id.EngineID() || info.Engine.EngineName != "motor-de-prueba" {
		t.Fatalf("info %+v", info)
	}
	code, out, _ := r.clientCLI(t, "info")
	if code != 0 || !strings.Contains(out, "Engine: motor-de-prueba (engine_id "+r.engine.id.EngineID()+")") || !strings.Contains(out, "local socket") || !strings.Contains(out, "Protocol: 5 (min 5)") {
		t.Fatalf("info: %d\n%s", code, out)
	}
	if info.Debug != nil {
		t.Fatalf("info without --debug carries debug %+v", info.Debug)
	}
	dbg := clientJSON[koewire.EngineInfoResult](t, r, "info", "--debug")
	if d := dbg.Debug; d == nil || d.Goroutines == 0 || d.RssBytes < 1<<20 || d.OpenFds <= 0 {
		t.Fatalf("info --debug %+v", dbg.Debug)
	}
	code, out, _ = r.clientCLI(t, "info", "--debug")
	if code != 0 || !strings.Contains(out, "Goroutines: ") || !strings.Contains(out, "Resident memory: ") || !strings.Contains(out, "Child processes: 0") {
		t.Fatalf("info --debug: %d\n%s", code, out)
	}

	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	if projects := clientJSON[[]koewire.Project](t, r, "projects"); len(projects) != 1 || projects[0].ID != proj.ID {
		t.Fatalf("projects %+v", projects)
	}
	// rpc: any method by name, its params as JSON (how scripts drive
	// plans).
	rec, _, err := r.engine.planSvc.CreatePlan(plans.Actor{}, proj.ID, plans.PlanFields{Title: ptr("Play"), Steps: []plans.StepInput{{Title: "Work"}}})
	if err != nil {
		t.Fatal(err)
	}
	archived := clientJSON[koewire.PlanArchiveResult](t, r, "rpc", koewire.MethodPlanArchive, `{"plan_id":"`+rec.Plan.ID+`"}`)
	if archived.Plan.Status != koewire.PlanStatusArchived || archived.Plan.ProjectID != proj.ID {
		t.Fatalf("rpc plan.archive %+v", archived.Plan)
	}
	if code, _, errOut := r.clientCLI(t, "rpc", koewire.MethodPlanGet, `{"plan_id":"`+strings.Repeat("0", 8)+`-0000-0000-0000-000000000000"}`); code != 1 || !strings.Contains(errOut, "not_found") {
		t.Fatalf("rpc of an unknown plan: %d %s", code, errOut)
	}
	if code, _, errOut := r.clientCLI(t, "rpc", "no.such", "{}"); code != 2 || !strings.Contains(errOut, "unknown KoeWire method") {
		t.Fatalf("rpc of an unknown method: %d %s", code, errOut)
	}
	// The project by name; flags after the arguments.
	s := clientJSON[koewire.Session](t, r, "session", "create", "Proyecto", "--name", "s1", "--permission-mode", "default")
	if s.Name != "s1" || client.Deref(s.ProjectID) != proj.ID || !client.Ready(&s) {
		t.Fatalf("session %+v", s)
	}
	waitState(t, r, s.ID, "ready")
	code, out, _ = r.clientCLI(t, "sessions")
	if code != 0 || !strings.Contains(out, s.ID) || !strings.Contains(out, "Proyecto") {
		t.Fatalf("sessions: %d\n%s", code, out)
	}

	t.Run("turn with a tool", func(t *testing.T) {
		// The session by name, the text in several words.
		turn := clientJSON[client.Turn](t, r, "send", "s1", "hola", "motor", "--wait")
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Hecho: hola motor" {
			t.Fatalf("turn %+v", turn)
		}
		if len(turn.Tools) != 1 || turn.Tools[0].Name != "Read" || turn.Tools[0].State != koewire.ChatToolStateSucceeded {
			t.Fatalf("tools %+v", turn.Tools)
		}
	})

	t.Run("permission granted", func(t *testing.T) {
		ch := sendAsync(t, r, s.ID[:8], "lista")
		waitState(t, r, s.ID, "waiting for permission")
		res := clientJSON[map[string]any](t, r, "permission", "s1", "allow")
		if res["decision"] != "allow" {
			t.Fatalf("result %+v", res)
		}
		turn := waitTurn(t, ch)
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Listado" || len(turn.Permissions) != 1 || turn.Permissions[0].Tool != "Bash" {
			t.Fatalf("turn %+v", turn)
		}
	})

	t.Run("permission denied", func(t *testing.T) {
		ch := sendAsync(t, r, s.ID, "borra")
		waitState(t, r, s.ID, "waiting for permission")
		code, out, errOut := r.clientCLI(t, "permission", s.ID, "deny")
		if code != 0 || !strings.Contains(out, "Permission denied.") {
			t.Fatalf("deny: %d\n%s%s", code, out, errOut)
		}
		turn := waitTurn(t, ch)
		if turn.Outcome != client.OutcomeDenied || strings.Contains(turn.Response, "no debería llegar") {
			t.Fatalf("turn %+v", turn)
		}
	})

	t.Run("question", func(t *testing.T) {
		ch := sendAsync(t, r, s.ID, "elige")
		waitState(t, r, s.ID, "waiting for an answer")
		code, out, errOut := r.clientCLI(t, "answer", s.ID, "1")
		if code != 0 || !strings.Contains(out, "Answered option 1.") {
			t.Fatalf("answer: %d\n%s%s", code, out, errOut)
		}
		turn := waitTurn(t, ch)
		if turn.Outcome != client.OutcomeFinished || turn.Response != "Elegiste 2" {
			t.Fatalf("turn %+v", turn)
		}
		if len(turn.Permissions) != 1 || turn.Permissions[0].Question == nil {
			t.Fatalf("question %+v", turn.Permissions)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		ch := sendAsync(t, r, s.ID, "trabajo largo")
		waitState(t, r, s.ID, "working")
		code, out, errOut := r.clientCLI(t, "cancel", s.ID)
		if code != 0 || !strings.Contains(out, "Cancelled.") {
			t.Fatalf("cancel: %d\n%s%s", code, out, errOut)
		}
		turn := waitTurn(t, ch)
		if turn.Outcome != client.OutcomeInterrupted || strings.Contains(turn.Response, "no cancelado") {
			t.Fatalf("turn %+v", turn)
		}
	})

	t.Run("history", func(t *testing.T) {
		h := clientJSON[koewire.ChatHistoryResult](t, r, "history", s.ID)
		texts := make([]string, 0, len(h.Items))
		for _, it := range h.Items {
			texts = append(texts, string(it.Kind)+":"+chatItemText(it))
		}
		joined := strings.Join(texts, "\n")
		for _, want := range []string{"user:hola motor", "assistant:Hecho: hola motor", "assistant:Listado"} {
			if !strings.Contains(joined, want) {
				t.Errorf("history lacks %q:\n%s", want, joined)
			}
		}
		code, out, _ := r.clientCLI(t, "history", s.ID)
		if code != 0 || !strings.Contains(out, "[user] hola motor") {
			t.Fatalf("history: %d\n%s", code, out)
		}
	})

	t.Run("errors", func(t *testing.T) {
		if code, _, errOut := r.clientCLI(t, "send", "nope", "hola"); code != 1 || !strings.Contains(errOut, `no session matches "nope"`) {
			t.Errorf("unknown session: %d %s", code, errOut)
		}
		if code, _, _ := r.clientCLI(t, "permission", s.ID, "maybe"); code != 2 {
			t.Errorf("bad answer: %d", code)
		}
		if code, _, _ := r.clientCLI(t, "frobnicate"); code != 2 {
			t.Errorf("unknown command: %d", code)
		}
		if code, _, errOut := r.clientCLI(t, "info", "--engine", "nowhere", "--config-dir", t.TempDir()); code != 1 || !strings.Contains(errOut, "no engine paired") {
			t.Errorf("unpaired engine: %d %s", code, errOut)
		}
	})

	if code, out, errOut := r.clientCLI(t, "close", s.ID); code != 0 || !strings.Contains(out, "closed") {
		t.Fatalf("close: %d\n%s%s", code, out, errOut)
	}
	// The project's main session, made with it and never started, and s1.
	statusOf := func(list []koewire.Session) koewire.SessionStatus {
		t.Helper()
		if len(list) != 2 || !slices.ContainsFunc(list, func(x koewire.Session) bool { return x.ID == client.Deref(proj.MainSessionID) }) {
			t.Fatalf("sessions %+v, want the project's main one and s1", list)
		}
		i := slices.IndexFunc(list, func(x koewire.Session) bool { return x.ID == s.ID })
		if i < 0 {
			t.Fatalf("sessions %+v without s1", list)
		}
		return list[i].Status
	}
	if status := statusOf(clientJSON[[]koewire.Session](t, r, "sessions")); status != koewire.SessionStatusStopped {
		t.Fatalf("s1 after close: %s", status)
	}

	// restart starts it again, resuming its conversation.
	if code, out, errOut := r.clientCLI(t, "restart", s.ID); code != 0 || !strings.Contains(out, "restarted (ready)") {
		t.Fatalf("restart: %d\n%s%s", code, out, errOut)
	}
	if status := statusOf(clientJSON[[]koewire.Session](t, r, "sessions")); status == koewire.SessionStatusStopped {
		t.Fatalf("s1 after restart: %s", status)
	}
	if res := clientJSON[map[string]any](t, r, "restart", s.ID); res["restarted"] != true {
		t.Fatalf("restart of a running session %+v", res)
	}
}

// openPairing runs `koecode pair` and returns the link and the PIN it shows,
// and a channel with its exit code.
func openPairing(t *testing.T, r *serveRun) (link, pin string, done <-chan int) {
	t.Helper()
	var out lockedBuffer
	ch := make(chan int, 1)
	go func() {
		var errb lockedBuffer
		env := &cliEnv{hooks: testHooks, stdin: strings.NewReader(""), stdout: &out, stderr: &errb}
		ch <- dispatch(env, []string{"pair", "--data-dir", r.data, "--socket", r.sock})
	}()
	linkRE := regexp.MustCompile(`Link: (koecode://pair\S+)`)
	pinRE := regexp.MustCompile(`PIN: (\d{6})`)
	testutil.Eventually(t, "the pairing link", 10*time.Second, func() bool {
		return linkRE.MatchString(out.String()) && pinRE.MatchString(out.String())
	})
	return linkRE.FindStringSubmatch(out.String())[1], pinRE.FindStringSubmatch(out.String())[1], ch
}

func waitCode(t *testing.T, ch <-chan int, what string) {
	t.Helper()
	select {
	case code := <-ch:
		if code != 0 {
			t.Fatalf("%s ended with %d", what, code)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("%s did not end", what)
	}
}

func TestClientPairAndRemote(t *testing.T) {
	r := startServeTCP(t, script.Script{Turns: [][]script.Step{script.DefaultTurn()}}, nil)
	cfgA, cfgB := t.TempDir(), t.TempDir()

	// Client A pairs by link (fp pinned from the link).
	link, _, done := openPairing(t, r)
	// Route the fixture address to the loopback-only listener.
	parsed, parseErr := pairlink.ParseLink(link)
	if parseErr != nil || !slices.Equal(parsed.Hosts, []string{"192.0.2.1"}) {
		t.Fatalf("fixture hosts %v, error %v", parsed.Hosts, parseErr)
	}
	parsed.Hosts[0] = "127.0.0.1"
	link = parsed.String()
	code, out, errOut := r.clientCLI(t, "pair", link, "--config-dir", cfgA, "--device-name", "cliente A")
	if code != 0 || !strings.Contains(out, "Paired with «motor-de-prueba» (engine_id "+r.engine.id.EngineID()+")") {
		t.Fatalf("pair by link: %d\n%s%s", code, out, errOut)
	}
	waitCode(t, done, "koecode pair")
	private.Check(t, filepath.Join(cfgA, "client.key"), filepath.Join(cfgA, "client.crt"), filepath.Join(cfgA, "engines.json"), cfgA)

	// Client B pairs by PIN, as the iPhone (the certificate trusted on
	// first use, then pinned).
	_, pin, done := openPairing(t, r)
	engB := clientJSON[client.Engine](t, r, "pair", "--host", r.engine.tcpAddr, "--pin", pin, "--config-dir", cfgB, "--device-name", "cliente B")
	waitCode(t, done, "koecode pair")
	if engB.EngineID != r.engine.id.EngineID() || engB.FP != r.engine.id.FingerprintHex() || engB.DeviceID == "" {
		t.Fatalf("engine B %+v", engB)
	}

	// Both talk to the engine over TCP+mTLS, by name and by host:port.
	code, out, errOut = r.clientCLI(t, "info", "--engine", "motor-de-prueba", "--config-dir", cfgA)
	if code != 0 || !strings.Contains(out, "Connected over TCP+mTLS to") {
		t.Fatalf("info A: %d\n%s%s", code, out, errOut)
	}
	infoB := clientJSON[koewire.EngineInfoResult](t, r, "info", "--engine", r.engine.tcpAddr, "--config-dir", cfgB)
	if infoB.Engine.EngineID != r.engine.id.EngineID() {
		t.Fatalf("info B %+v", infoB)
	}
	engines := clientJSON[[]client.Engine](t, r, "engines", "--config-dir", cfgA)
	if len(engines) != 1 || engines[0].Name != "motor-de-prueba" || engines[0].EngineID != r.engine.id.EngineID() {
		t.Fatalf("engines %+v", engines)
	}

	// A paired device may not list or revoke devices (x-auth, supuesto b):
	// that is for the engine's own machine, by the local socket.
	code, _, errOut = r.clientCLI(t, "devices", "--engine", "motor-de-prueba", "--config-dir", cfgA)
	if code != 1 || !strings.Contains(errOut, "unauthorized") {
		t.Fatalf("devices from a device: %d %s", code, errOut)
	}
	code, _, errOut = r.clientCLI(t, "revoke", engB.DeviceID[:8], "--engine", "motor-de-prueba", "--config-dir", cfgA)
	if code != 1 || !strings.Contains(errOut, "unauthorized") {
		t.Fatalf("revoke from a device: %d %s", code, errOut)
	}
	devices := clientJSON[[]koewire.PairedDevice](t, r, "devices", "--config-dir", cfgA)
	names := map[string]string{}
	for _, d := range devices {
		names[d.Name] = d.DeviceID
	}
	if len(devices) != 2 || names["cliente A"] == "" || names["cliente B"] != engB.DeviceID {
		t.Fatalf("devices %+v", devices)
	}

	// The engine's machine revokes B: B is refused from then on.
	code, out, errOut = r.clientCLI(t, "revoke", engB.DeviceID[:8], "--config-dir", cfgA)
	if code != 0 || !strings.Contains(out, "«cliente B»") {
		t.Fatalf("revoke: %d\n%s%s", code, out, errOut)
	}
	code, _, errOut = r.clientCLI(t, "info", "--engine", "motor-de-prueba", "--config-dir", cfgB)
	if code != 1 || !strings.Contains(errOut, "does not trust this client") {
		t.Fatalf("revoked client: %d %s", code, errOut)
	}
}
