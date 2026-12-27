// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build codex_real

package codex

// autoMode (Codex's Auto preset with its auto-review reviewer, «Approve
// for me») against the real `codex app-server` and the
// scripted model:
//
//	go test -tags codex_real -run RealAuto -v ./internal/provider/codex/
//
// Without `codex` the tests are skipped (and the task's report gives them
// as pending).
//
// Measured with 0.167.2 on macOS (TestRealAutoNetwork):
//   - The workspace-write sandbox (Seatbelt) blocks every connection of a
//     command, to 127.0.0.1 too: `curl` to the test's server on 127.0.0.1
//     fails at once with exit 7 ("Couldn't connect to server"), to an
//     external name with exit 6 ("Could not resolve host"). Codex asks
//     nothing for it: the command fails and the model reads the error.
//   - To reach the network the model must run the command again asking to
//     leave the sandbox (require_escalated). In Auto that escalation goes
//     to Codex's own reviewer (approvalsReviewer auto_review, its
//     "guardian": one more call to the session's model with an
//     allow/deny JSON schema), not to the session: no card, no request to
//     the engine. Allowed, the command runs outside the sandbox and reaches
//     127.0.0.1; denied, the model gets "rejected due to unacceptable
//     risk" with the reviewer's reason. The user sees the failed command
//     (and its retry, allowed or rejected) in the chat, never a card.
//   - So in autoMode Codex's reviewer decides; an approval that does
//     reach the session is a card, as in every mode.
//
// Measured again with 0.171.0 on macOS: the escalation to the outside
// reaches no card either (the scripted reviewer denies it, "It leaves this
// machine."), and the app-server sends item/autoApprovalReview/completed
// with status denied, the rationale and the command's item as
// targetItemId: the session gets one denied commandExecution with the
// rationale as its reason (review.go). TestRealAutoNetwork fails when that
// structured rejection stops coming.

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/realtests"
)

// An Auto turn that writes index.html in the project and then runs `ls`
// and `cat index.html` asks nothing: the writes stay in the sandbox's
// writable root and the reads are Codex's known-safe commands.
func TestRealAutoWritesAndReads(t *testing.T) {
	r := openReal(t, provider.PermissionModeAuto, realOpts{})
	from := r.Mark()
	r.Turn("[index] Write index.html.")
	r.Turn("[run ls]")
	r.Turn("[run cat index.html]")
	if asked := r.Since(from, provider.EvPermissionRequested); len(asked) != 0 {
		t.Errorf("Auto asked %d permissions: %+v", len(asked), asked[0])
	}
	if !r.Exists("index.html") {
		t.Fatalf("index.html not written: %s", r.Kinds())
	}
	var outputs []string
	for _, ev := range r.Since(from, provider.EvToolFinished) {
		if !ev.Success {
			t.Errorf("%s failed: %s", ev.Tool, ev.Output)
		}
		var out string
		_ = json.Unmarshal(ev.Output, &out)
		outputs = append(outputs, out)
	}
	all := strings.Join(outputs, "\n")
	if !strings.Contains(all, "index.html") || !strings.Contains(all, "<h1>KoeCode</h1>") {
		t.Errorf("ls and cat outputs: %q", outputs)
	}
}

// codexVersion is `codex --version` of the binary the tests run.
func codexVersion(t *testing.T) string {
	bin, err := testutil.CodexBinary()
	if err != nil {
		t.Skipf("no Codex: %v", err)
	}
	out, err := exec.Command(bin, "--version").Output()
	if err != nil {
		return "unknown: " + err.Error()
	}
	return strings.TrimSpace(string(out))
}

// The network of a command in Auto: `curl` to an HTTP server of the test
// on 127.0.0.1 and to an external address, inside the sandbox and asking
// to leave it (require_escalated). Logged as MEASURED lines: whether the
// request arrived, what Codex answered the model (the command's output and
// exit code) and which approvals reached the session. The engine's rules
// are checked too: an escalation to this machine is accepted with no card
// (marked automatic), one to the outside is a card (answered no here, so
// the test does not reach the internet through it).
func TestRealAutoNetwork(t *testing.T) {
	realtests.Start(t)
	version := codexVersion(t)
	var hits atomic.Int32
	local := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		_, _ = fmt.Fprint(w, "koecode-local-ok")
	}))
	t.Cleanup(local.Close)
	const external = "https://example.com/"
	for _, c := range []struct {
		name, prompt string
		local        bool
		escalated    bool
	}{
		{"sandbox localhost", "[run curl -sS -m 5 " + local.URL + "/]", true, false},
		{"sandbox external", "[run curl -sS -m 5 -o /dev/null -w %{http_code} " + external + "]", false, false},
		{"escalated localhost", "[escalated curl -sS -m 5 " + local.URL + "/]", true, true},
		{"escalated external", "[escalated curl -sS -m 5 -o /dev/null -w %{http_code} " + external + "]", false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := openReal(t, provider.PermissionModeAuto, realOpts{})
			before := hits.Load()
			from := r.Mark()
			r.Prompt(c.prompt)
			var asked []provider.Event
			r.NextOf(func(ev provider.Event) bool {
				if ev.Kind == provider.EvPermissionRequested {
					asked = append(asked, ev)
					t.Logf("MEASURED %s: card %s %q", c.name, ev.Tool, ev.Permission.Text)
					r.Answer(ev, false, false)
				}
				return ev.Kind == provider.EvProcessingFinished
			})
			reached := hits.Load() > before
			// The reviewer's rejection, from the app-server's structured
			// fields only (item/autoApprovalReview/completed, a declined
			// item): a denied tool item, with the rationale.
			denials := r.Since(from, provider.EvPermissionDenied)
			for _, ev := range denials {
				t.Logf("MEASURED %s: denied %s %q (item %q, no-item id %q) reason %q", c.name, ev.Tool, ev.Input, ev.ToolUseID, ev.ToolCallID, ev.Reason)
			}
			var approvals []string
			for _, ev := range r.Since(from, provider.EvToolStarted) {
				approvals = append(approvals, string(ev.Approval))
			}
			success := false
			for _, ev := range r.Since(from, provider.EvToolFinished) {
				success = success || ev.Success
				t.Logf("MEASURED %s: tool %s success %v output %q", c.name, ev.Tool, ev.Success, ev.Output)
			}
			for _, l := range r.model.Log() {
				if strings.Contains(l, "function_call_output") {
					t.Logf("MEASURED %s: model got %s", c.name, l)
				}
			}
			t.Logf("MEASURED %s (%s, %s): local server reached %v, command succeeded %v, cards %d, denials %d, approval marks %q, model calls %d, events %s",
				c.name, version, runtime.GOOS, reached, success, len(asked), len(denials), approvals, r.model.Calls(), r.Kinds())
			switch {
			case c.escalated && c.local && len(asked) != 0:
				t.Errorf("an escalation to 127.0.0.1 asked: %+v", asked[0])
			case c.escalated && !c.local && len(asked) == 0 && success:
				t.Errorf("an escalation to the outside ran with no card")
			case c.escalated && !c.local && len(asked) == 0 && (len(denials) != 1 || denials[0].Reason != "It leaves this machine." || denials[0].ToolUseID == ""):
				// The reviewer rejected it: its structured rejection
				// (item/autoApprovalReview/completed, [UNSTABLE] in Codex's
				// schema) must reach the session as one denied item with
				// the rationale. Failing here means Codex changed it.
				t.Errorf("the reviewer's rejection reached the session as %+v, want one denied item with its rationale", denials)
			case !c.escalated && len(denials) != 0:
				t.Errorf("a sandboxed failure became a denial: %+v", denials)
			}
		})
	}
}
