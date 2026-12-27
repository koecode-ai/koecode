// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
)

// The subscription's usage of the account Claude Code is signed in with,
// asked of the CLI itself. The engine never reads the CLI's token nor
// calls the vendor's endpoint: the CLI reads the figures with its own
// credentials. No prompt is sent either way, so no model is called and no
// token is spent.
//
// First through its SDK control protocol: `claude -p --input-format
// stream-json` with the control request get_usage and skip_behaviors. It
// answers rate_limits.limits[], the rows /usage shows, and skip_behaviors
// leaves out /usage's scan of the local transcripts («what's
// contributing»): under a second and half a second of CPU. This request is
// not in Claude Code's public documentation: the CLI's schema describes
// skip_behaviors as internal («for callers that need only the plan rate
// limits, such as a usage meter») and the Agent SDK's method for it is
// usage_EXPERIMENTAL_MAY_CHANGE_DO_NOT_RELY_ON_THIS_API_YET. It may change
// or go away in any release.
//
// When it fails (an error answer, no answer), the query falls back to
// `claude -p /usage --output-format stream-json`, whose structured report
// (usage_report, SDKUsageReport) the Agent SDK documents, as experimental.
// It always scans the transcripts in print mode, with no setting to skip
// it: 15 s and 10 s of CPU on a machine with a long history. Both measured
// with Claude Code 2.1.330 (testdata/usage/).

// DefaultUsageQueryTimeout bounds each of the two ways of asking.
const DefaultUsageQueryTimeout = 60 * time.Second

// MinUsageCommandVersion is the first version whose /usage the engine has
// measured in print mode. An older CLI could take «/usage» for a prompt
// and spend tokens on it, so it is not given it.
var MinUsageCommandVersion = agentkit.Version("2.1.330")

// usageRequestID is the request id of get_usage.
const usageRequestID = "koecode-usage"

// ErrNoUsage: the CLI answered with no usage figures: no subscription (an
// API key, a cloud provider), no one signed in, or the CLI could not fetch
// them this time.
var ErrNoUsage = errors.New("claude reported no subscription usage")

// ErrUsageCommandUnsupported: get_usage failed and the CLI is older than
// MinUsageCommandVersion, so /usage is not asked either.
var ErrUsageCommandUnsupported = errors.New("claude is too old for /usage")

// UsageQueryOptions configure QueryUsage.
type UsageQueryOptions struct {
	// Executable is the CLI; empty is DefaultExecutable, found by the
	// login shell. Tests point it at a fake.
	Executable string
	// Shell is the login shell; empty is the user's.
	Shell string
	// Env is added to the CLI's environment (CLAUDE_CONFIG_DIR picks the
	// account's configuration).
	Env []string
	// Timeout bounds each way of asking; DefaultUsageQueryTimeout when
	// zero.
	Timeout time.Duration
	// Fallback, when set, hears why get_usage failed before /usage is
	// asked.
	Fallback func(err error)
}

// QueryUsage asks the CLI for the usage of the account it is signed in
// with: the report has Source SourceUsageQuery and no Account (the caller
// reads it before and after, AccountFile). It asks get_usage, and /usage
// when that fails; an answer with no figures (ErrNoUsage) is final, since
// /usage reads the same ones. Each runs at a low priority (nice), in an
// empty folder of its own, with no MCP server, no hook and no session
// saved.
func QueryUsage(ctx context.Context, opts UsageQueryOptions) (provider.SubscriptionReport, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = DefaultUsageQueryTimeout
	}
	dir, err := os.MkdirTemp("", "koecode-usage-")
	if err != nil {
		return provider.SubscriptionReport{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	r, err := queryGetUsage(ctx, opts, dir)
	if err == nil || errors.Is(err, ErrNoUsage) || ctx.Err() != nil {
		return r, err
	}
	if opts.Fallback != nil {
		opts.Fallback(err)
	}
	r, cmdErr := queryUsageCommand(ctx, opts, dir)
	if cmdErr != nil {
		return provider.SubscriptionReport{}, fmt.Errorf("%w (get_usage: %v)", cmdErr, err)
	}
	return r, nil
}

// lightArgs keep a query light: no session saved, no MCP server, no hook
// (the engine's hook server routes events by session). Never --bare,
// which does not read the login.
var lightArgs = []string{
	"--verbose",
	"--no-session-persistence",
	"--strict-mcp-config",
	"--settings", `{"disableAllHooks":true}`,
}

// cliCmd is the CLI with args through the login shell in dir; it starts
// in a tree of its own at a low priority (queryTree).
func cliCmd(opts UsageQueryOptions, dir string, args []string) (*exec.Cmd, error) {
	cmd, err := cliCommand(opts.Shell, cliArgv(opts.Shell, opts.Executable, args), term.AfterProfile{}, dir, opts.Env).Cmd()
	if err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	return cmd, nil
}

// queryTree is how a query's CLI starts: a tree of its own with no
// terminal, below the engine's priority (nobody waits for it).
var queryTree = platform.TreeSpec{LowPriority: true}

// queryGetUsage sends get_usage with skip_behaviors and stops the CLI as
// soon as it answers.
func queryGetUsage(ctx context.Context, opts UsageQueryOptions, dir string) (provider.SubscriptionReport, error) {
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	args := append([]string{"-p", "--input-format", "stream-json", "--output-format", "stream-json"}, lightArgs...)
	cmd, err := cliCmd(opts, dir, args)
	if err != nil {
		return provider.SubscriptionReport{}, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return provider.SubscriptionReport{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return provider.SubscriptionReport{}, err
	}
	// Its own tree, with no terminal: the login shell can never prompt,
	// and the whole group dies with it.
	tree, err := platform.StartTree(cmd, queryTree, nil)
	if err != nil {
		return provider.SubscriptionReport{}, fmt.Errorf("start claude: %w", err)
	}
	// A stuck CLI is killed, which ends the read below with EOF.
	stop := context.AfterFunc(ctx, tree.Kill)
	defer func() {
		stop()
		_ = stdin.Close()
		tree.Kill()
		_ = cmd.Wait()
	}()

	req := `{"type":"control_request","request_id":"` + usageRequestID + `","request":{"subtype":"get_usage","skip_behaviors":true}}` + "\n"
	if _, err := io.WriteString(stdin, req); err != nil {
		return provider.SubscriptionReport{}, fmt.Errorf("write get_usage: %w", err)
	}
	in := bufio.NewScanner(stdout)
	in.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for in.Scan() {
		if r, answered, err := parseUsageResponse(in.Bytes()); answered {
			return r, err
		}
	}
	if ctx.Err() != nil {
		return provider.SubscriptionReport{}, fmt.Errorf("no get_usage answer: %w", ctx.Err())
	}
	if err := in.Err(); err != nil {
		return provider.SubscriptionReport{}, err
	}
	return provider.SubscriptionReport{}, errors.New("claude ended without answering get_usage")
}

// queryUsageCommand runs /usage in print mode, once the CLI said it is a
// version whose /usage was measured.
func queryUsageCommand(ctx context.Context, opts UsageQueryOptions, dir string) (provider.SubscriptionReport, error) {
	ctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()
	out, err := runCLI(ctx, opts, dir, []string{"--version"})
	if err != nil {
		return provider.SubscriptionReport{}, fmt.Errorf("claude --version: %w", err)
	}
	if v, ok := parseCLIVersion(out); !ok || !v.AtLeast(MinUsageCommandVersion) {
		return provider.SubscriptionReport{}, ErrUsageCommandUnsupported
	}
	out, err = runCLI(ctx, opts, dir, append([]string{"-p", "/usage", "--output-format", "stream-json"}, lightArgs...))
	if err != nil {
		return provider.SubscriptionReport{}, fmt.Errorf("claude -p /usage: %w", err)
	}
	return parseUsageOutput(out)
}

// runCLI runs the CLI with args in a tree of its own with no terminal, and
// returns its standard output.
func runCLI(ctx context.Context, opts UsageQueryOptions, dir string, args []string) ([]byte, error) {
	cmd, err := cliCmd(opts, dir, args)
	if err != nil {
		return nil, err
	}
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	tree, err := platform.StartTree(cmd, queryTree, nil)
	if err != nil {
		return nil, fmt.Errorf("start claude: %w", err)
	}
	stop := context.AfterFunc(ctx, tree.Kill)
	err = cmd.Wait()
	stop()
	tree.Kill()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, err
	}
	return stdout.Bytes(), nil
}

var cliVersionRE = regexp.MustCompile(`(?m)^(\d+)\.(\d+)\.(\d+)\b`)

// parseCLIVersion reads `claude --version` («2.1.330 (Claude Code)»): the
// first line that starts with a version, since the login shell may print
// noise before it.
func parseCLIVersion(out []byte) (agentkit.Version, bool) {
	m := cliVersionRE.Find(out)
	if m == nil {
		return "", false
	}
	return agentkit.Version(m), true
}

// parseUsageOutput reads the stream-json of `claude -p /usage`: the
// usage_report of its assistant line. A report with no rows, or none at
// all, is ErrNoUsage. Lines that are not JSON (the login shell's noise)
// are skipped.
func parseUsageOutput(out []byte) (provider.SubscriptionReport, error) {
	in := bufio.NewScanner(bytes.NewReader(out))
	in.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for in.Scan() {
		var line struct {
			UsageReport *struct {
				RateLimits *struct {
					Limits []usageLimit `json:"limits"`
				} `json:"rate_limits"`
			} `json:"usage_report"`
		}
		if json.Unmarshal(bytes.TrimSpace(in.Bytes()), &line) != nil || line.UsageReport == nil {
			continue
		}
		if line.UsageReport.RateLimits == nil {
			return provider.SubscriptionReport{}, ErrNoUsage
		}
		w := usageWindows(line.UsageReport.RateLimits.Limits, time.Time{})
		if len(w) == 0 {
			return provider.SubscriptionReport{}, ErrNoUsage
		}
		return provider.SubscriptionReport{Source: provider.SourceUsageQuery, Windows: w}, nil
	}
	if err := in.Err(); err != nil {
		return provider.SubscriptionReport{}, err
	}
	return provider.SubscriptionReport{}, ErrNoUsage
}

// parseUsageResponse reads the answer to get_usage of a control_response
// line; answered is false for any other line (the login shell may print noise).
// An error answer (a CLI that does not know get_usage) is an error; one
// with no figures is ErrNoUsage.
func parseUsageResponse(line []byte) (r provider.SubscriptionReport, answered bool, err error) {
	var msg struct {
		Type     string `json:"type"`
		Response struct {
			Subtype   string `json:"subtype"`
			RequestID string `json:"request_id"`
			Error     string `json:"error"`
			Response  struct {
				RateLimitsAvailable *bool `json:"rate_limits_available"`
				RateLimits          *struct {
					Limits []usageLimit `json:"limits"`
				} `json:"rate_limits"`
			} `json:"response"`
		} `json:"response"`
	}
	if json.Unmarshal(bytes.TrimSpace(line), &msg) != nil || msg.Type != "control_response" {
		return provider.SubscriptionReport{}, false, nil
	}
	if id := msg.Response.RequestID; id != "" && id != usageRequestID {
		return provider.SubscriptionReport{}, false, nil
	}
	if msg.Response.Subtype != "success" {
		return provider.SubscriptionReport{}, true, fmt.Errorf("get_usage: %s", strings.TrimSpace(msg.Response.Error))
	}
	res := msg.Response.Response
	if res.RateLimitsAvailable != nil && !*res.RateLimitsAvailable || res.RateLimits == nil {
		return provider.SubscriptionReport{}, true, ErrNoUsage
	}
	w := usageWindows(res.RateLimits.Limits, time.Time{})
	if len(w) == 0 {
		return provider.SubscriptionReport{}, true, ErrNoUsage
	}
	return provider.SubscriptionReport{Source: provider.SourceUsageQuery, Windows: w}, true, nil
}

// usageLimit is one row of the vendor's usage (get_usage's and /usage's
// rate_limits.limits[], and cachedUsageUtilization.utilization.limits[] in
// .claude.json): kind is the meter («session», «weekly_all»,
// «weekly_scoped»), percent 0-100, resets_at ISO 8601, scope the model or
// surface of a scoped row.
type usageLimit struct {
	Kind     string   `json:"kind"`
	Group    string   `json:"group"`
	Percent  *float64 `json:"percent"`
	ResetsAt string   `json:"resets_at"`
	Scope    *struct {
		Model *struct {
			DisplayName string `json:"display_name"`
		} `json:"model"`
		Surface *struct {
			DisplayName string `json:"display_name"`
		} `json:"surface"`
	} `json:"scope"`
}

// usageWindows are the meter's windows of the vendor's rows, with the ids
// the status line and rate_limit_event use: five_hour for the session's
// meter, seven_day for the whole week, seven_day_<model> for a week scoped
// to one model. A row of a kind the engine does not know keeps its kind as
// id; one with no reset, or a reset not after now (when now is set), is
// left out.
func usageWindows(limits []usageLimit, now time.Time) []provider.SubscriptionWindow {
	var out []provider.SubscriptionWindow
	seen := map[string]bool{}
	for _, l := range limits {
		reset, err := time.Parse(time.RFC3339Nano, l.ResetsAt)
		if err != nil || !now.IsZero() && !now.Before(reset) {
			continue
		}
		w := provider.SubscriptionWindow{ResetsAt: reset}
		if l.Percent != nil {
			p := *l.Percent
			w.UsedPercent = &p
		}
		switch {
		case l.Kind == "session":
			w.ID, w.DurationMins = "five_hour", windowMins["five_hour"]
		case l.Kind == "weekly_all":
			w.ID, w.DurationMins = "seven_day", windowMins["seven_day"]
		case l.Kind == "weekly_scoped":
			w.DurationMins = windowMins["seven_day"]
			w.Model = scopeName(l)
			if w.Model == "" {
				continue
			}
			w.ID = "seven_day_" + windowSlug(w.Model)
		case l.Kind != "":
			w.ID = l.Kind
			if l.Group == "weekly" {
				w.DurationMins = windowMins["seven_day"]
			}
		default:
			continue
		}
		if seen[w.ID] {
			continue
		}
		seen[w.ID] = true
		out = append(out, w)
	}
	return out
}

// scopeName is what a scoped row counts: its model, else its surface.
func scopeName(l usageLimit) string {
	if l.Scope == nil {
		return ""
	}
	if m := l.Scope.Model; m != nil && strings.TrimSpace(m.DisplayName) != "" {
		return strings.TrimSpace(m.DisplayName)
	}
	if s := l.Scope.Surface; s != nil {
		return strings.TrimSpace(s.DisplayName)
	}
	return ""
}

// windowSlug is name in lower case with anything but letters and digits
// as «_»: «Fable» is fable, as rate_limit_event's seven_day_opus.
func windowSlug(name string) string {
	var b strings.Builder
	under := false
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
			under = false
		} else if !under && b.Len() > 0 {
			b.WriteByte('_')
			under = true
		}
	}
	return strings.TrimSuffix(b.String(), "_")
}
