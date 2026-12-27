// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"koecode.ai/engine/internal/provider/claudecode"
)

// sdkScript reads the SDK's types (sdktypes.mjs), from the module root.
const sdkScript = "tools/agentwatch/sdktypes.mjs"

// sdkTypes are the types of the Claude Code SDK the engine depends on:
// the hook events, and the variants of HookInput (what each hook sends)
// and of SDKMessage (what `claude -p --output-format stream-json`
// prints), each with its discriminants and fields.
type sdkTypes struct {
	Version           string                `json:"version"`
	ClaudeCodeVersion string                `json:"claudeCodeVersion"`
	HookEvents        []string              `json:"hookEvents"`
	HookInputs        map[string]sdkVariant `json:"hookInputs"`
	Messages          map[string]sdkVariant `json:"messages"`
}

type sdkVariant struct {
	HookEventName string   `json:"hook_event_name,omitempty"`
	Type          string   `json:"type,omitempty"`
	Subtype       string   `json:"subtype,omitempty"`
	Fields        []string `json:"fields"`
}

// claudeSDK reads the types of the latest SDK (or of w.sdkVersion), and
// its page.
func (w *watch) claudeSDK(ctx context.Context) (*sdkTypes, string, error) {
	if w.typescript == "" {
		return nil, "", errors.New("the Claude Code SDK is read with the TypeScript compiler: run through scripts/agent-watch.sh, or pass -typescript")
	}
	version := w.sdkVersion
	if version == "" {
		version = "latest"
	}
	p, err := w.net.npmVersion(ctx, claudeSDKPackage, version)
	if err != nil {
		return nil, "", err
	}
	dts, err := w.net.npmFile(ctx, p.Dist.Tarball, "sdk.d.ts")
	if err != nil {
		return nil, "", err
	}
	dir, err := os.MkdirTemp("", "agentwatch-sdk-")
	if err != nil {
		return nil, "", err
	}
	defer os.RemoveAll(dir)
	file := filepath.Join(dir, "sdk.d.ts")
	if err := os.WriteFile(file, dts, 0o600); err != nil {
		return nil, "", err
	}
	cmd := exec.CommandContext(ctx, "node", sdkScript, w.typescript, file)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, "", fmt.Errorf("reading the SDK's types: %v: %s", err, strings.TrimSpace(stderr.String()))
	}
	var t sdkTypes
	if err := json.Unmarshal(out, &t); err != nil {
		return nil, "", fmt.Errorf("reading the SDK's types: %w", err)
	}
	t.Version, t.ClaudeCodeVersion = p.Version, p.ClaudeCodeVersion
	return &t, "https://www.npmjs.com/package/" + claudeSDKPackage + "/v/" + p.Version, nil
}

// checkClaudeSDK compares the latest SDK's types with the baseline, and
// its hook events with those the engine registers.
func checkClaudeSDK(ctx context.Context, w *watch) report {
	now, page, err := w.claudeSDK(ctx)
	if err != nil {
		return report{err: err}
	}
	var registered []string
	for _, h := range claudecode.HookEvents {
		registered = append(registered, h.Name)
	}
	return sdkReport(w.base.ClaudeSDK, now, registered, page)
}

func sdkReport(base, now *sdkTypes, registered []string, page string) report {
	if base == nil {
		base = &sdkTypes{}
	}
	var b strings.Builder
	var parts []string
	if gone := missing(registered, now.HookEvents); len(gone) > 0 {
		fmt.Fprintf(&b, "**Hooks the engine registers (`claudecode.HookEvents`) that the SDK no longer has**: `%s`\n\n", strings.Join(gone, "`, `"))
		parts = append(parts, fmt.Sprintf("%d registered hooks gone", len(gone)))
	}
	added, removed := missing(now.HookEvents, base.HookEvents), missing(base.HookEvents, now.HookEvents)
	if len(added)+len(removed) > 0 {
		b.WriteString("**HOOK_EVENTS**\n\n")
		writeNames(&b, "Added", added)
		writeNames(&b, "Removed", removed)
		b.WriteString("\n")
		parts = append(parts, fmt.Sprintf("hook events +%d −%d", len(added), len(removed)))
	}
	if d := variantsDiff(base.HookInputs, now.HookInputs); len(d) > 0 {
		b.WriteString("**HookInput** (what each hook sends)\n\n" + strings.Join(d, "\n") + "\n\n")
		parts = append(parts, fmt.Sprintf("%d HookInput changes", len(d)))
	}
	if d := variantsDiff(base.Messages, now.Messages); len(d) > 0 {
		b.WriteString("**SDKMessage** (what `claude -p --output-format stream-json` prints)\n\n" + strings.Join(d, "\n") + "\n\n")
		parts = append(parts, fmt.Sprintf("%d SDKMessage changes", len(d)))
	}
	if len(parts) == 0 {
		return report{summary: fmt.Sprintf("%s (Claude Code %s) has the baseline's types", now.Version, now.ClaudeCodeVersion)}
	}
	if extra := missing(now.HookEvents, registered); len(extra) > 0 {
		fmt.Fprintf(&b, "Hook events the engine does not register: `%s`.\n\n", strings.Join(extra, "`, `"))
	}
	body := fmt.Sprintf("The types of `%s` %s (Claude Code %s) differ from those in `tools/agentwatch/baseline.json` (SDK %s, Claude Code %s).\n\n",
		claudeSDKPackage, now.Version, now.ClaudeCodeVersion, orNone(base.Version), orNone(base.ClaudeCodeVersion)) +
		truncate(b.String(), 40000) +
		fmt.Sprintf("SDK: %s\nHooks: https://code.claude.com/docs/en/hooks\nChangelog: https://github.com/anthropics/claude-code/blob/main/CHANGELOG.md\n\n", page) +
		"Check the provider (`internal/provider/claudecode`: hooks, `claude -p` output) against the change, then run `scripts/agent-watch.sh -update -sdk-version <the SDK of the Claude Code checked>` to take its types as the baseline.\n"
	return report{finding: true, summary: fmt.Sprintf("%s: %s", now.Version, strings.Join(parts, ", ")), body: body}
}

// variantsDiff lists the variants added and removed, and the fields and
// discriminants changed of those in both.
func variantsDiff(a, b map[string]sdkVariant) []string {
	var out []string
	for _, k := range sortedKeys(a, b) {
		x, inA := a[k]
		y, inB := b[k]
		switch {
		case !inA:
			out = append(out, fmt.Sprintf("- `%s` added%s: %s", k, discriminants(y), fieldList(y.Fields)))
		case !inB:
			out = append(out, fmt.Sprintf("- `%s` removed%s", k, discriminants(x)))
		default:
			var d []string
			if discriminants(x) != discriminants(y) {
				d = append(d, fmt.Sprintf("discriminants%s →%s", discriminants(x), discriminants(y)))
			}
			if f := missing(y.Fields, x.Fields); len(f) > 0 {
				d = append(d, "fields added: "+fieldList(f))
			}
			if f := missing(x.Fields, y.Fields); len(f) > 0 {
				d = append(d, "fields removed: "+fieldList(f))
			}
			if len(d) > 0 {
				out = append(out, fmt.Sprintf("- `%s`: %s", k, strings.Join(d, "; ")))
			}
		}
	}
	return out
}

func discriminants(v sdkVariant) string {
	var d []string
	for _, kv := range [][2]string{{"hook_event_name", v.HookEventName}, {"type", v.Type}, {"subtype", v.Subtype}} {
		if kv[1] != "" {
			d = append(d, kv[0]+"="+kv[1])
		}
	}
	if len(d) == 0 {
		return ""
	}
	return " (" + strings.Join(d, ", ") + ")"
}

func fieldList(f []string) string {
	if len(f) == 0 {
		return "no fields"
	}
	return "`" + strings.Join(f, "`, `") + "`"
}

// missing are the strings of a that b does not have, in a's order.
func missing(a, b []string) []string {
	var out []string
	for _, s := range a {
		if !slices.Contains(b, s) {
			out = append(out, s)
		}
	}
	return out
}
