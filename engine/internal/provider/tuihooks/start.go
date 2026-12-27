// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"context"
	"fmt"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// WaitStarted prefers an observed start even if the terminal has already exited.
func WaitStarted(ctx context.Context, started, done <-chan struct{}, bound time.Duration, name, signal string) error {
	bounded, cancel := context.WithTimeout(ctx, bound)
	defer cancel()
	select {
	case <-started:
		return nil
	case <-done:
		select {
		case <-started:
			return nil
		default:
		}
		return &provider.FallbackError{Reason: texts.AgentStartFailed(name, "terminal closed before "+signal+", using ACP"), Err: fmt.Errorf("%s: terminal ended before %s", name, signal)}
	case <-bounded.Done():
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &provider.FallbackError{Reason: texts.AgentStartTimeout(name, bound, "no "+signal+", using ACP"), Err: context.DeadlineExceeded}
	}
}
