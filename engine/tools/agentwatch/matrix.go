// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
)

// matrixPath is the registry's nightly protocol matrix: every agent of the
// registry started, `initialize` and `session/new` sent, and some methods
// probed.
const matrixPath = ".protocol-matrix/latest.json"

var matrixURL = "https://github.com/" + registryRepo + "/blob/main/" + matrixPath

// registryAgent maps an agent of the ACP catalogue (internal/provider/acp,
// included) to its id in the registry. The catalogue's Antigravity CLI
// (agy) is not in the registry: its antigravity-acp is a third-party
// adapter, not the CLI the engine runs.
type registryAgent struct {
	catalogue, registry, name string
}

var registryAgents = []registryAgent{
	{"gemini", "gemini", "Gemini CLI"},
	{"copilot", "github-copilot-cli", "GitHub Copilot CLI"},
	{"grok", "grok-build", "Grok Build"},
	{"qwen", "qwen-code", "Qwen Code"},
	{"goose", "goose", "Goose"},
	{"kimi", "kimi-code", "Kimi Code"},
	{"mistral-vibe", "mistral-vibe", "Mistral Vibe"},
	{"cline", "cline", "Cline"},
	{"kiro", "kiro", "Kiro CLI"},
	{"junie", "junie", "Junie"},
	{"auggie", "auggie", "Auggie"},
}

// matrixEntry is what the matrix says of an agent: its version, and the
// outcome of each step and probe.
type matrixEntry struct {
	Registry        string            `json:"registry"`
	Version         string            `json:"version"`
	ProtocolVersion *int              `json:"protocolVersion"`
	Initialize      string            `json:"initialize"`
	SessionNew      string            `json:"sessionNew"`
	Capabilities    map[string]bool   `json:"capabilities"`
	Probes          map[string]string `json:"probes"`
}

// rawMatrix is the part of latest.json the watch reads.
type rawMatrix struct {
	Agents []struct {
		ID              string                  `json:"id"`
		RegistryVersion string                  `json:"registryVersion"`
		ProtocolVersion *int                    `json:"protocolVersion"`
		Initialize      struct{ Status string } `json:"initialize"`
		SessionNew      struct{ Status string } `json:"sessionNew"`
		Capabilities    map[string]bool         `json:"capabilities"`
		MethodProbes    map[string]struct {
			Status string `json:"status"`
		} `json:"methodProbes"`
	} `json:"agents"`
}

// matrix is the registry's latest matrix, read once per run.
func (w *watch) matrix(ctx context.Context) (*rawMatrix, error) {
	w.matrixOnce.Do(func() {
		var m rawMatrix
		body, err := w.net.rawFile(ctx, registryRepo, "main", matrixPath)
		if err == nil {
			err = json.Unmarshal(body, &m)
		}
		w.matrixRes, w.matrixErr = &m, err
	})
	return w.matrixRes, w.matrixErr
}

// matrixCache is the matrix read by the first check that needs it.
type matrixCache struct {
	matrixOnce sync.Once
	matrixRes  *rawMatrix
	matrixErr  error
}

// catalogueEntries are the catalogue's agents in m, by their catalogue id.
func catalogueEntries(m *rawMatrix) map[string]matrixEntry {
	out := map[string]matrixEntry{}
	for _, a := range registryAgents {
		for _, e := range m.Agents {
			if e.ID != a.registry {
				continue
			}
			probes := map[string]string{}
			for k, v := range e.MethodProbes {
				probes[k] = v.Status
			}
			out[a.catalogue] = matrixEntry{
				Registry: e.ID, Version: e.RegistryVersion, ProtocolVersion: e.ProtocolVersion,
				Initialize: e.Initialize.Status, SessionNew: e.SessionNew.Status,
				Capabilities: e.Capabilities, Probes: probes,
			}
		}
	}
	return out
}

// checkACPRegistry compares the catalogue's agents in the registry's
// matrix with the baseline: the protocol version, the outcome of
// initialize and session/new, the capabilities and the probes. The
// versions are the versions check's.
func checkACPRegistry(ctx context.Context, w *watch) report {
	m, err := w.matrix(ctx)
	if err != nil {
		return report{err: err}
	}
	return registryReport(w.base.ACPRegistry, catalogueEntries(m))
}

func registryReport(base, now map[string]matrixEntry) report {
	var changes []string
	var changed []string
	var due strings.Builder
	for _, a := range registryAgents {
		b, inBase := base[a.catalogue]
		n, inNow := now[a.catalogue]
		var lines []string
		switch {
		case !inBase && !inNow:
			continue
		case !inNow:
			lines = append(lines, "no longer in the matrix")
		case !inBase:
			lines = append(lines, "new in the matrix (not in the baseline)")
		default:
			lines = entryChanges(b, n)
		}
		if len(lines) == 0 {
			continue
		}
		changed = append(changed, a.name)
		version := ""
		if inNow {
			version = " " + n.Version
		}
		changes = append(changes, fmt.Sprintf("- **%s** (`%s`%s):\n  - %s", a.name, a.registry, version, strings.Join(lines, "\n  - ")))
		// An agent with no recordings has no canary: its real tests are
		// the only check of what changed.
		if _, recorded := findRecorded(a.catalogue); !recorded {
			due.WriteString(realTestsSection("The real tests of "+a.name, a.catalogue))
		}
	}
	if len(changes) == 0 {
		return report{summary: fmt.Sprintf("%d catalogue agents as in the baseline", len(now))}
	}
	body := "The registry's nightly protocol matrix (" + matrixURL + ") says something else of these agents of the catalogue than `tools/agentwatch/baseline.json`:\n\n" +
		strings.Join(changes, "\n") +
		"\n\nCheck the provider (`internal/provider/acp`) against the agent, then run `scripts/agent-watch.sh -update` to take the new state as the baseline.\n" +
		due.String()
	return report{finding: true, summary: strings.Join(changed, ", "), body: body}
}

// entryChanges lists what differs between two entries of an agent,
// besides its version.
func entryChanges(b, n matrixEntry) []string {
	var out []string
	if pv := func(p *int) string {
		if p == nil {
			return "none"
		}
		return fmt.Sprint(*p)
	}; pv(b.ProtocolVersion) != pv(n.ProtocolVersion) {
		out = append(out, fmt.Sprintf("protocol version %s → %s", pv(b.ProtocolVersion), pv(n.ProtocolVersion)))
	}
	if b.Initialize != n.Initialize {
		out = append(out, fmt.Sprintf("initialize %s → %s", b.Initialize, n.Initialize))
	}
	if b.SessionNew != n.SessionNew {
		out = append(out, fmt.Sprintf("session/new %s → %s", b.SessionNew, n.SessionNew))
	}
	for _, k := range sortedKeys(b.Capabilities, n.Capabilities) {
		if bv, nv := b.Capabilities[k], n.Capabilities[k]; bv != nv {
			out = append(out, fmt.Sprintf("capability %s %v → %v", k, bv, nv))
		}
	}
	for _, k := range sortedKeys(b.Probes, n.Probes) {
		if bv, nv := b.Probes[k], n.Probes[k]; bv != nv {
			out = append(out, fmt.Sprintf("probe %s %s → %s", k, orNone(bv), orNone(nv)))
		}
	}
	return out
}

func sortedKeys[V any](a, b map[string]V) []string {
	keys := slices.Collect(maps.Keys(a))
	for k := range b {
		if _, ok := a[k]; !ok {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
