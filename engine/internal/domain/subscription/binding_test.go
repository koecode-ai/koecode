// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package subscription

import (
	"testing"

	"koecode.ai/engine/internal/wire/koewire"
)

// win is a window id of percent pct (-1: none) resetting at reset (0:
// none), of model ("" for the whole subscription) and duration mins.
func win(id string, pct, reset int64, model string, mins int64) koewire.UsageWindow {
	w := koewire.UsageWindow{ID: id}
	if pct >= 0 {
		w.UsedPercent = new(pct)
	}
	if reset > 0 {
		w.ResetsAt = new(reset)
	}
	if model != "" {
		w.Model = new(model)
	}
	if mins > 0 {
		w.DurationMins = new(mins)
	}
	return w
}

// Each case of the rule of the window that binds.
func TestBindingWindow(t *testing.T) {
	five := func(pct, reset int64) koewire.UsageWindow { return win("five_hour", pct, reset, "", fiveHourMins) }
	week := func(pct, reset int64) koewire.UsageWindow { return win("seven_day", pct, reset, "", weekMins) }
	fable := func(pct, reset int64) koewire.UsageWindow {
		return win("seven_day_fable", pct, reset, "Fable", weekMins)
	}
	for _, c := range []struct {
		name string
		ws   []koewire.UsageWindow
		want string
	}{
		{"none", nil, ""},
		{"the highest percent binds", []koewire.UsageWindow{five(23, 10), week(41, 20)}, "seven_day"},
		{"the highest percent binds, whatever the order", []koewire.UsageWindow{week(41, 20), five(60, 10)}, "five_hour"},
		{"of equals, the first to reset", []koewire.UsageWindow{week(50, 20), five(50, 10)}, "five_hour"},
		{"of equals, one with a reset before one without", []koewire.UsageWindow{five(50, 0), week(50, 20)}, "seven_day"},
		{"a window without percent does not bind", []koewire.UsageWindow{five(-1, 10), week(12, 20)}, "seven_day"},
		{"a model's window under the general ones does not bind", []koewire.UsageWindow{five(23, 10), week(41, 20), fable(30, 20)}, "seven_day"},
		{"a model's window equal to the highest general one does not bind", []koewire.UsageWindow{five(23, 10), week(41, 30), fable(41, 20)}, "seven_day"},
		{"a model's window over every general one binds", []koewire.UsageWindow{five(23, 10), week(41, 20), fable(90, 20)}, "seven_day_fable"},
		{"a model's window binds when no general one has a percent", []koewire.UsageWindow{five(-1, 10), fable(5, 20)}, "seven_day_fable"},
		{"of two models' windows, the higher", []koewire.UsageWindow{week(10, 20), fable(60, 20), win("seven_day_opus", 70, 20, "Opus", weekMins)}, "seven_day_opus"},
		{"no percent: the five-hour window", []koewire.UsageWindow{week(-1, 20), five(-1, 10)}, "five_hour"},
		{"no percent: a five-hour window by its length (Codex)", []koewire.UsageWindow{win("secondary", -1, 20, "", weekMins), win("primary", -1, 10, "", fiveHourMins)}, "primary"},
		{"no percent and no five-hour window", []koewire.UsageWindow{week(-1, 20)}, ""},
	} {
		if got := bindingWindow(c.ws); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}
