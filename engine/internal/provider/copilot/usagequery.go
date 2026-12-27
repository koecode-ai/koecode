// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package copilot

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"strconv"
	"time"

	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// UsageMinVersion is the earliest CLI verified with the SDK quota RPC.
var UsageMinVersion = agentkit.NewVersion(1, 0, 129)

// QueryUsage uses the SDK's server RPC. No session is created and no model
// is selected. The CLI handles sign-in and the account's billing model.
func QueryUsage(ctx context.Context, exe string, env []string) (provider.SubscriptionReport, error) {
	var empty provider.SubscriptionReport
	dir, err := os.MkdirTemp("", "koecode-copilot-usage-")
	if err != nil {
		return empty, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	cmd := exec.Command(exe, "--server", "--stdio") //nolint:gosec // G204: version-checked catalogue executable
	cmd.Dir, cmd.Env = dir, env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return empty, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return empty, err
	}
	tree, err := platform.StartTree(cmd, platform.TreeSpec{LowPriority: true}, nil)
	if err != nil {
		return empty, err
	}
	stop := context.AfterFunc(ctx, tree.Kill)
	defer func() {
		stop()
		_ = stdin.Close()
		tree.Kill()
		_ = cmd.Wait()
	}()
	return quota(stdout, stdin)
}

type quotaSnapshot struct {
	IsUnlimitedEntitlement bool
	EntitlementRequests    float64
	RemainingPercentage    *float64
	ResetDate              string
	TokenBasedBilling      bool
}

// The SDK uses Content-Length framing, unlike the line-based ACP transport.
// Bound the complete exchange and ignore notifications before the reply.
func quota(stdout io.Reader, stdin io.Writer) (provider.SubscriptionReport, error) {
	var r provider.SubscriptionReport
	const request = `{"jsonrpc":"2.0","id":1,"method":"account.getQuota","params":{}}`
	if _, err := fmt.Fprintf(stdin, "Content-Length: %d\r\n\r\n%s", len(request), request); err != nil {
		return r, err
	}
	const limit = 1 << 20
	in := bufio.NewReader(io.LimitReader(stdout, limit))
	headers := textproto.NewReader(in)
	for {
		h, err := headers.ReadMIMEHeader()
		if err != nil {
			return r, err
		}
		n, err := strconv.Atoi(h.Get("Content-Length"))
		if err != nil || n <= 0 || n > limit {
			return r, errors.New("invalid Copilot quota frame")
		}
		body := make([]byte, n)
		if _, err := io.ReadFull(in, body); err != nil {
			return r, err
		}
		var response struct {
			ID     int
			Result struct{ QuotaSnapshots map[string]quotaSnapshot }
		}
		if err := json.Unmarshal(body, &response); err != nil {
			return r, err
		}
		if response.ID != 1 {
			continue
		}
		pools := response.Result.QuotaSnapshots
		// Credit plans expose one shared allowance under chat. On request
		// plans the CLI draws from premium interactions, not completions.
		q := pools["chat"]
		if !q.TokenBasedBilling {
			q = pools["premium_interactions"]
		}
		reset, err := time.Parse(time.RFC3339, q.ResetDate)
		if err != nil || q.IsUnlimitedEntitlement || q.EntitlementRequests <= 0 ||
			q.RemainingPercentage == nil || *q.RemainingPercentage < 0 || *q.RemainingPercentage > 100 {
			return r, nil
		}
		used := 100 - *q.RemainingPercentage
		r.Windows = []provider.SubscriptionWindow{{ID: "monthly", UsedPercent: &used, ResetsAt: reset}}
		return r, nil
	}
}
