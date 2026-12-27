// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package doctor

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// session is what doctor knows of a CLI's session.
type session int

const (
	sessionUnknown session = iota
	sessionYes
	sessionNo
)

// agent is an agent CLI the engine runs, and how to ask it for its session.
// Each one is asked through its own CLI only.
type agent struct {
	name string
	// statusArgs ask the CLI for its session.
	statusArgs []string
	// parse reads the answer: what it printed and its exit code.
	parse func(out string, code int) session
	// login is the command that logs in.
	login string
	// envVars are the variables that may hold the CLI's credentials.
	envVars []string
}

// agents are the CLIs the engine knows, in the order doctor shows them.
var agents = []agent{
	{
		name:       "claude",
		statusArgs: []string{"auth", "status"},
		parse:      parseClaude,
		login:      "claude auth login",
		envVars:    []string{"CLAUDE_CODE_OAUTH_TOKEN", "ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"},
	},
	{
		name: "opencode",
		// --standalone: a private server for the answer, never OpenCode 2's
		// background service, which would stay running after doctor.
		statusArgs: []string{"auth", "list", "--standalone", "--format", "json"},
		parse:      parseOpenCode,
		login:      "opencode auth login",
		envVars: []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "OPENROUTER_API_KEY", "GEMINI_API_KEY",
			"GOOGLE_GENERATIVE_AI_API_KEY", "GROQ_API_KEY", "XAI_API_KEY", "DEEPSEEK_API_KEY"},
	},
	{
		name:       "codex",
		statusArgs: []string{"login", "status"},
		parse:      parseCodex,
		login:      "codex login",
		envVars:    []string{"OPENAI_API_KEY", "CODEX_API_KEY"},
	},
}

// parseClaude reads `claude auth status`: JSON with loggedIn, and exit 1
// when not logged in.
func parseClaude(out string, _ int) session {
	var st struct {
		LoggedIn *bool `json:"loggedIn"`
	}
	i, j := strings.IndexByte(out, '{'), strings.LastIndexByte(out, '}')
	if i < 0 || j < i || json.Unmarshal([]byte(out[i:j+1]), &st) != nil || st.LoggedIn == nil {
		return sessionUnknown
	}
	if *st.LoggedIn {
		return sessionYes
	}
	return sessionNo
}

// parseCodex reads `codex login status`: 0 when logged in, 1 and «Not
// logged in» when not.
func parseCodex(out string, code int) session {
	switch {
	case code == 0 && !strings.Contains(out, "Not logged in"):
		return sessionYes
	case code != 0 && strings.Contains(out, "Not logged in"):
		return sessionNo
	}
	return sessionUnknown
}

// ansiEscape is a terminal colour sequence, taken out of what a CLI says
// before doctor shows it.
var ansiEscape = regexp.MustCompile(`\x1b\[[0-9;]*[A-Za-z]`)

// parseOpenCode reads `opencode auth list --format json`: the
// integrations, each with its connections (stored credentials, or the
// variables of the environment that hold one). Any connection is a session.
func parseOpenCode(out string, code int) session {
	var integrations []struct {
		Connections []json.RawMessage `json:"connections"`
	}
	if code != 0 || json.Unmarshal([]byte(strings.TrimSpace(out)), &integrations) != nil {
		return sessionUnknown
	}
	for _, i := range integrations {
		if len(i.Connections) > 0 {
			return sessionYes
		}
	}
	return sessionNo
}

// agentState is what doctor found of one agent CLI.
type agentState struct {
	exe     string
	session session
	// why is what the CLI said when its session is unknown.
	why string
	// envOnly are the variables the session depends on that the service
	// will not see.
	envOnly []string
}

// checkAgents is one line per agent CLI. None installed is a failure;
// installed but none logged in, a failure on each one with how to log in;
// a session doctor cannot find out, a warning.
func checkAgents(ctx context.Context, cfg Config) []Result {
	states := make([]agentState, len(agents))
	var wg sync.WaitGroup
	for i, a := range agents {
		wg.Go(func() { states[i] = inspectAgent(ctx, cfg, a) })
	}
	wg.Wait()

	installed, ready := 0, 0
	for _, s := range states {
		if s.exe != "" {
			installed++
		}
		if s.session == sessionYes {
			ready++
		}
	}
	var results []Result
	for i, a := range agents {
		s := states[i]
		r := Result{Name: a.name}
		switch {
		case s.exe == "":
			r.Status, r.Detail = Info, "not installed"
		case s.session == sessionYes && len(s.envOnly) > 0:
			vars := strings.Join(s.envOnly, ", ")
			r.Status, r.Detail, r.Fix = Warn, fmt.Sprintf("%s, its session depends only on %s, which the service will not see", s.exe, vars), fmt.Sprintf("export %s in your shell's profile (~/.profile or your shell's) or log in with «%s»", vars, a.login)
		case s.session == sessionYes:
			r.Detail = fmt.Sprintf("%s, logged in", s.exe)
		case s.session == sessionNo:
			// Another CLI with its session is enough for the engine.
			r.Status = Warn
			if ready == 0 {
				r.Status = Fail
			}
			r.Detail, r.Fix = fmt.Sprintf("%s, not logged in", s.exe), fmt.Sprintf("log in with «%s»", a.login)
		default:
			r.Status, r.Detail, r.Fix = Warn, fmt.Sprintf("%s, could not find out whether it is logged in (%s)", s.exe, s.why), fmt.Sprintf("check it with «%s»", a.name+" "+strings.Join(a.statusArgs, " "))
		}
		results = append(results, r)
	}
	if installed == 0 {
		results = append(results, Result{
			Name: "agents", Status: Fail,
			Detail: "none of claude, opencode or codex is installed", Fix: "install at least one (Claude Code, OpenCode or Codex) and log in to it",
		})
	}
	return results
}

// inspectAgent finds a CLI as the engine does and asks it for its session,
// in the user's environment. When the session is there and one of its
// credential variables is set here, it asks again with the environment the
// service's sessions get: a variable set only in this terminal is not
// there, so an agent logged in here may not be in the service.
func inspectAgent(ctx context.Context, cfg Config, a agent) agentState {
	st := agentState{exe: lookPath(ctx, cfg, a.name)}
	if st.exe == "" {
		return st
	}
	st.session, st.why = askSession(ctx, cfg, a, st.exe, cfg.Environ)
	if st.session != sessionYes {
		return st
	}
	set := varsSet(cfg.Environ, a.envVars)
	if len(set) == 0 {
		return st
	}
	lctx, cancel := context.WithTimeout(ctx, lookPathTimeout)
	login, err := cfg.LoginEnv(lctx, cfg.ServiceEnv)
	cancel()
	if err != nil {
		return st
	}
	var missing []string
	inLogin := varsSet(login, set)
	for _, v := range set {
		if !slices.Contains(inLogin, v) {
			missing = append(missing, v)
		}
	}
	if len(missing) == 0 {
		return st
	}
	if s, _ := askSession(ctx, cfg, a, st.exe, login); s == sessionNo {
		st.envOnly = missing
	}
	return st
}

func askSession(ctx context.Context, cfg Config, a agent, exe string, env []string) (session, string) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	out, code, err := cfg.Run(ctx, env, exe, a.statusArgs...)
	if err != nil {
		return sessionUnknown, firstLine("", err)
	}
	s := a.parse(out, code)
	if s == sessionUnknown {
		return s, firstLine(ansiEscape.ReplaceAllString(out, ""), nil)
	}
	return s, ""
}

// varsSet are the names among names that env sets to something.
func varsSet(env, names []string) []string {
	var set []string
	for _, n := range names {
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, n+"="); ok && v != "" {
				set = append(set, n)
				break
			}
		}
	}
	return set
}
