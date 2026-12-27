// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	acpprotocol "koecode.ai/engine/internal/provider/acp/protocol"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/provider/codex"
	"koecode.ai/engine/internal/provider/opencode"
)

// The sources of the agents' releases.
const (
	claudeCodePackage = "@anthropic-ai/claude-code"
	claudeSDKPackage  = "@anthropic-ai/claude-agent-sdk"
	codexRepo         = "openai/codex"
	openCodeRepo      = "anomalyco/opencode"
	acpRepo           = "agentclientprotocol/agent-client-protocol"
	registryRepo      = "agentclientprotocol/registry"
)

var (
	// codexTag is a release of Codex's CLI.
	codexTag = regexp.MustCompile(`^rust-v(\d+\.\d+\.\d+)$`)
	// openCodeTag is a release of OpenCode 2 or later (the provider runs
	// no OpenCode 1).
	openCodeTag = regexp.MustCompile(`^v([2-9]\d*\.\d+\.\d+|[1-9]\d+\.\d+\.\d+)$`)
	// acpSchemaTag is a release of ACP's v1 schema (the provider speaks v1).
	acpSchemaTag = regexp.MustCompile(`^schema-v(1\.\d+\.\d+)$`)
	// acpNextTag is a release of a later ACP schema, in beta or not.
	acpNextTag = regexp.MustCompile(`^schema-v([2-9]\d*\.\d+\.\d+(?:-[\w.]+)?)$`)
)

// versionLine is an agent's pinned and latest version.
type versionLine struct {
	agent, pinned, latest, source string
}

// checkVersions compares the latest release of each agent with the
// version the repository pins: the providers' minimum versions and the
// ACP schema's, and for the ACP agents the registry's versions in the
// baseline.
func checkVersions(ctx context.Context, w *watch) report {
	var lines []versionLine
	var errs []error

	if p, err := w.net.npmLatest(ctx, claudeCodePackage); err != nil {
		errs = append(errs, err)
	} else {
		lines = append(lines, versionLine{"Claude Code", claudecode.MinVersion.String(), p.Version,
			"https://www.npmjs.com/package/" + claudeCodePackage})
	}
	if r, v, err := w.net.latestTag(ctx, codexRepo, codexTag); err != nil {
		errs = append(errs, err)
	} else {
		lines = append(lines, versionLine{"Codex", codex.MinVersion, v, r.URL})
	}
	if r, v, err := w.net.latestTag(ctx, openCodeRepo, openCodeTag); err != nil {
		errs = append(errs, err)
	} else {
		lines = append(lines, versionLine{"OpenCode", opencode.MinVersion, v, r.URL})
	}
	if r, v, err := w.net.latestTag(ctx, acpRepo, acpSchemaTag); err != nil {
		errs = append(errs, err)
	} else {
		lines = append(lines, versionLine{"ACP schema v1", acpprotocol.SchemaVersion, v, r.URL})
	}
	if m, err := w.matrix(ctx); err != nil {
		errs = append(errs, err)
	} else {
		now := catalogueEntries(m)
		for _, a := range registryAgents {
			e, ok := now[a.catalogue]
			if !ok {
				continue
			}
			pinned := "(none)"
			if b, ok := w.base.ACPRegistry[a.catalogue]; ok {
				pinned = b.Version
			}
			lines = append(lines, versionLine{a.name, pinned, e.Version, matrixURL})
		}
	}
	if err := errors.Join(errs...); err != nil {
		return report{err: err}
	}
	return versionsReport(lines)
}

// versionsReport is the finding of the agents whose latest version is not
// the pinned one.
func versionsReport(lines []versionLine) report {
	var newer []versionLine
	for _, l := range lines {
		if l.latest != l.pinned {
			newer = append(newer, l)
		}
	}
	if len(newer) == 0 {
		return report{summary: fmt.Sprintf("%d agents at their pinned version", len(lines))}
	}
	var names []string
	var b strings.Builder
	b.WriteString("The latest release of these agents is not the version the repository pins (the provider's minimum version, the schema it was generated from, or the registry version in `tools/agentwatch/baseline.json`):\n\n")
	b.WriteString("| Agent | Pinned | Latest | Release |\n| --- | --- | --- | --- |\n")
	for _, l := range newer {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", l.agent, l.pinned, l.latest, l.source)
		names = append(names, fmt.Sprintf("%s %s", l.agent, l.latest))
	}
	b.WriteString("\nThe other checks of the watch say whether a new release changes what the engine speaks. This issue is updated, without a comment, as releases come out.\n")
	slices.Sort(names)
	return report{finding: true, summary: strings.Join(names, ", "), body: b.String()}
}
