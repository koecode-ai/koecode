// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"strconv"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/rpctest"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// The colour project.list announces is the one project.create puts on a
// project that names none, one project after another, also once every colour
// of the palette is taken.
func TestKoeWireNextProjectColor(t *testing.T) {
	f := newDispatchFixture(t, script.Script{})
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	seen := map[string]bool{}
	for i := range 2*len(session.ProjectColors) + 1 {
		list := rpctest.Decode[koewire.ProjectListResult](t, a.Call(koewire.MethodProjectList, &koewire.ProjectListParams{}))
		if list.NextColor == nil || *list.NextColor == "" {
			t.Fatalf("project.list announces no colour with %d projects", i)
		}
		created := rpctest.Decode[koewire.ProjectCreateResult](t, a.Call(koewire.MethodProjectCreate,
			&koewire.ProjectCreateParams{Name: "P" + strconv.Itoa(i), RootDirectory: t.TempDir()})).Project
		if created.Color != *list.NextColor {
			t.Fatalf("project %d took %s, announced %s", i+1, created.Color, *list.NextColor)
		}
		if i < len(session.ProjectColors) && seen[created.Color] {
			t.Fatalf("project %d repeats %s with colours free", i+1, created.Color)
		}
		seen[created.Color] = true
	}
}
