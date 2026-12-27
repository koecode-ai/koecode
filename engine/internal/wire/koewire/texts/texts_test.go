// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"reflect"
	"testing"
	"time"

	"koecode.ai/engine/internal/testutil/texttest"
	"koecode.ai/engine/internal/wire/koewire"
)

// TestAlertPlanAgentHeld: a generated constructor with text
// arguments fills text from the template with each nested text's English,
// and the Text it builds survives the wire unchanged.
func TestAlertPlanAgentHeld(t *testing.T) {
	got := AlertPlanAgentHeld("Codex", PlanErrorPlanNotFound())
	if got.Code != "alert_plan_agent_held" {
		t.Errorf("code %q", got.Code)
	}
	if want := "Codex is held: That plan no longer exists."; got.Text != want {
		t.Errorf("text %q, want %q", got.Text, want)
	}
	if reason, ok := texttest.Text(got, "reason"); !ok || !reflect.DeepEqual(reason, PlanErrorPlanNotFound()) {
		t.Errorf("reason = %#v, %v", reason, ok)
	}
	if agent, ok := texttest.String(got, "agent"); !ok || agent != "Codex" {
		t.Errorf("agent = %#v, %v", agent, ok)
	}
	if len(got.Args) != 2 {
		t.Errorf("args %#v, want exactly reason and agent", got.Args)
	}
	if PlanErrorPlanNotLaunched().Args != nil {
		t.Error("a code without arguments must leave args absent")
	}

	// Through MessagePack, as RpcError.detail.
	res := koewire.NewRPCError("1", koewire.RPCErrorCodeConflict, "agent held")
	res.Error.Detail = &got
	b, err := koewire.Encode(koewire.NewFrame(res))
	if err != nil {
		t.Fatal(err)
	}
	f, err := koewire.Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	back := f.Msg.(*koewire.RPCResult).Error.Detail
	if back == nil || !reflect.DeepEqual(*back, got) {
		t.Errorf("decoded %#v\nbuilt   %#v", back, got)
	}
}

// TestDurationText: the English fallback of a duration_ms.
func TestDurationText(t *testing.T) {
	for _, tc := range []struct {
		d    time.Duration
		want string
	}{
		{0, "0 ms"},
		{450 * time.Millisecond, "450 ms"},
		{999 * time.Millisecond, "999 ms"},
		{time.Second, "1s"},
		{45*time.Second + 999*time.Millisecond, "45s"},
		{2*time.Minute + 30*time.Second, "2m 30s"},
		{time.Hour + 5*time.Minute, "1h 5m"},
		{27 * time.Hour, "1d 3h"},
		{50*time.Hour + 61*time.Second, "2d 2h 1m 1s"},
		{-90 * time.Second, "-1m 30s"},
		{-5 * time.Millisecond, "-5 ms"},
	} {
		if got := durationText(tc.d.Milliseconds()); got != tc.want {
			t.Errorf("durationText(%v) = %q, want %q", tc.d, got, tc.want)
		}
	}
	if got := durationText(-1 << 63); got == "" || got[0] != '-' {
		t.Errorf("durationText(min int64) = %q", got)
	}
}

// TestTimeText: the English fallback of a time_ms is UTC whatever the
// process's time zone.
func TestTimeText(t *testing.T) {
	ms := time.Date(2026, 11, 13, 10, 5, 0, 0, time.FixedZone("CET", 3600)).UnixMilli()
	if got, want := timeText(ms), "2026-11-13 09:05:00 UTC"; got != want {
		t.Errorf("timeText = %q, want %q", got, want)
	}
	if got, want := timeText(0), "1970-01-01 00:00:00 UTC"; got != want {
		t.Errorf("timeText(0) = %q, want %q", got, want)
	}
}

// TestListText: a text_list is its texts in order, joined with the fixed
// separator; an empty list is empty.
func TestListText(t *testing.T) {
	if got := listText(nil); got != "" {
		t.Errorf("listText(nil) = %q", got)
	}
	if got := listText([]koewire.Text{}); got != "" {
		t.Errorf("listText(empty) = %q", got)
	}
	if got := listText([]koewire.Text{PlanErrorPlanNotLaunched()}); got != "The plan is no longer running." {
		t.Errorf("listText(one) = %q", got)
	}
	got := listText([]koewire.Text{PlanErrorPlanNotFound(), PlanErrorPlanNotLaunched(), PlanErrorNoSteps()})
	if want := "That plan no longer exists., The plan is no longer running., This plan has no steps yet: it can be launched once it has some."; got != want {
		t.Errorf("listText = %q, want %q", got, want)
	}
}
