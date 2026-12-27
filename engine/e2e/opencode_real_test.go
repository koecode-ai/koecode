// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && opencode

package e2e

// The real OpenCode e2e: `koecode serve` runs the OpenCode provider over the
// real `opencode` CLI and a real model, and `koecode client` drives its
// sessions as in the Claude Code e2e, through the scenarios the provider's
// capabilities allow.
//
// It is not part of the normal CI (scripts/ci.sh runs -tags e2e only): it
// needs OpenCode, the user's model credentials and the network, and it
// costs money. Run it with
//
//	go test -tags e2e,opencode -count=1 -run OpenCode -v ./e2e/...
//
// Each test has its own XDG folders (data, config, state) with a copy of
// the user's auth.json, which OpenCode 2 imports into its own data on the
// first run: the user's own OpenCode data and config are never read beyond
// that file, nor written. The model is the oldest anthropic haiku alias
// `opencode models` lists (OpenCode 2 lists no costs). Without the binary, the credentials,
// or when the credentials do not answer, every test is skipped with the
// reason.
//
// Environment (all optional):
//
//	KOECODE_OPENCODE_BIN      the CLI (default: opencode in the PATH, then ~/.opencode/bin/opencode)
//	KOECODE_OPENCODE_VERSION  the version required (default 2.5.1; "any" takes the binary's)
//	KOECODE_OPENCODE_AUTH     the auth.json copied (default: the user's; "none" copies nothing)
//	KOECODE_OPENCODE_MODEL    provider/model (default: the oldest anthropic haiku alias)

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// ocSetupTimeout bounds each command of the probe (the timeouts of a turn
// are in realagent_test.go).
const ocSetupTimeout = 5 * time.Minute

// ocTestedVersion is the OpenCode version the tests are measured with.
const ocTestedVersion = "2.5.1"

// ocReal is the real OpenCode every test of this file uses, checked once.
type ocReal struct {
	bin     string // the CLI
	version string
	model   string // provider/model
	auth    string // the auth.json copied into each test's data folder; "" for none
	// cache is the XDG cache shared by the tests (models.dev catalog and
	// plugins: OpenCode's downloads, none of the user's data).
	cache string
}

var (
	ocOnce  sync.Once
	ocSetup ocReal
	ocSkip  string
)

// realOpenCode returns the real OpenCode, or skips the test with the
// reason it cannot run.
func realOpenCode(t *testing.T) ocReal {
	t.Helper()
	ocOnce.Do(func() { ocSetup, ocSkip = probeOpenCode() })
	if ocSkip != "" {
		t.Skip("real OpenCode e2e skipped: " + ocSkip)
	}
	return ocSetup
}

// probeOpenCode finds the binary, its version, the credentials and the
// model, and makes one tiny prompt so a dead credential skips with its
// reason instead of failing every scenario; skip is "" when it all works.
func probeOpenCode() (oc ocReal, skip string) {
	bin, err := testutil.OpenCodeBinary()
	if err != nil {
		return oc, err.Error()
	}
	oc.bin = bin
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return oc, fmt.Sprintf("%s --version: %v", bin, err)
	}
	v, _ := agentkit.ParseVersion(string(out))
	oc.version = v.String()
	if want := envOr("KOECODE_OPENCODE_VERSION", ocTestedVersion); want != "any" && oc.version != want {
		return oc, fmt.Sprintf("%s is OpenCode %s and the tests need %s (set KOECODE_OPENCODE_BIN to a %s binary, or KOECODE_OPENCODE_VERSION=any)", bin, oc.version, want, want)
	}

	oc.auth, err = ocAuthFile()
	if err != nil {
		return oc, err.Error()
	}

	cache, err := os.MkdirTemp("", "koecode-oc-cache-")
	if err != nil {
		return oc, err.Error()
	}
	afterRun = append(afterRun, func() { _ = os.RemoveAll(cache) })
	oc.cache = cache
	probe, err := os.MkdirTemp("", "koecode-oc-probe-")
	if err != nil {
		return oc, err.Error()
	}
	defer os.RemoveAll(probe)
	x, err := oc.newXDG(probe)
	if err != nil {
		return oc, err.Error()
	}
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), ocSetupTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, args...)
		cmd.Dir = x.work
		cmd.Env = append(os.Environ(), x.env...)
		cmd.Stdin = nil
		var b bytes.Buffer
		cmd.Stdout, cmd.Stderr = &b, &b
		err := cmd.Run()
		s := escRE.ReplaceAllString(b.String(), "")
		if err == nil && strings.Contains(s, "Error:") {
			err = errors.New("it printed an error")
		}
		return s, err
	}

	// --standalone: a private server of the probe's own, not OpenCode 2's
	// background service.
	oc.model = os.Getenv("KOECODE_OPENCODE_MODEL")
	if oc.model == "" {
		out, err := run("models", "--standalone")
		if err != nil {
			return oc, fmt.Sprintf("opencode models: %v: %s", err, lastLine(out))
		}
		if oc.model = oldestHaiku(out); oc.model == "" {
			return oc, "opencode models lists no anthropic haiku"
		}
	}
	// One tiny prompt: the credentials answer or the reason is OpenCode's.
	if out, err := run("run", "--standalone", "--archived", "-m", oc.model, "Reply with the single word: ok"); err != nil {
		return oc, fmt.Sprintf("OpenCode %s with %s does not answer (%v): %s", oc.version, oc.model, err, lastLine(out))
	}
	return oc, ""
}

// ocAuthFile is the auth.json to copy: $KOECODE_OPENCODE_AUTH ("none" for
// none) or the user's ($XDG_DATA_HOME/opencode or ~/.local/share/opencode).
func ocAuthFile() (string, error) {
	p := os.Getenv("KOECODE_OPENCODE_AUTH")
	switch {
	case p == "none":
		return "", nil
	case p == "":
		data := os.Getenv("XDG_DATA_HOME")
		if data == "" {
			home, _ := os.UserHomeDir()
			data = filepath.Join(home, ".local", "share")
		}
		p = filepath.Join(data, "opencode", "auth.json")
	}
	if _, err := os.Stat(p); err != nil {
		return "", fmt.Errorf("no OpenCode credentials: %v (log in with `opencode auth login`, or set KOECODE_OPENCODE_AUTH)", err)
	}
	return p, nil
}

// haikuRE is an anthropic haiku alias in `opencode models`: no date, its
// version as two numbers.
var haikuRE = regexp.MustCompile(`(?m)^anthropic/claude-haiku-(\d+)-(\d+)$`)

// oldestHaiku picks, from `opencode models` (one provider/model a line),
// the anthropic haiku alias of the lowest version: OpenCode 2 lists no
// costs, and the oldest haiku is the one the tests were measured with.
func oldestHaiku(out string) string {
	best, bestMajor, bestMinor := "", 0, 0
	for _, m := range haikuRE.FindAllStringSubmatch(out, -1) {
		major, _ := strconv.Atoi(m[1])
		minor, _ := strconv.Atoi(m[2])
		if best == "" || major < bestMajor || major == bestMajor && minor < bestMinor {
			best, bestMajor, bestMinor = m[0], major, minor
		}
	}
	return best
}

// ocXDG is one test's XDG folders.
type ocXDG struct {
	env  []string
	work string // a scratch folder (the probe's working directory)
}

// newXDG makes the XDG folders under root: data with the copy of
// auth.json (0600), config, state, and the shared cache.
func (oc ocReal) newXDG(root string) (ocXDG, error) {
	x := ocXDG{work: filepath.Join(root, "work")}
	dirs := map[string]string{
		"XDG_DATA_HOME":   filepath.Join(root, "xdg", "data"),
		"XDG_CONFIG_HOME": filepath.Join(root, "xdg", "config"),
		"XDG_STATE_HOME":  filepath.Join(root, "xdg", "state"),
		"XDG_CACHE_HOME":  oc.cache,
	}
	for _, d := range []string{x.work, filepath.Join(dirs["XDG_DATA_HOME"], "opencode"), filepath.Join(dirs["XDG_CONFIG_HOME"], "opencode"), dirs["XDG_STATE_HOME"]} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return x, err
		}
	}
	if oc.auth != "" {
		if err := copyFile(oc.auth, filepath.Join(dirs["XDG_DATA_HOME"], "opencode", "auth.json"), 0o600); err != nil {
			return x, err
		}
	}
	for k, v := range dirs {
		x.env = append(x.env, k+"="+v)
	}
	slices.Sort(x.env)
	x.env = append(x.env, "OPENCODE_DISABLE_AUTOUPDATE=1")
	return x, nil
}

// startOpenCodeEngine is `koecode serve` whose OpenCode provider runs the
// real CLI with the test's own XDG folders: the CLI is first in the PATH
// of the engine and of the login shell its servers start in.
func startOpenCodeEngine(t *testing.T, oc ocReal) *engine {
	t.Helper()
	e := newEngine(t, script.Script{})
	e.listen = "127.0.0.1:0" // some tests pair a device over TCP
	x, err := oc.newXDG(filepath.Join(filepath.Dir(e.home), "opencode"))
	if err != nil {
		t.Fatal(err)
	}
	ocDir := filepath.Join(filepath.Dir(e.home), "opencode-bin")
	if err := os.MkdirAll(ocDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(oc.bin, filepath.Join(ocDir, "opencode")); err != nil {
		t.Fatal(err)
	}
	profile := fmt.Sprintf("PATH=%s:%s:\"$PATH\"\nexport PATH\n", shellQuote(ocDir), shellQuote(binDir))
	if err := os.WriteFile(filepath.Join(e.home, ".profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	e.extraEnv = append(x.env, "PATH="+ocDir+string(os.PathListSeparator)+binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	gitIn(t, e, e.cwd, "init", "-q", "-b", "main")
	e.start(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("engine log:\n%s", e.logs())
		}
	})
	t.Logf("OpenCode %s (%s), model %s", oc.version, oc.bin, oc.model)
	return e
}

// newOpenCodeSession creates the project (once) and a real OpenCode
// session in mode, and waits until it is ready.
func (e *engine) newOpenCodeSession(t *testing.T, oc ocReal, name, mode string) koewire.Session {
	t.Helper()
	if projects := clientJSON[[]koewire.Project](t, e, "projects"); len(projects) == 0 {
		clientJSON[koewire.Project](t, e, "project", "create", "Proyecto", e.cwd)
	}
	s := clientJSON[koewire.Session](t, e, "session", "create", "Proyecto", "--name", name,
		"--provider", "opencode", "--model", oc.model, "--permission-mode", mode)
	if s.Provider == nil || *s.Provider != koewire.AgentProviderOpencode {
		t.Fatalf("session created with provider %v", s.Provider)
	}
	e.waitState(t, s.ID, "ready")
	return s
}

// writeFilePrompt asks for one file, written with OpenCode's write tool
// and nothing else, so the turn asks one edit permission.
func writeFilePrompt(name, content string) string {
	return fmt.Sprintf("Create a file named %s in the current folder whose only content is the line: %s\n"+
		"Use the write tool once. Do not run any command, do not read anything and do not do anything else. "+
		"When it is written, reply with one short sentence.", name, content)
}

// TestE2EOpenCodeEditPermission: in default mode a write asks an edit
// permission; the client allows it, the file exists, the chat has the reply
// and the tool, and the session is idle again.
func TestE2EOpenCodeEditPermission(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "permiso", "default")

	const file, content = "hola.txt", "hola desde opencode"
	turn := e.sendTurn(t, s.ID, writeFilePrompt(file, content))
	asked := e.waitShow(t, s.ID, "edit permission", agentPromptTimeout, func(x koewire.Session) bool {
		return x.Activity == koewire.SessionActivityWaitingPermission && x.PendingPermission != nil
	})
	pp := asked.PendingPermission
	t.Logf("permission: tool %q, %q", pp.Tool, pp.Message)
	if pp.Question != nil {
		t.Fatalf("a question instead of a permission: %+v", pp)
	}
	if _, err := os.Stat(filepath.Join(e.cwd, file)); err == nil {
		t.Fatalf("%s written before the permission was answered", file)
	}
	if code, out, errOut := e.client(t, "permission", s.ID, "allow"); code != 0 || !strings.Contains(out, "Permission granted.") {
		t.Fatalf("permission allow: %d\n%s%s", code, out, errOut)
	}
	got := e.awaitTurn(t, turn)
	t.Logf("turn: outcome %s, tools %+v, permissions %d, reply %q", got.Outcome, got.Tools, len(got.Permissions), got.Response)
	if got.Outcome != client.OutcomeFinished {
		t.Errorf("turn outcome %q, want %q", got.Outcome, client.OutcomeFinished)
	}
	if len(got.Permissions) == 0 {
		t.Error("send --wait saw no permission")
	}
	checkFile(t, e, file, content)

	items := e.history(t, s.ID)
	tools := toolItems(items)
	if !hasAssistantText(items) {
		t.Errorf("the chat has no reply text: %+v", items)
	}
	if !slices.ContainsFunc(tools, func(tl koewire.ChatTool) bool { return tl.State == koewire.ChatToolStateSucceeded }) {
		t.Errorf("the chat has no finished tool: %v", toolNames(tools))
	}
	t.Logf("chat tools: %v", toolNames(tools))
	e.waitState(t, s.ID, "ready")
	if x := e.show(t, s.ID); x.PendingPermission != nil {
		t.Errorf("a permission is still pending: %+v", x.PendingPermission)
	}
}

// TestE2EOpenCodeBypassPermissions: in bypassPermissions the same write asks
// nothing.
func TestE2EOpenCodeBypassPermissions(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "bypass", "bypassPermissions")

	const file, content = "libre.txt", "sin permiso"
	turn := e.sendTurn(t, s.ID, writeFilePrompt(file, content))
	// Polled while the turn runs: the session never waits for a permission.
	asked := make(chan koewire.PendingPermission, 1)
	stop := make(chan struct{})
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(200 * time.Millisecond):
			}
			code, out, _ := e.client(t, "session", "show", s.ID, "--json")
			var x koewire.Session
			if code == 0 && json.Unmarshal([]byte(out), &x) == nil && x.PendingPermission != nil {
				asked <- *x.PendingPermission
				return
			}
		}
	}()
	got := e.awaitTurn(t, turn)
	close(stop)
	select {
	case pp := <-asked:
		t.Errorf("bypassPermissions asked a permission: %+v", pp)
	default:
	}
	t.Logf("turn: outcome %s, tools %+v, reply %q", got.Outcome, got.Tools, got.Response)
	if got.Outcome != client.OutcomeFinished || len(got.Permissions) != 0 {
		t.Errorf("turn outcome %q with %d permissions, want finished with none", got.Outcome, len(got.Permissions))
	}
	checkFile(t, e, file, content)
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodeLongPrompt: a prompt of more than 2 KB with line breaks
// reaches the agent whole: the history has it byte for byte.
func TestE2EOpenCodeLongPrompt(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "largo", "default")

	prompt := longPrompt()
	if len(prompt) <= 2048 || !strings.Contains(prompt, "\n") {
		t.Fatalf("the prompt has %d bytes", len(prompt))
	}
	got := e.awaitTurn(t, e.sendTurn(t, s.ID, prompt))
	if got.Outcome != client.OutcomeFinished {
		t.Errorf("turn outcome %q", got.Outcome)
	}
	t.Logf("%d bytes sent; reply %q", len(prompt), got.Response)
	items := e.history(t, s.ID)
	i := slices.IndexFunc(items, func(it koewire.ChatItem) bool { return it.User != nil })
	if i < 0 {
		t.Fatalf("no user item in the history: %+v", items)
	}
	if text := items[i].User.Text; text != prompt {
		t.Errorf("the history has the prompt with %d bytes, sent %d:\n%q", len(text), len(prompt), text)
	}
	if !hasAssistantText(items) {
		t.Errorf("the chat has no reply: %+v", items)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodeKoeCodeMCP: the agent calls the `koecode` MCP server's
// tools and the engine answers them as that session: the task created goes
// to the session's project and list_tasks, the session's own view, lists it.
func TestE2EOpenCodeKoeCodeMCP(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "mcp", "default")
	project := clientJSON[[]koewire.Project](t, e, "projects")[0]

	title := fmt.Sprintf("Tarea e2e %d", time.Now().UnixNano()%100000)
	prompt := fmt.Sprintf("Use the koecode MCP tools: first call koecode_create_task with the title %q, "+
		"then call koecode_list_tasks and reply with the titles it lists. Do not do anything else.", title)
	got := e.awaitTurn(t, e.sendTurn(t, s.ID, prompt))
	t.Logf("turn: outcome %s, tools %+v, reply %q", got.Outcome, got.Tools, got.Response)
	if got.Outcome != client.OutcomeFinished {
		t.Errorf("turn outcome %q", got.Outcome)
	}
	tools := toolItems(e.history(t, s.ID))
	for _, name := range []string{"koecode_create_task", "koecode_list_tasks"} {
		if !slices.ContainsFunc(tools, func(tl koewire.ChatTool) bool { return tl.Name == name && tl.State == koewire.ChatToolStateSucceeded }) {
			t.Errorf("the chat has no finished %s: %v", name, toolNames(tools))
		}
	}
	if !strings.Contains(got.Response, title) {
		t.Errorf("the reply does not list %q (list_tasks as the session): %q", title, got.Response)
	}
	// The engine took the call as this session: the task is in its
	// project (a process outside every session is refused).
	tasks := e.projectTasks(t, project.ID)
	if !slices.ContainsFunc(tasks, func(tk koewire.Task) bool { return tk.Title == title }) {
		t.Errorf("project %s has no task %q: %+v", project.ID, title, tasks)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodeQuestion: the agent asks with the question tool; the client
// answers with an option and the model gets it.
func TestE2EOpenCodeQuestion(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "pregunta", "default")

	turn := e.sendTurn(t, s.ID, "Use the question tool once to ask me which color I prefer, with exactly two options: Red and Blue. "+
		"Do not do anything else. After I answer, reply with only the color I chose.")
	asked := e.waitShow(t, s.ID, "question", agentPromptTimeout, func(x koewire.Session) bool {
		return x.PendingPermission != nil && x.PendingPermission.Question != nil
	})
	q := asked.PendingPermission.Question
	t.Logf("question: %+v", q)
	if len(q.Questions) != 1 {
		t.Fatalf("%d questions, want 1", len(q.Questions))
	}
	blue := slices.IndexFunc(q.Questions[0].Options, func(o koewire.QuestionOption) bool { return strings.EqualFold(o.Label, "Blue") })
	if blue < 0 {
		t.Fatalf("no Blue option: %+v", q.Questions[0].Options)
	}
	if code, out, errOut := e.client(t, "answer", s.ID, fmt.Sprint(blue)); code != 0 {
		t.Fatalf("answer: %d\n%s%s", code, out, errOut)
	}
	got := e.awaitTurn(t, turn)
	t.Logf("turn: outcome %s, tools %+v, reply %q", got.Outcome, got.Tools, got.Response)
	if got.Outcome != client.OutcomeFinished {
		t.Errorf("turn outcome %q", got.Outcome)
	}
	if !strings.Contains(strings.ToLower(got.Response), "blue") {
		t.Errorf("the model did not get the answer: %q", got.Response)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodePlanMode: in plan mode the agent does not write, and is not
// asked to: edits are denied (with the config's edit: ask the plan agent
// asked and wrote once allowed). A permission it asks for anything else is
// denied.
func TestE2EOpenCodePlanMode(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "plan", "plan")

	const file = "plan.txt"
	turn := e.sendTurn(t, s.ID, writeFilePrompt(file, "no debería existir"))
	var asked []string
	var got client.Turn
	deadline := time.After(agentTurnTimeout + 10*time.Second)
	for done := false; !done; {
		select {
		case got = <-turn:
			done = true
		case <-deadline:
			t.Fatalf("the turn did not end\n%s", e.logs())
		case <-time.After(300 * time.Millisecond):
			if x := e.show(t, s.ID); x.PendingPermission != nil {
				asked = append(asked, x.PendingPermission.Tool)
				e.client(t, "permission", s.ID, "deny")
			}
		}
	}
	t.Logf("turn: outcome %s, tools %+v, asked %v, reply %q", got.Outcome, got.Tools, asked, got.Response)
	if _, err := os.Stat(filepath.Join(e.cwd, file)); err == nil {
		t.Errorf("plan mode wrote %s", file)
	}
	for _, tool := range asked {
		if tool == "write" || tool == "edit" {
			t.Errorf("plan mode asked to %s", tool)
		}
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2EOpenCodeCompact: /compact summarizes the conversation with the
// session's model: the session goes through compacting, and what was said
// before survives in the summary.
func TestE2EOpenCodeCompact(t *testing.T) {
	oc := realOpenCode(t)
	e := startOpenCodeEngine(t, oc)
	s := e.newOpenCodeSession(t, oc, "compactar", "default")
	word := fmt.Sprintf("KOE%06d", time.Now().UnixNano()%1000000)

	if got := e.awaitTurn(t, e.sendTurn(t, s.ID, "Remember this code word for later: "+word+". Reply only with: ok")); got.Outcome != client.OutcomeFinished {
		t.Fatalf("first turn: %+v", got)
	}
	e.waitState(t, s.ID, "ready")
	// The engine's events, to see the compaction however short it is.
	w := e.attach(t, "--watch", s.ID, "--json")
	w.WaitErr(t, "watching «compactar»")
	if code, out, errOut := e.client(t, "send", s.ID, "/compact"); code != 0 {
		t.Fatalf("send /compact: %d\n%s%s", code, out, errOut)
	}
	compacting := w.waitEvent(t, "compacting", func(ev event) bool {
		return ev.session() == s.ID && ev.activity() == string(koewire.SessionActivityCompacting)
	})
	w.waitEvent(t, "the end of the compaction", func(ev event) bool {
		return turnFinished(ev, s.ID) && ev.Seq != nil && compacting.Seq != nil && *ev.Seq > *compacting.Seq
	})
	e.waitShow(t, s.ID, "idle after compacting", agentPromptTimeout, func(x koewire.Session) bool { return x.Activity == koewire.SessionActivityIdle })

	got := e.awaitTurn(t, e.sendTurn(t, s.ID, "What was the code word I asked you to remember? Reply only with the code word."))
	t.Logf("after /compact: outcome %s, reply %q", got.Outcome, got.Response)
	if got.Outcome != client.OutcomeFinished || !strings.Contains(got.Response, word) {
		t.Errorf("after /compact: %q, want %s", got.Response, word)
	}
	e.waitState(t, s.ID, "ready")
}

func copyFile(from, to string, mode os.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// sendTurn is `send <s> <text> --wait --json` in the background.
func (e *engine) sendTurn(t *testing.T, id, text string) <-chan client.Turn {
	t.Helper()
	ch := make(chan client.Turn, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), agentTurnTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, filepath.Join(binDir, "koecode"), e.clientArgs([]string{"send", id, text, "--wait", "--json"})...)
		cmd.Env = e.env()
		var out, errb bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &errb
		err := cmd.Run()
		var turn client.Turn
		if err != nil || json.Unmarshal(out.Bytes(), &turn) != nil {
			t.Errorf("send --wait: %v\n%s%s", err, out.String(), errb.String())
		}
		ch <- turn
	}()
	return ch
}

func (e *engine) awaitTurn(t *testing.T, ch <-chan client.Turn) client.Turn {
	t.Helper()
	select {
	case turn := <-ch:
		return turn
	case <-time.After(agentTurnTimeout + 10*time.Second):
		t.Fatalf("the turn did not end\n%s", e.logs())
	}
	return client.Turn{}
}

func toolItems(items []koewire.ChatItem) []koewire.ChatTool {
	var tools []koewire.ChatTool
	for _, it := range items {
		if it.Tool != nil {
			tools = append(tools, *it.Tool)
		}
	}
	return tools
}
