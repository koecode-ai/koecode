// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The usage of an ACP agent on a whole engine: fakeacp (as gemini) sends
// usage_update, and a KoeWire client sees the context, the
// window and the cost on the session, with no token counts made up.

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/mcp/catalog"
	"koecode.ai/engine/internal/testutil"
	fakeacp "koecode.ai/engine/internal/testutil/fakeacp/script"
	fcscript "koecode.ai/engine/internal/testutil/fakeclaude/script"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/wire/koewire"
)

// listedUsage is the usage session.list gives c for session id.
func listedUsage(t *testing.T, c *testclient.KoeWire, id string) *koewire.SessionUsage {
	t.Helper()
	res, err := koewire.RPCSessionList.ParseResult(c.Call(koewire.MethodSessionList, &koewire.SessionListParams{}))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range res.Sessions {
		if s.ID == id {
			return s.Usage
		}
	}
	t.Fatalf("session %s not listed", id)
	return nil
}

// TestServeUsageACP: an ACP agent's usage_update gives the
// session the tokens in context, the window and the cost in millionths; a
// later one replaces them; the counts it never tells stay absent.
func TestServeUsageACP(t *testing.T) {
	t.Setenv(catalog.RoleEnv, "")
	update := func(used, size int, cost string) fakeacp.Step {
		raw := `{"sessionUpdate":"usage_update","used":` + strconv.Itoa(used) + `,"size":` + strconv.Itoa(size)
		if cost != "" {
			raw += `,"cost":` + cost
		}
		return fakeacp.Step{Update: json.RawMessage(raw + "}")}
	}
	path := newAgentPath(t)
	path.install(t, "gemini", fakeacp.Script{Turns: []fakeacp.Turn{
		{When: "first", Steps: []fakeacp.Step{{Text: "one"}, update(1200, 200000, `{"amount":0.42,"currency":"USD"}`)}},
		{When: "second", Steps: []fakeacp.Step{{Text: "two"}, update(1500, 200000, "")}},
	}})
	r := startServeAt(t, t.TempDir(), t.TempDir(), fcscript.Script{}, path.hooks)
	c := r.dialKoeWire(t)
	proj := clientJSON[koewire.Project](t, r, "project", "create", "Proyecto", r.cwd)
	s := createSession(t, c, &koewire.SessionCreateParams{ProjectID: proj.ID, Name: ptrTo("gemini-s"), Agent: ptrTo("gemini")})
	waitShow(t, r, s.ID, "ready", func(x koewire.Session) bool { return client.Ready(&x) })

	sendPrompt(t, c, s.ID, "M1", "first")
	var u *koewire.SessionUsage
	testutil.Eventually(t, "the first usage", 20*time.Second, func() bool {
		u = listedUsage(t, c, s.ID)
		return u != nil && u.ContextTokens != nil
	})
	if *u.ContextTokens != 1200 || u.CompactionWindowUsedPercent != nil || u.Cost == nil ||
		u.Cost.AmountMicros != 420000 || u.Cost.Unit != "USD" {
		t.Errorf("usage %+v cost %+v", u, u.Cost)
	}
	if u.InputTokens != nil || u.OutputTokens != nil || u.CacheReadTokens != nil || u.CacheWriteTokens != nil {
		t.Errorf("counts the agent never told: %+v", u)
	}
	waitIdle(t, r, s.ID, "the first turn over")

	sendPrompt(t, c, s.ID, "M2", "second")
	testutil.Eventually(t, "the second usage", 20*time.Second, func() bool {
		u = listedUsage(t, c, s.ID)
		return u != nil && u.ContextTokens != nil && *u.ContextTokens == 1500
	})
	if u.Cost == nil || u.Cost.AmountMicros != 420000 {
		t.Errorf("the cost was lost: %+v", u.Cost)
	}
}
