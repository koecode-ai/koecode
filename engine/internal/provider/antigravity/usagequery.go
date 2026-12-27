// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
)

// QueryUsage runs the standalone quota command in an empty workspace.
// The caller checks the version first: older CLIs may treat arguments as prompts.
func QueryUsage(ctx context.Context, exe string, env []string) (provider.SubscriptionReport, error) {
	var empty provider.SubscriptionReport
	dir, err := os.MkdirTemp("", "koecode-agy-usage-")
	if err != nil {
		return empty, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.Command(exe, "usage", "--json") //nolint:gosec // G204: the catalogue's version-checked CLI
	var out bytes.Buffer
	cmd.Dir, cmd.Env, cmd.Stdout = dir, env, &out
	tree, err := platform.StartTree(cmd, platform.TreeSpec{LowPriority: true}, nil)
	if err != nil {
		return empty, err
	}
	stop := context.AfterFunc(ctx, tree.Kill)
	defer tree.Kill()
	defer stop()
	if err = cmd.Wait(); err != nil {
		return empty, err
	}
	return usageReport(out.Bytes()), nil
}

func usageReport(data []byte) provider.SubscriptionReport {
	var r provider.SubscriptionReport
	var reply struct {
		Status  string
		Command struct {
			Name string
			Data struct {
				Groups []struct {
					Name    string
					Buckets []struct {
						ID, Window string
						Remaining  *float64 `json:"remaining_fraction"`
						Reset      string   `json:"reset_time"`
					}
				}
			}
		}
	}
	if json.Unmarshal(data, &reply) != nil || reply.Status != "SUCCESS" || reply.Command.Name != "usage" {
		return r
	}
	for _, g := range reply.Command.Data.Groups {
		for _, b := range g.Buckets {
			reset, err := time.Parse(time.RFC3339, b.Reset)
			if err != nil || b.ID == "" || b.Remaining == nil || *b.Remaining < 0 || *b.Remaining > 1 {
				continue
			}
			if b.Window != "weekly" {
				continue
			}
			used := (1 - *b.Remaining) * 100
			r.Windows = append(r.Windows, provider.SubscriptionWindow{ID: b.ID, Model: g.Name, DurationMins: 7 * 24 * 60, UsedPercent: &used, ResetsAt: reset})
		}
	}
	return r
}
