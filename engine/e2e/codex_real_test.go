// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build e2e && codex

package e2e

// The real Codex e2e: `koecode serve` runs the Codex provider over the real
// `codex app-server` and a real OpenAI model, and `koecode client` drives
// its sessions through the tests of this file and codex_lifecycle_test.go.
// The tests check the session's state (activity, pending permission,
// history, files), not the arrival of a given message, which a real agent
// may send or not.
//
// It is not part of the normal CI (scripts/ci.sh vets and staticchecks it
// without running it): it needs Codex, a credential and the network, and
// it costs money. Run it with
//
//	go test -tags e2e,codex -count=1 -run Codex -v ./e2e/
//
// and on Linux with scripts/codex-linux.sh.
//
// One probe per run checks the version, the credential (account/read),
// that the model is in model/list and that a tiny prompt is answered;
// when something fails every test is skipped with the reason, the version
// and the model. Each test has its own CODEX_HOME with a 0600 copy of the
// credential and a config.toml with the model and the lowest reasoning
// effort: the user's Codex files are never read beyond the credential, nor
// written. A copy that ends different from the original (Codex renewed its
// tokens) is reported at the end of the run.
//
// Spending: every test declares the model calls it needs and the probe takes
// one; they add up to cxMaxModelCalls. The calls each test made are counted
// from its CODEX_HOME's rollouts and logged; a test that would start past
// the limit is skipped. The run's total is printed at the end ("codex e2e: …
// model calls").
//
// Environment (all optional):
//
//	KOECODE_CODEX_BIN        the CLI (default: codex in the PATH, then ~/.local/bin/codex)
//	KOECODE_CODEX_VERSION    the exact version required (default: codex.MinVersion or newer; "any" takes the binary's)
//	KOECODE_CODEX_AUTH       the auth.json copied (default ~/.codex/auth.json; "env" writes one with
//	                         $OPENAI_API_KEY or $CODEX_API_KEY, which is also used when the file is missing)
//	KOECODE_CODEX_MODEL      the model (default cxDefaultModel, the cheapest model/list offered)
//	KOECODE_CODEX_EFFORT     the reasoning effort (default: the lowest the model supports)
//	KOECODE_CODEX_MAX_CALLS  the model calls a run may make, the probe's included (default 15)
//	KOECODE_CODEX_NO_PROMPT  set: the probe makes no prompt and only the tests without model calls
//	                         run (Memory), for a free check of the harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/wire/koewire"
)

// cxDefaultModel is the tests' default model, fixed by hand: the cheapest
// one model/list offered the account when it was chosen (the recordings' too,
// internal/testutil/fakecodex/recordings/README.md).
const cxDefaultModel = "gpt-6-luna"

// cxDefaultModelCost is cxDefaultModel's list price.
const cxDefaultModelCost = "$0.10 input, $0.01 cached input, $0.50 output per million tokens"

// cxDefaultModelPrice is cxDefaultModelCost in dollars per million tokens, for
// the run's estimated cost (only of cxDefaultModel).
var cxDefaultModelPrice = struct{ input, cached, output float64 }{0.10, 0.01, 0.50}

// cxMaxModelCalls bounds the model calls of one run, the probe's included.
const cxMaxModelCalls = 15

// cxSetupTimeout bounds the probe.
const cxSetupTimeout = 3 * time.Minute

// cxEfforts are Codex's reasoning efforts, lowest first.
var cxEfforts = []string{"none", "minimal", "low", "medium", "high", "xhigh", "max", "ultra"}

// cxReal is the real Codex every test of this file uses, checked once.
type cxReal struct {
	bin     string // the CLI
	version string
	model   string
	effort  string // the reasoning effort of every thread (config.toml)
	account string // account/read's type: apiKey, chatgpt (with its plan)
	cost    string // the model's price, or the ChatGPT plan
	// auth is where the credential came from: a file, or the variable a
	// key was read from.
	auth string
	// authData is the auth.json written into each CODEX_HOME.
	authData []byte
	// secrets are the credential's secret values (keys, tokens): none may
	// reach the agent's commands nor the `koecode mcp` server
	// (TestE2ECodexCredentialsHidden).
	secrets []string
	// noPrompt is a probe without its prompt (KOECODE_CODEX_NO_PROMPT):
	// only the tests without model calls run.
	noPrompt bool
}

var (
	cxOnce  sync.Once
	cxSetup cxReal
	cxSkip  string

	// cxMu guards the run's accounting.
	cxMu      sync.Mutex
	cxCalls   int      // model calls of the run, the probe's included
	cxUse     tokenUse // the tokens of those calls
	cxTests   []string // "<test>: <calls>" of every test that ran
	cxRenewed []string // tests whose copy of auth.json changed
)

// realCodex returns the real Codex, or skips the test with the reason it
// cannot run; budget is the model calls the test needs. A test that would
// take the run past the limit is skipped too.
func realCodex(t *testing.T, budget int) cxReal {
	t.Helper()
	cxOnce.Do(func() {
		cxSetup, cxSkip = probeCodex()
		afterRun = append(afterRun, cxReport)
	})
	if cxSkip != "" {
		t.Skip("real Codex e2e skipped: " + cxSkip)
	}
	if cxSetup.noPrompt && budget > 0 {
		t.Skipf("real Codex e2e skipped: it needs %d model calls and KOECODE_CODEX_NO_PROMPT is set", budget)
	}
	limit := cxMaxModelCalls
	if v, err := strconv.Atoi(os.Getenv("KOECODE_CODEX_MAX_CALLS")); err == nil {
		limit = v
	}
	cxMu.Lock()
	calls := cxCalls
	cxMu.Unlock()
	if calls+budget > limit {
		t.Skipf("real Codex e2e skipped: it needs %d model calls and the run made %d of at most %d (KOECODE_CODEX_MAX_CALLS)", budget, calls, limit)
	}
	return cxSetup
}

// cxReport prints the run's model calls and the renewed credentials.
func cxReport() {
	cxMu.Lock()
	defer cxMu.Unlock()
	fmt.Fprintf(os.Stderr, "codex e2e: %d model calls in this run, the probe's included (at most %d): %s\n",
		cxCalls, cxMaxModelCalls, strings.Join(cxTests, ", "))
	cost := ""
	if cxSetup.model == cxDefaultModel {
		cost = fmt.Sprintf(", about $%.4f at %s's price (%s)", cxUse.cost(), cxDefaultModel, cxDefaultModelCost)
	}
	fmt.Fprintf(os.Stderr, "codex e2e: tokens %s%s\n", cxUse, cost)
	if len(cxRenewed) > 0 {
		fmt.Fprintf(os.Stderr, "codex e2e: Codex renewed the tokens of the copy of auth.json in %s: the user's own login may need renewing (it was not written)\n",
			strings.Join(cxRenewed, ", "))
	}
}

// probeCodex finds the binary, its version, the credential, the model and
// its effort, and makes one tiny prompt, so a dead credential skips with
// its reason instead of failing every scenario; skip is "" when it all
// works. The reason names the version and the model.
func probeCodex() (cx cxReal, skip string) {
	defer func() {
		if skip != "" {
			skip = fmt.Sprintf("%s (codex %s at %s, model %s)", skip, orUnknown(cx.version), orUnknown(cx.bin), orUnknown(cx.model))
		}
	}()
	cx.model = envOr("KOECODE_CODEX_MODEL", cxDefaultModel)
	bin, err := testutil.CodexBinary()
	if err != nil {
		return cx, err.Error()
	}
	cx.bin = bin
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return cx, fmt.Sprintf("%s --version: %v", bin, err)
	}
	v, ok := agentkit.ParseVersion(string(out))
	if !ok {
		return cx, fmt.Sprintf("%s --version gives no version: %q", bin, strings.TrimSpace(string(out)))
	}
	cx.version = v.String()
	switch want := os.Getenv("KOECODE_CODEX_VERSION"); {
	case want == "any":
	case want != "" && v.String() != want:
		return cx, fmt.Sprintf("Codex %s and the run asks for %s (KOECODE_CODEX_VERSION; \"any\" takes the binary's)", v, want)
	case want == "" && !v.AtLeast(codex.MinVersion):
		return cx, fmt.Sprintf("Codex %s is older than the minimum %s (set KOECODE_CODEX_BIN to a newer one, or KOECODE_CODEX_VERSION)", v, codex.MinVersion)
	}

	cx.auth, cx.authData, err = cxCredential()
	if err != nil {
		return cx, err.Error()
	}
	cx.secrets = secretsOf(cx.authData)

	root, err := os.MkdirTemp("", "koecode-cx-probe-")
	if err != nil {
		return cx, err.Error()
	}
	// Codex's background work may still write in CODEX_HOME after the
	// server ends: removed at the end of the run, errors ignored.
	afterRun = append(afterRun, func() { _ = os.RemoveAll(root) })
	home := filepath.Join(root, "codex-home")
	work := filepath.Join(root, "work")
	for _, d := range []string{home, work} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return cx, err.Error()
		}
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), cx.authData, 0o600); err != nil {
		return cx, err.Error()
	}
	if out, err := exec.Command("git", "-C", work, "init", "-q").CombinedOutput(); err != nil {
		return cx, fmt.Sprintf("git init: %v %s", err, out)
	}
	ctx, cancel := context.WithTimeout(context.Background(), cxSetupTimeout)
	defer cancel()
	srv, err := startProbeServer(ctx, bin, home, work)
	if err != nil {
		return cx, err.Error()
	}
	defer srv.close()

	var account struct {
		Account *struct {
			Type     string `json:"type"`
			PlanType string `json:"planType"`
		} `json:"account"`
		RequiresOpenaiAuth bool `json:"requiresOpenaiAuth"`
	}
	if err := srv.conn.Call(ctx, "account/read", map[string]any{}, &account); err != nil {
		return cx, fmt.Sprintf("account/read: %v%s", err, srv.stderrTail())
	}
	if account.Account == nil {
		if account.RequiresOpenaiAuth {
			return cx, fmt.Sprintf("the credential %s gives no account: a login or an API key is needed (account/read)", cx.auth)
		}
		cx.account = "none"
	} else {
		cx.account = account.Account.Type
	}
	switch {
	case cx.account == "chatgpt":
		cx.account += " (" + orUnknown(account.Account.PlanType) + ")"
		cx.cost = "ChatGPT plan (" + orUnknown(account.Account.PlanType) + "), no price per token"
	case cx.model == cxDefaultModel:
		cx.cost = cxDefaultModelCost
	default:
		cx.cost = "price not annotated"
	}

	models, err := listModels(ctx, srv.conn)
	if err != nil {
		return cx, fmt.Sprintf("model/list: %v%s", err, srv.stderrTail())
	}
	i := slices.IndexFunc(models, func(m cxModel) bool { return m.ID == cx.model || m.Model == cx.model })
	if i < 0 {
		var ids []string
		for _, m := range models {
			ids = append(ids, m.ID)
		}
		return cx, fmt.Sprintf("model/list of this account has no %s; it offers %s (set KOECODE_CODEX_MODEL)", cx.model, strings.Join(ids, ", "))
	}
	cx.effort = os.Getenv("KOECODE_CODEX_EFFORT")
	if cx.effort == "" {
		cx.effort = lowestEffort(models[i])
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(cx.config()), 0o600); err != nil {
		return cx, err.Error()
	}

	if os.Getenv("KOECODE_CODEX_NO_PROMPT") != "" {
		cx.noPrompt = true
		return cx, ""
	}
	// One tiny prompt: the credential answers, or the reason is Codex's.
	// The thread asks for nothing and cannot write.
	var started struct {
		Thread struct {
			ID string `json:"id"`
		} `json:"thread"`
	}
	if err := srv.conn.Call(ctx, "thread/start", map[string]any{
		"cwd": work, "model": cx.model, "approvalPolicy": "never", "sandbox": "read-only",
	}, &started); err != nil {
		return cx, fmt.Sprintf("thread/start: %v%s", err, srv.stderrTail())
	}
	if err := srv.conn.Call(ctx, "turn/start", map[string]any{
		"threadId": started.Thread.ID,
		"input":    []any{map[string]any{"type": "text", "text": "Reply with the single word: ok"}},
	}, nil); err != nil {
		return cx, fmt.Sprintf("turn/start: %v%s", err, srv.stderrTail())
	}
	turn, err := srv.turnCompleted(ctx, started.Thread.ID)
	calls, _, use := countModelCalls(home)
	cxMu.Lock()
	cxCalls += max(calls, 1)
	cxUse.add(use)
	cxTests = append(cxTests, fmt.Sprintf("probe: %d", max(calls, 1)))
	cxMu.Unlock()
	if err != nil {
		return cx, fmt.Sprintf("the probe's prompt got no answer: %v%s", err, srv.stderrTail())
	}
	if turn.Status != "completed" {
		return cx, fmt.Sprintf("the probe's prompt ended %s: %s", turn.Status, turn.Error)
	}
	if renewed(home, cx.authData) {
		cxMu.Lock()
		cxRenewed = append(cxRenewed, "the probe")
		cxMu.Unlock()
	}
	return cx, ""
}

func orUnknown(s string) string {
	if s == "" {
		return "?"
	}
	return s
}

// cxCredential is the auth.json each test copies: $KOECODE_CODEX_AUTH or
// ~/.codex/auth.json, or, with KOECODE_CODEX_AUTH=env or no file, one
// written with $OPENAI_API_KEY (or $CODEX_API_KEY). The file is only read.
func cxCredential() (from string, data []byte, err error) {
	p := os.Getenv("KOECODE_CODEX_AUTH")
	if p == "" {
		home, _ := os.UserHomeDir()
		p = filepath.Join(home, ".codex", "auth.json")
		if _, err := os.Stat(p); err != nil && envKey() != "" {
			p = "env"
		}
	}
	if p == "env" {
		name := envKey()
		if name == "" {
			return "", nil, errors.New("KOECODE_CODEX_AUTH=env and neither OPENAI_API_KEY nor CODEX_API_KEY is set")
		}
		data, _ := json.Marshal(map[string]any{"auth_mode": "apikey", "OPENAI_API_KEY": os.Getenv(name)})
		return "$" + name, data, nil
	}
	data, err = os.ReadFile(p)
	if err != nil {
		return "", nil, fmt.Errorf("no Codex credential: %v (log in with `codex login`, set KOECODE_CODEX_AUTH, or OPENAI_API_KEY)", err)
	}
	if !json.Valid(data) {
		return "", nil, fmt.Errorf("%s is not JSON", p)
	}
	return p, data, nil
}

// envKey is the variable that holds an API key, "" for none.
func envKey() string {
	for _, k := range []string{"OPENAI_API_KEY", "CODEX_API_KEY"} {
		if os.Getenv(k) != "" {
			return k
		}
	}
	return ""
}

// secretsOf is every string of a credential long enough to be a key or a
// token (none of it is logged).
func secretsOf(data []byte) []string {
	var v any
	if json.Unmarshal(data, &v) != nil {
		return nil
	}
	var out []string
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case string:
			if len(x) >= 20 && !strings.ContainsAny(x, " \n") {
				out = append(out, x)
			}
		}
	}
	walk(v)
	return out
}

// renewed tells whether the copy of the credential in home differs from
// the one copied (Codex refreshed its tokens).
func renewed(home string, original []byte) bool {
	b, err := os.ReadFile(filepath.Join(home, "auth.json"))
	return err == nil && !bytes.Equal(b, original)
}

// config is the config.toml of each CODEX_HOME: the run's model (for
// subagents too) and the lowest reasoning effort. The engine's threads set
// their own approval policy and sandbox, which win over it.
func (cx cxReal) config() string {
	s := fmt.Sprintf("model = %q\n", cx.model)
	if cx.effort != "" {
		s += fmt.Sprintf("model_reasoning_effort = %q\n", cx.effort)
	}
	return s
}

type cxModel struct {
	ID                        string `json:"id"`
	Model                     string `json:"model"`
	SupportedReasoningEfforts []struct {
		ReasoningEffort string `json:"reasoningEffort"`
	} `json:"supportedReasoningEfforts"`
}

// listModels is every page of model/list.
func listModels(ctx context.Context, conn *jsonrpc.Conn) ([]cxModel, error) {
	var all []cxModel
	cursor := ""
	for range 20 {
		params := map[string]any{}
		if cursor != "" {
			params["cursor"] = cursor
		}
		var page struct {
			Data       []cxModel `json:"data"`
			NextCursor *string   `json:"nextCursor"`
		}
		if err := conn.Call(ctx, "model/list", params, &page); err != nil {
			return nil, err
		}
		all = append(all, page.Data...)
		if page.NextCursor == nil || *page.NextCursor == "" {
			break
		}
		cursor = *page.NextCursor
	}
	return all, nil
}

// lowestEffort is the lowest reasoning effort the model supports, "" when
// it lists none (Codex's default then).
func lowestEffort(m cxModel) string {
	best := -1
	for _, e := range m.SupportedReasoningEfforts {
		if i := slices.Index(cxEfforts, e.ReasoningEffort); i >= 0 && (best < 0 || i < best) {
			best = i
		}
	}
	if best < 0 {
		return ""
	}
	return cxEfforts[best]
}

// probeServer is the probe's own `codex app-server` over stdio.
type probeServer struct {
	cmd    *exec.Cmd
	conn   *jsonrpc.Conn
	stderr *buffer
	notes  chan probeNote
}

type probeNote struct {
	method string
	params json.RawMessage
}

func (s *probeServer) Notification(_ context.Context, method string, params json.RawMessage) {
	select {
	case s.notes <- probeNote{method, params}:
	default:
	}
}

// Request turns down what the server asks: the probe's thread can ask
// for nothing.
func (s *probeServer) Request(_ context.Context, req *jsonrpc.Request) {
	_ = req.Fail(jsonrpc.CodeMethodNotFound, "the probe answers no request")
}

func startProbeServer(ctx context.Context, bin, home, work string) (*probeServer, error) {
	s := &probeServer{stderr: &buffer{}, notes: make(chan probeNote, 4096)}
	s.cmd = exec.Command(bin, "app-server")
	s.cmd.Dir = work
	s.cmd.Env = append(os.Environ(), "CODEX_HOME="+home)
	s.cmd.Stderr = s.stderr
	stdin, err := s.cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := s.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := s.cmd.Start(); err != nil {
		return nil, fmt.Errorf("%s app-server: %v", bin, err)
	}
	s.conn = jsonrpc.New(bufio.NewReader(stdout), stdin, jsonrpc.Options{Handler: s})
	if err := s.conn.Call(ctx, "initialize", map[string]any{
		"clientInfo":   map[string]any{"name": "koecode-e2e", "title": "KoeCode e2e", "version": "0"},
		"capabilities": map[string]any{"experimentalApi": false},
	}, nil); err != nil {
		s.close()
		return nil, fmt.Errorf("initialize: %v%s", err, s.stderrTail())
	}
	if err := s.conn.Notify("initialized", nil); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *probeServer) stderrTail() string {
	if t := strings.TrimSpace(s.stderr.String()); t != "" {
		return "; stderr: " + lastLine(t)
	}
	return ""
}

type probeTurn struct {
	Status string
	Error  string
}

// turnCompleted waits for the thread's turn/completed.
func (s *probeServer) turnCompleted(ctx context.Context, thread string) (probeTurn, error) {
	for {
		select {
		case <-ctx.Done():
			return probeTurn{}, ctx.Err()
		case <-s.conn.Done():
			return probeTurn{}, errors.New("the server ended")
		case n := <-s.notes:
			if n.method != "turn/completed" {
				continue
			}
			var p struct {
				ThreadID string `json:"threadId"`
				Turn     struct {
					Status string `json:"status"`
					Error  *struct {
						Message string `json:"message"`
					} `json:"error"`
				} `json:"turn"`
			}
			if json.Unmarshal(n.params, &p) != nil || p.ThreadID != thread {
				continue
			}
			t := probeTurn{Status: p.Turn.Status}
			if p.Turn.Error != nil {
				t.Error = p.Turn.Error.Message
			}
			return t, nil
		}
	}
}

func (s *probeServer) close() {
	_ = s.cmd.Process.Kill()
	_ = s.cmd.Wait()
}

// tokenUse is the tokens of some model calls, as Codex records them
// (TokenUsage: output includes the reasoning tokens).
type tokenUse struct {
	Input     int `json:"input_tokens"`
	Cached    int `json:"cached_input_tokens"`
	Output    int `json:"output_tokens"`
	Reasoning int `json:"reasoning_output_tokens"`
}

func (u *tokenUse) add(o tokenUse) {
	u.Input += o.Input
	u.Cached += o.Cached
	u.Output += o.Output
	u.Reasoning += o.Reasoning
}

// cost is u's price at cxDefaultModelPrice: the cached input at its own price,
// the rest of the input and the output (reasoning included) at theirs.
func (u tokenUse) cost() float64 {
	p := cxDefaultModelPrice
	return (float64(u.Input-u.Cached)*p.input + float64(u.Cached)*p.cached + float64(u.Output)*p.output) / 1e6
}

func (u tokenUse) String() string {
	return fmt.Sprintf("input %d (cached %d), output %d (reasoning %d)", u.Input, u.Cached, u.Output, u.Reasoning)
}

// countModelCalls counts the model calls Codex recorded in home's
// rollouts (sessions/**/rollout-*.jsonl): one token_count event with usage
// per answer, plus one per interrupted turn (turn_aborted: the request cut
// off gives no usage), as the recorder counts them. turns is the number of
// turns started (task_started), for the log; use adds up the last_token_usage
// of every answer (an interrupted request's tokens are not recorded).
func countModelCalls(home string) (calls, turns int, use tokenUse) {
	_ = filepath.WalkDir(filepath.Join(home, "sessions"), func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(d.Name(), ".jsonl") {
			return nil
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 1<<20), 64<<20)
		for sc.Scan() {
			var line struct {
				Type    string `json:"type"`
				Payload struct {
					Type string          `json:"type"`
					Info json.RawMessage `json:"info"`
				} `json:"payload"`
			}
			if json.Unmarshal(sc.Bytes(), &line) != nil || line.Type != "event_msg" {
				continue
			}
			switch line.Payload.Type {
			case "token_count":
				if len(line.Payload.Info) > 0 && string(line.Payload.Info) != "null" {
					calls++
					var info struct {
						Last tokenUse `json:"last_token_usage"`
					}
					if json.Unmarshal(line.Payload.Info, &info) == nil {
						use.add(info.Last)
					}
				}
			case "turn_aborted":
				calls++
			case "task_started":
				turns++
			}
		}
		return nil
	})
	return calls, turns, use
}

// newHome makes a test's CODEX_HOME (outside t.TempDir: Codex's
// background work may still write in it when the test ends): the copy of
// the credential (0600) and config.toml. When the test ends, after its
// engine, the model calls are counted and the copy compared.
func (cx cxReal) newHome(t *testing.T) string {
	t.Helper()
	root, err := os.MkdirTemp("", "koecode-cx-")
	if err != nil {
		t.Fatal(err)
	}
	home := filepath.Join(root, "codex-home")
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "auth.json"), cx.authData, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(cx.config()), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		calls, turns, use := countModelCalls(home)
		cxMu.Lock()
		cxCalls += calls
		cxUse.add(use)
		total := cxCalls
		cxTests = append(cxTests, fmt.Sprintf("%s: %d", t.Name(), calls))
		if renewed(home, cx.authData) {
			cxRenewed = append(cxRenewed, t.Name())
		}
		cxMu.Unlock()
		t.Logf("MODEL CALLS %s: %d in %d turns (%d in the run, at most %d), tokens %s", t.Name(), calls, turns, total, cxMaxModelCalls, use)
		_ = os.RemoveAll(root)
	})
	return home
}

// cxEngine is `koecode serve` whose Codex provider runs the real CLI.
type cxEngine struct {
	*engine
	cx        cxReal
	codexHome string // the CODEX_HOME of its servers
}

// startCodexEngine is `koecode serve` whose Codex provider runs the real
// CLI with the test's own CODEX_HOME: the CLI is first in the PATH of the
// engine and of the login shell its servers start in.
func startCodexEngine(t *testing.T, cx cxReal) *cxEngine {
	t.Helper()
	home := cx.newHome(t)
	e := newEngine(t, script.Script{})
	e.listen = "127.0.0.1:0" // some tests pair a device over TCP
	cxDir := filepath.Join(filepath.Dir(e.home), "codex-bin")
	if err := os.MkdirAll(cxDir, 0o700); err != nil {
		t.Fatal(err)
	}
	target, err := filepath.EvalSymlinks(cx.bin)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(cxDir, "codex")); err != nil {
		t.Fatal(err)
	}
	profile := fmt.Sprintf("PATH=%s:%s:\"$PATH\"\nexport PATH\n", shellQuote(cxDir), shellQuote(binDir))
	if err := os.WriteFile(filepath.Join(e.home, ".profile"), []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	e.extraEnv = []string{
		"CODEX_HOME=" + home,
		"PATH=" + cxDir + string(os.PathListSeparator) + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
	}
	gitIn(t, e, e.cwd, "init", "-q", "-b", "main")
	e.start(t)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("engine log:\n%s", e.logs())
		}
	})
	t.Logf("Codex %s (%s), model %s, effort %s, account %s, %s; credential from %s",
		cx.version, cx.bin, cx.model, orUnknown(cx.effort), cx.account, cx.cost, cx.auth)
	return &cxEngine{engine: e, cx: cx, codexHome: home}
}

// newCodexSession creates the project (once) and a real Codex session in
// mode, and waits until it is ready.
func (e *cxEngine) newCodexSession(t *testing.T, name, mode string) koewire.Session {
	t.Helper()
	if projects := clientJSON[[]koewire.Project](t, e.engine, "projects"); len(projects) == 0 {
		clientJSON[koewire.Project](t, e.engine, "project", "create", "Proyecto", e.cwd)
	}
	s := clientJSON[koewire.Session](t, e.engine, "session", "create", "Proyecto", "--name", name,
		"--provider", "codex", "--model", e.cx.model, "--permission-mode", mode)
	if s.Provider == nil || *s.Provider != koewire.AgentProviderCodex {
		t.Fatalf("session created with provider %v", s.Provider)
	}
	e.waitState(t, s.ID, "ready")
	return s
}

// cxTurn is what a turn left in the session, read from its state.
type cxTurn struct {
	// Reply is the assistant text after the prompt.
	Reply string
	// Tools are the tools after the prompt.
	Tools []koewire.ChatTool
	// Asked are the permissions the session waited for.
	Asked []koewire.PendingPermission
}

// turn sends a prompt (`send` without --wait) and follows the session's
// state until the turn ends (the state, not a given message, which a real
// agent may not send): it ends when the session is idle again and the
// history has the prompt. Each permission the session waits for goes to
// onPermission, which answers it; nil allows it.
func (e *cxEngine) turn(t *testing.T, id, text string, onPermission func(koewire.PendingPermission)) cxTurn {
	t.Helper()
	if code, out, errOut := e.client(t, "send", id, text); code != 0 {
		t.Fatalf("send: %d\n%s%s", code, out, errOut)
	}
	var got cxTurn
	busy := false
	deadline := time.Now().Add(agentTurnTimeout)
	for {
		if time.Now().After(deadline) {
			t.Fatalf("the turn did not end in %v: %+v\n%s", agentTurnTimeout, e.show(t, id), e.logs())
		}
		x := e.show(t, id)
		switch {
		case x.PendingPermission != nil:
			busy = true
			pp := *x.PendingPermission
			got.Asked = append(got.Asked, pp)
			t.Logf("permission: tool %q, %q", pp.Tool, pp.Message.Text)
			if onPermission != nil {
				onPermission(pp)
			} else if code, out, errOut := e.client(t, "permission", id, "allow"); code != 0 {
				t.Fatalf("permission allow: %d\n%s%s", code, out, errOut)
			}
			// Until the answer is in the session's state (a permission with
			// the same tool and text right after it is taken as this one
			// after 10 s).
			same := func(y koewire.Session) bool {
				q := y.PendingPermission
				return q != nil && q.Tool == pp.Tool && q.Message.Text == pp.Message.Text && ptrEq(q.ToolUseID, pp.ToolUseID)
			}
			for until := time.Now().Add(10 * time.Second); time.Now().Before(until) && same(e.show(t, id)); {
				time.Sleep(200 * time.Millisecond)
			}
			continue
		case x.Activity != koewire.SessionActivityIdle:
			busy = true
		default:
			items := e.history(t, id)
			i := slices.IndexFunc(items, func(it koewire.ChatItem) bool { return it.User != nil && it.User.Text == text })
			if i >= 0 && (busy || hasAssistantText(items[i+1:])) {
				for _, it := range items[i+1:] {
					switch {
					case it.Assistant != nil:
						got.Reply += it.Assistant.Text
					case it.Tool != nil:
						got.Tools = append(got.Tools, *it.Tool)
					}
				}
				t.Logf("turn: tools %v, %d permissions, reply %q", toolNames(got.Tools), len(got.Asked), got.Reply)
				return got
			}
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func ptrEq(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// cxServers are the `codex app-server` processes below pid (the CLI
// itself, not the shells that start it).
func cxServers(t *testing.T, pid int) []int {
	t.Helper()
	var pids []int
	for _, p := range descendants(t, pid) {
		f := strings.Fields(command(p))
		if len(f) > 1 && filepath.Base(f[0]) == "codex" && f[1] == "app-server" {
			pids = append(pids, p)
		}
	}
	return pids
}

// koecodeMCPs are the `koecode mcp` processes below pid.
func koecodeMCPs(t *testing.T, pid int) []int {
	t.Helper()
	var pids []int
	for _, p := range descendants(t, pid) {
		if f := strings.Fields(command(p)); len(f) > 1 && filepath.Base(f[0]) == "koecode" && f[1] == "mcp" {
			pids = append(pids, p)
		}
	}
	return pids
}

// cxWriteFilePrompt asks for one file and nothing else, so the turn asks
// one permission (a file change, or a command if Codex writes it with
// one).
func cxWriteFilePrompt(name, content string) string {
	return fmt.Sprintf("Create a file named %s in the current folder whose only content is the line: %s\n"+
		"Write it with one apply_patch and nothing else: do not run any command and do not read anything. "+
		"When it is written, reply with one short sentence.", name, content)
}

// succeeded tells whether a tool of one of names finished well.
func succeeded(tools []koewire.ChatTool, names ...string) bool {
	return slices.ContainsFunc(tools, func(tl koewire.ChatTool) bool {
		return tl.State == koewire.ChatToolStateSucceeded && (len(names) == 0 || slices.Contains(names, tl.Name))
	})
}

// TestE2ECodexEditPermission: in default mode a write asks a permission (a
// file change or a command, as Codex asks it); the client allows it, the
// file exists, the chat has the reply and the finished tool, and the session
// is idle again.
func TestE2ECodexEditPermission(t *testing.T) {
	cx := realCodex(t, 2)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "permiso", "default")

	const file, content = "hola.txt", "hola desde codex"
	got := e.turn(t, s.ID, cxWriteFilePrompt(file, content), func(pp koewire.PendingPermission) {
		if pp.Question != nil {
			t.Fatalf("a question instead of a permission: %+v", pp)
		}
		if _, err := os.Stat(filepath.Join(e.cwd, file)); err == nil {
			t.Fatalf("%s written before the permission was answered", file)
		}
		if code, out, errOut := e.client(t, "permission", s.ID, "allow"); code != 0 || !strings.Contains(out, "Permission granted.") {
			t.Fatalf("permission allow: %d\n%s%s", code, out, errOut)
		}
	})
	if len(got.Asked) == 0 {
		t.Error("the session never waited for a permission")
	}
	for _, pp := range got.Asked {
		if pp.Tool != codex.ToolFileChange && pp.Tool != codex.ToolCommand {
			t.Errorf("a permission for %q, want a file change or a command", pp.Tool)
		}
	}
	checkFile(t, e.engine, file, content)
	if strings.TrimSpace(got.Reply) == "" {
		t.Error("the chat has no reply text after the prompt")
	}
	if !succeeded(got.Tools, codex.ToolFileChange, codex.ToolCommand) {
		t.Errorf("the chat has no finished file change or command: %v", toolNames(got.Tools))
	}
	e.waitState(t, s.ID, "ready")
	if x := e.show(t, s.ID); x.PendingPermission != nil {
		t.Errorf("a permission is still pending: %+v", x.PendingPermission)
	}
}

// TestE2ECodexBypassPermissions: in bypassPermissions the same write asks
// nothing.
func TestE2ECodexBypassPermissions(t *testing.T) {
	cx := realCodex(t, 2)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "bypass", "bypassPermissions")

	const file, content = "libre.txt", "sin permiso"
	got := e.turn(t, s.ID, cxWriteFilePrompt(file, content), func(pp koewire.PendingPermission) {
		t.Errorf("bypassPermissions asked a permission: %+v", pp)
		e.client(t, "permission", s.ID, "allow")
	})
	if len(got.Asked) != 0 {
		t.Errorf("%d permissions asked, want none", len(got.Asked))
	}
	checkFile(t, e.engine, file, content)
	e.waitState(t, s.ID, "ready")
}

// TestE2ECodexLongPrompt: a prompt of more than 2 KB with line breaks
// reaches the agent whole: the history has it byte for byte.
func TestE2ECodexLongPrompt(t *testing.T) {
	cx := realCodex(t, 1)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "largo", "default")

	prompt := longPrompt()
	if len(prompt) <= 2048 || !strings.Contains(prompt, "\n") {
		t.Fatalf("the prompt has %d bytes", len(prompt))
	}
	// turn finds the prompt in the history byte for byte, or times out.
	got := e.turn(t, s.ID, prompt, nil)
	t.Logf("%d bytes sent; reply %q", len(prompt), got.Reply)
	items := e.history(t, s.ID)
	i := slices.IndexFunc(items, func(it koewire.ChatItem) bool { return it.User != nil })
	if i < 0 {
		t.Fatalf("no user item in the history: %+v", items)
	}
	if text := items[i].User.Text; text != prompt {
		t.Errorf("the history has the prompt with %d bytes, sent %d:\n%q", len(text), len(prompt), text)
	}
	if strings.TrimSpace(got.Reply) == "" {
		t.Errorf("the chat has no reply: %+v", items)
	}
	e.waitState(t, s.ID, "ready")
}

// TestE2ECodexKoeCodeMCP: the agent calls the `koecode` MCP server's tools
// and the engine answers them as that session: the task created goes to the
// session's project and list_tasks, the session's own view, lists it. The
// engine knows the `koecode mcp` by its ancestry: it is a child of the
// session's app-server.
func TestE2ECodexKoeCodeMCP(t *testing.T) {
	cx := realCodex(t, 3)
	e := startCodexEngine(t, cx)
	s := e.newCodexSession(t, "mcp", "default")
	project := clientJSON[[]koewire.Project](t, e.engine, "projects")[0]

	title := fmt.Sprintf("Tarea e2e %d", time.Now().UnixNano()%100000)
	prompt := fmt.Sprintf("Use the koecode MCP tools: first call create_task with the title %q, "+
		"then call list_tasks and reply with the titles it lists. Do not do anything else.", title)
	got := e.turn(t, s.ID, prompt, nil)
	for _, name := range []string{"mcp__koecode__create_task", "mcp__koecode__list_tasks"} {
		if !succeeded(got.Tools, name) {
			t.Errorf("the chat has no finished %s: %v", name, toolNames(got.Tools))
		}
	}
	if len(got.Asked) != 0 {
		t.Errorf("the engine's own MCP tools asked %d permissions: %+v", len(got.Asked), got.Asked)
	}
	if !strings.Contains(got.Reply, title) {
		t.Errorf("the reply does not list %q (list_tasks as the session): %q", title, got.Reply)
	}
	tasks := e.projectTasks(t, project.ID)
	if !slices.ContainsFunc(tasks, func(tk koewire.Task) bool { return tk.Title == title }) {
		t.Errorf("project %s has no task %q: %+v", project.ID, title, tasks)
	}
	servers := cxServers(t, e.cmd.Process.Pid)
	if len(servers) != 1 {
		t.Fatalf("codex app-server processes under the engine: %v", servers)
	}
	if mcps := koecodeMCPs(t, servers[0]); len(mcps) == 0 {
		t.Errorf("no koecode mcp below the session's app-server (pid %d); below the engine: %v", servers[0], koecodeMCPs(t, e.cmd.Process.Pid))
	} else {
		t.Logf("koecode mcp %v below the app-server %d", mcps, servers[0])
	}
	e.waitState(t, s.ID, "ready")
}
