// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/turngate"
	"koecode.ai/engine/internal/wire/koewire"
)

// agentLauncher is what the run service uses to launch a
// plan agent: the executors by agent kind, the job table its MCP calls are
// admitted by, the engine's MCP server (each agent gets a copy with its
// role), the project's knowledge plugins and the clock that names its log.
type agentLauncher struct {
	runners provider.PrintRunners
	jobs    *JobTable
	mcp     *provider.MCPServer
	plugins func(projectID string) []string
	now     func() time.Time
	// agentChooser chooses the agent and the model of each job.
	agentChooser
	// gate is the engine's turn gate: a launch waits on it while the
	// engine drains before an exit, until life (the service's) ends. Nil:
	// nothing holds a launch.
	gate *turngate.Gate
	life context.Context

	// byJob is the executor of each launched agent until it ends, for
	// cancel.
	mu    sync.Mutex
	byJob map[string]provider.PrintRunner
}

// runner is the executor of the agents of kind, that of the agent the job
// resolved to (agentPick): an error that names the agent when it cannot
// run plan agents.
func (l *agentLauncher) runner(kind koewire.AgentProvider) (provider.PrintRunner, error) {
	return l.runners.For(kind)
}

// errNotAdmitted: the turn gate held the launch until its service stopped.
var errNotAdmitted = errors.New("plan agent not launched: the engine is stopping")

// launch launches the agent of pj with r, which is its executor until it
// ends (onExit) or its launch fails. It goes through the turn gate first:
// while the engine drains before an exit it waits, and launches nothing
// once its service stops (errNotAdmitted). Its job is in the job table
// before (busy), so the admission ends once the agent is launched.
func (l *agentLauncher) launch(r provider.PrintRunner, pj provider.PrintJob, onExit func(provider.PrintExit)) error {
	life := l.life
	if life == nil {
		life = context.Background()
	}
	release, err := l.gate.Enter(life)
	if err != nil {
		return fmt.Errorf("%w: %w", errNotAdmitted, err)
	}
	defer release()
	l.mu.Lock()
	if l.byJob == nil {
		l.byJob = map[string]provider.PrintRunner{}
	}
	l.byJob[pj.ID] = r
	l.mu.Unlock()
	forget := func() {
		l.mu.Lock()
		delete(l.byJob, pj.ID)
		l.mu.Unlock()
	}
	err = r.Launch(pj, func(exit provider.PrintExit) {
		forget()
		onExit(exit)
	})
	if err != nil {
		forget()
	}
	return err
}

// cancel stops the agent of job id through the executor that launched it.
// A job not launched yet, or already ended, has no executor and nothing is
// sent: whoever launches it checks its own cancelled mark once launched
// (RunService.launch).
func (l *agentLauncher) cancel(id string) {
	l.mu.Lock()
	r := l.byJob[id]
	l.mu.Unlock()
	if r != nil {
		r.Cancel(id)
	}
}

// agentSpec is what is particular to one agent.
type agentSpec struct {
	job       AgentJob
	role      catalog.Role
	projectID string
	dir       string
	prompt    string
	system    string
	allowed   []string
	addDirs   []string
	// logs is the folder of its log, named logName-<UTC time>.jsonl.
	logs, logName string
	timeout       time.Duration
	// agent is the job's agent and model (pick).
	agent agentPick
	name  string
	// env is the agent's environment (agentEnv).
	env []string
}

// errNoMCP: without the koecode MCP server no plan agent can report.
var errNoMCP = errors.New("the koecode MCP server is not available")

// ready says agents can be launched: without the MCP server none could
// report.
func (l *agentLauncher) ready() error {
	if l.mcp == nil || l.mcp.Command == "" {
		return errNoMCP
	}
	return nil
}

// printJob is the agent of spec. Its log's folder is made here.
func (l *agentLauncher) printJob(spec agentSpec) (provider.PrintJob, error) {
	if err := l.ready(); err != nil {
		return provider.PrintJob{}, err
	}
	if err := os.MkdirAll(spec.logs, 0o700); err != nil {
		return provider.PrintJob{}, err
	}
	var plugins []string
	if l.plugins != nil {
		plugins = l.plugins(spec.projectID)
	}
	stamp := strings.ReplaceAll(l.now().UTC().Format("2006-01-02T15:04:05Z"), ":", "-")
	pj := provider.PrintJob{
		ID:           spec.job.ID,
		NextPrompt:   l.jobs.deliveryReminder(spec.job.ID, spec.role),
		Role:         string(spec.job.Role),
		Dir:          spec.dir,
		Prompt:       spec.prompt,
		SystemPrompt: spec.system,
		// The role only filters what `koecode mcp` lists; the engine
		// decides what an agent may do by its job.
		MCP:          l.mcp.WithEnv(catalog.RoleEnv, string(spec.role)),
		AllowedTools: spec.allowed,
		AddDirs:      spec.addDirs,
		PluginDirs:   plugins,
		LogFile:      filepath.Join(spec.logs, spec.logName+"-"+stamp+".jsonl"),
		Timeout:      spec.timeout,
		Name:         spec.name,
		Env:          spec.env,
	}
	spec.agent.apply(&spec.job, &pj)
	return pj, nil
}

// readRules are the Read permission rules of folders, each once, in order
// (`//` is an absolute path in permission rules; Read rules also scope
// Grep, Glob and read-only shell commands).
func readRules(folders ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, f := range folders {
		if f == "" || seen[f] {
			continue
		}
		seen[f] = true
		out = append(out, provider.FolderRule("Read", f))
	}
	return out
}
