// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package codex

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/agentkit/jsonrpc"
	"koecode.ai/engine/internal/provider/codex/protocol"
	"koecode.ai/engine/internal/term"
)

// The subscription's usage of the account Codex is signed in with, asked
// of Codex itself with no session open: a `codex app-server` of its own,
// over its stdio, at a low priority and in an empty folder, that answers
// initialize, account/read and account/rateLimits/read and is closed. No
// thread starts and no turn runs, so no model is called and nothing of the
// quota is spent. Both methods are in Codex's stable app-server API (no
// experimental opt-in). The engine never reads Codex's credentials:
// Codex reads the figures with its own. Measured with codex-cli 0.179.0
// (testdata/usage/): about a second.
//
// The account is read the same way, again only when Codex's auth.json
// (in the CODEX_HOME initialize names) changed size or time: `codex
// login` and `codex logout` rewrite it. A Codex that keeps its credentials
// in the system's keyring has no such file to watch: its change of
// account is seen at the next query, which reads the account too.

// DefaultUsageQueryTimeout bounds one query: the server's start and its
// answers.
const DefaultUsageQueryTimeout = 30 * time.Second

// accountRetry is how long an account that could not be read waits before
// it is read again with nothing changed.
const accountRetry = 15 * time.Minute

// ErrNoUsage: Codex answered with no figures (its account has no limits
// it meters).
var ErrNoUsage = errors.New("codex reported no subscription usage")

// UsageAccount is the account Codex is signed in with.
type UsageAccount struct {
	// ID is the ChatGPT user and account (workspace) the limits are of;
	// "" when Codex is not signed in with ChatGPT (an API key, another
	// provider, no one): such an account has no subscription to meter.
	ID string
	// Label is how the user recognises it: the workspace's name when it
	// has one, else the e-mail address. It is the user's data: never
	// logged.
	Label string
}

// accountResponse is account/read's result, as much of it as the usage
// reads. workspaceRouting is newer than the generated protocol (measured
// with 0.179.0).
type accountResponse struct {
	Account *struct {
		Type          string  `json:"type"`
		Email         *string `json:"email"`
		WorkspaceName *string `json:"workspaceName"`
	} `json:"account"`
	UserID           *string `json:"userId"`
	WorkspaceRouting *struct {
		ChatgptAccountID *string `json:"chatgptAccountId"`
	} `json:"workspaceRouting"`
}

// account is the account the response names.
func (r accountResponse) account() UsageAccount {
	a := r.Account
	if a == nil || a.Type != "chatgpt" {
		return UsageAccount{}
	}
	var ids []string
	if v := strOf(r.UserID); v != "" {
		ids = append(ids, v)
	}
	if w := r.WorkspaceRouting; w != nil {
		if v := strOf(w.ChatgptAccountID); v != "" {
			ids = append(ids, v)
		}
	}
	out := UsageAccount{ID: strings.Join(ids, "/"), Label: strOf(a.WorkspaceName)}
	if out.Label == "" {
		out.Label = strOf(a.Email)
	}
	if out.ID == "" {
		// A ChatGPT account that names neither: its e-mail, else one of
		// its own, so its usage is still asked.
		out.ID = strOf(a.Email)
		if out.ID == "" {
			out.ID = "chatgpt"
		}
	}
	return out
}

// usageAnswer is what one query learned.
type usageAnswer struct {
	// home is the CODEX_HOME the server named (initialize).
	home    string
	account UsageAccount
	// report is the usage, when asked; nil with none.
	report *provider.SubscriptionReport
}

// usageCommand is the CLI that answers: its path and environment.
type usageCommand func(ctx context.Context) (exe string, env []string, err error)

// queryServer runs a server of its own and asks it for the account and,
// with rates, the usage.
func queryServer(ctx context.Context, cmdOf usageCommand, timeout time.Duration, rates bool, log *slog.Logger) (usageAnswer, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	exe, env, err := cmdOf(ctx)
	if err != nil {
		return usageAnswer{}, err
	}
	dir, err := os.MkdirTemp("", "koecode-codex-usage-")
	if err != nil {
		return usageAnswer{}, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.Command(exe, "app-server") //nolint:gosec // G204: the CLI the provider runs
	cmd.Dir, cmd.Env = dir, env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return usageAnswer{}, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return usageAnswer{}, err
	}
	// Its own tree with no terminal, below the engine's priority: nobody
	// waits for it, and the whole group dies with it.
	tree, err := platform.StartTree(cmd, platform.TreeSpec{LowPriority: true}, nil)
	if err != nil {
		return usageAnswer{}, fmt.Errorf("start codex app-server: %w", err)
	}
	stop := context.AfterFunc(ctx, tree.Kill)
	defer func() {
		stop()
		_ = stdin.Close()
		tree.Kill()
		_ = cmd.Wait()
	}()
	c := jsonrpc.New(stdout, stdin, jsonrpc.Options{Logger: log, Name: "codex usage"})
	off := false
	title := agentkit.ClientTitle
	var init protocol.InitializeResponse
	if err := c.Call(ctx, protocol.MethodInitialize, protocol.InitializeParams{
		ClientInfo:   protocol.ClientInfo{Name: agentkit.ClientName, Title: &title, Version: agentkit.ClientVersion()},
		Capabilities: &protocol.InitializeCapabilities{ExperimentalAPI: &off},
	}, &init); err != nil {
		return usageAnswer{}, fmt.Errorf("codex initialize: %w", err)
	}
	if err := c.Notify(protocol.MethodInitialized, nil); err != nil {
		return usageAnswer{}, err
	}
	ans := usageAnswer{home: string(init.CodexHome)}
	refresh := false
	var acct accountResponse
	if err := c.Call(ctx, protocol.MethodAccountRead, protocol.GetAccountParams{RefreshToken: &refresh}, &acct); err != nil {
		return usageAnswer{}, fmt.Errorf("codex account/read: %w", err)
	}
	ans.account = acct.account()
	if !rates || ans.account.ID == "" {
		return ans, nil
	}
	var res rateLimitsReadResponse
	if err := c.Call(ctx, protocol.MethodAccountRateLimitsRead, nil, &res); err != nil {
		return usageAnswer{}, fmt.Errorf("codex account/rateLimits/read: %w", err)
	}
	ans.report = res.report()
	return ans, nil
}

// Usage follows the account Codex is signed in with and asks its usage:
// what the engine's usage poller needs of Codex. Its methods are safe for
// concurrent use.
type Usage struct {
	cmd     usageCommand
	timeout time.Duration
	now     func() time.Time
	log     *slog.Logger

	mu    sync.Mutex
	known bool
	// Keep only the home reported by the server and the file metadata
	// observed when the account was read.
	home    string
	stamp   authStamp
	account UsageAccount
	err     error
	errAt   time.Time
}

// authStamp is what tells a change of auth.json.
type authStamp struct {
	exists bool
	size   int64
	mtime  time.Time
}

func stampOf(home string) authStamp {
	if home == "" {
		return authStamp{}
	}
	st, err := os.Stat(filepath.Join(home, "auth.json"))
	if err != nil {
		return authStamp{}
	}
	return authStamp{exists: true, size: st.Size(), mtime: st.ModTime()}
}

// Usage is the usage query of the provider's CLI: the one its sessions run
// (Check: found and recent enough), in the environment its version is
// told in (term.CLIEnv).
func (p *Provider) Usage() *Usage {
	opts := p.ServerProvider.Opts
	return newUsage(func(ctx context.Context) (string, []string, error) {
		exe, err := p.Check(ctx)
		if err != nil {
			return "", nil, err
		}
		lctx, cancel := context.WithTimeout(ctx, agentkit.LookupTimeout)
		defer cancel()
		return exe, term.CLIEnv(lctx, opts.Shell, exe, platform.ReplaceEnv(os.Environ(), opts.Env...)), nil
	}, DefaultUsageQueryTimeout, nil, p.log)
}

func newUsage(cmd usageCommand, timeout time.Duration, now func() time.Time, log *slog.Logger) *Usage {
	if now == nil {
		now = time.Now
	}
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	return &Usage{cmd: cmd, timeout: timeout, now: now, log: log}
}

// Account is the account Codex is signed in with now: the one read last
// unless auth.json changed since (or no read worked yet, and accountRetry
// passed since the last that failed). An error keeps the caller's.
func (u *Usage) Account() (UsageAccount, error) {
	u.mu.Lock()
	stamp := stampOf(u.home)
	if u.known && stamp == u.stamp && (u.err == nil || u.now().Sub(u.errAt) < accountRetry) {
		defer u.mu.Unlock()
		return u.account, u.err
	}
	u.mu.Unlock()
	ans, err := queryServer(context.Background(), u.cmd, u.timeout, false, u.log)
	u.mu.Lock()
	defer u.mu.Unlock()
	if err != nil {
		u.known, u.stamp, u.err, u.errAt = true, stamp, err, u.now()
		return UsageAccount{}, err
	}
	u.keep(ans)
	return u.account, nil
}

// Query asks the usage of the account Codex is signed in with, with the
// account itself: a change the poller hears when it reads Account next.
// The report has no Account (the poller's).
func (u *Usage) Query(ctx context.Context) (provider.SubscriptionReport, error) {
	ans, err := queryServer(ctx, u.cmd, u.timeout, true, u.log)
	if err != nil {
		return provider.SubscriptionReport{}, err
	}
	u.mu.Lock()
	u.keep(ans)
	u.mu.Unlock()
	if ans.account.ID == "" {
		return provider.SubscriptionReport{}, errors.New("codex is not signed in with ChatGPT")
	}
	if ans.report == nil {
		return provider.SubscriptionReport{}, ErrNoUsage
	}
	return *ans.report, nil
}

// keep takes the account an answer read; u.mu held.
func (u *Usage) keep(ans usageAnswer) {
	if ans.home != "" {
		u.home = ans.home
	}
	u.known, u.stamp, u.account, u.err = true, stampOf(u.home), ans.account, nil
}
