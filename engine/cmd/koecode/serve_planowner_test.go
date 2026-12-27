// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/plans"
)

// A change of a plan's owner is logged with both kinds, the sessions named
// and who changed it.
func TestPlanOwnerEntry(t *testing.T) {
	c := plans.OwnerChange{PlanID: "p1", Number: 3, Title: "Login", From: plans.SessionOwner("s1"), To: plans.UserOwner,
		By: plans.Actor{Kind: plans.ActorUser, DeviceName: "iPhone"}, Cause: plans.OwnerReassigned, At: time.Now()}
	got := planOwnerEntry(c, func(id string) string { return map[string]string{"s1": "web"}[id] })
	want := autonomy.LogPlanOwnerChange{PlanID: "p1", Plan: "3 · Login", FromKind: "session", From: "s1", FromName: "web",
		ToKind: "user", By: autonomy.PlanOwnerByUser, ByDevice: "iPhone", Cause: string(plans.OwnerReassigned)}
	if got != want {
		t.Fatalf("entry %+v, want %+v", got, want)
	}
}
