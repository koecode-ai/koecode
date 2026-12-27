// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package subscription

import "koecode.ai/engine/internal/wire/koewire"

// bindingWindow is the id of the window that binds among ws, the one a
// client shows when it shows one (SubscriptionUsage.binding_window), over
// the figures clients see (whole percent):
//   - the window of the whole subscription with the highest percent binds;
//   - of two with the same, the one that resets first (one with no reset
//     time goes after);
//   - a window of one model binds only when its percent is higher than
//     every whole-subscription window's, and then the same order applies
//     among windows of one model;
//   - with no percent at all, the five-hour window, when there is one.
//
// "" when none binds (no window, or no percent and no five-hour window).
func bindingWindow(ws []koewire.UsageWindow) string {
	general := best(ws, func(w koewire.UsageWindow) bool { return w.Model == nil })
	scoped := best(ws, func(w koewire.UsageWindow) bool { return w.Model != nil })
	switch {
	case scoped != nil && (general == nil || *scoped.UsedPercent > *general.UsedPercent):
		return scoped.ID
	case general != nil:
		return general.ID
	}
	for _, w := range ws {
		if w.ID == "five_hour" || (w.DurationMins != nil && *w.DurationMins == fiveHourMins) {
			return w.ID
		}
	}
	return ""
}

// best is the window of ws that is of(w) with the highest percent, the one
// that resets first among equals; nil when none of them has a percent.
func best(ws []koewire.UsageWindow, of func(koewire.UsageWindow) bool) *koewire.UsageWindow {
	var top *koewire.UsageWindow
	for i := range ws {
		w := &ws[i]
		if !of(*w) || w.UsedPercent == nil {
			continue
		}
		if top == nil || *w.UsedPercent > *top.UsedPercent ||
			(*w.UsedPercent == *top.UsedPercent && resetsBefore(w, top)) {
			top = w
		}
	}
	return top
}

// resetsBefore: a resets before b; a window with no reset time resets
// after any that has one.
func resetsBefore(a, b *koewire.UsageWindow) bool {
	switch {
	case a.ResetsAt == nil:
		return false
	case b.ResetsAt == nil:
		return true
	}
	return *a.ResetsAt < *b.ResetsAt
}
