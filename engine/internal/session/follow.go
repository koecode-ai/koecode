// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"context"
	"errors"
)

// Subscriber is what Follow subscribes to: the Manager, or the narrow
// interface a domain area takes in its place.
type Subscriber interface {
	Subscribe(opts SubscribeOptions) *Subscription
}

// Follow is the one loop over the session bus. It subscribes to src with
// opts at once, so every event published from this call on reaches onEvent,
// and returns the loop that hands them over in order: run it in its own
// goroutine.
//
// A subscription cut off for being slow is renewed (Subscription.Renew)
// before onResync runs, so every change after the cut is either in the
// state onResync reads or in a later event. Then the events the cut one
// kept (SubscribeOptions.Keep) reach onEvent, in order, before the new
// subscription's.
//
// The loop returns when ctx ends or the subscription is closed, and closes
// the subscription it holds. Once ctx has ended it hands nothing more to
// onEvent, even what was already queued or kept: a ctx that ends during
// onResync ends the loop when onResync returns.
func Follow(ctx context.Context, src Subscriber, opts SubscribeOptions, onEvent func(Event), onResync func()) (run func()) {
	sub := src.Subscribe(opts)
	return func() {
		defer func() { sub.Close() }()
		for {
			ev, err := sub.Next(ctx)
			if err == nil {
				// Next hands over what is queued before it looks at ctx.
				if ctx.Err() != nil {
					return
				}
				onEvent(ev)
				continue
			}
			if ctx.Err() != nil || !errors.Is(err, ErrSlowSubscriber) {
				return
			}
			var kept []Event
			sub, kept = sub.Renew()
			onResync()
			for _, ev := range kept {
				if ctx.Err() != nil {
					return
				}
				onEvent(ev)
			}
		}
	}
}
