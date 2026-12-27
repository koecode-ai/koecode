// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tuihooks

import (
	"reflect"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// A profile gives the core its values: the route its restart rule and its
// answers, keeping the session's own; the translator its values in the
// session's folder; and the hooks of its event table as it installs them.
func TestProfile(t *testing.T) {
	answers := Answers{QuestionTool: "Ask"}
	p := &Profile{
		Hooks:       HookInstall{Timeout: 3},
		Events:      []HookSpec{{Name: "Stop"}, {Name: "Later", Since: agentkit.Version("2.0.0")}},
		Restarts:    Restarts{Ends: []string{provider.SourceClear}, Starts: map[string]string{provider.SourceClear: ""}},
		Answers:     answers,
		Translation: Translation{FailureCauses: map[string]provider.ExternalCause{"rate_limit": provider.ExternalUsageLimit}},
	}
	route := p.Route(HookRouteConfig{SessionID: "S1", Cwd: "/s"})
	if route.SessionID != "S1" || route.Cwd != "/s" || !reflect.DeepEqual(route.Restarts, p.Restarts) || route.Answers.QuestionTool != "Ask" {
		t.Errorf("route = %+v", route)
	}
	tr := p.Translator("/s")
	if tr.Cwd != "/s" || !reflect.DeepEqual(tr.RestartEnds, p.Restarts.Ends) || !reflect.DeepEqual(tr.FailureCauses, p.Translation.FailureCauses) {
		t.Errorf("translator = %+v", tr.Translation)
	}
	if other := p.Translator("/t"); other.Cwd != "/t" || tr.Cwd != "/s" {
		t.Error("a translator changed the profile's, or another's, folder")
	}
	hooks, err := p.HookSettings("http://127.0.0.1:1/h", agentkit.Version("1.0.0"))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]HookMatcher{"Stop": {{Hooks: []HookHandler{{Type: "http", URL: "http://127.0.0.1:1/h", Timeout: 3}}}}}
	if !reflect.DeepEqual(hooks, want) {
		t.Errorf("hooks = %+v", hooks)
	}
}
