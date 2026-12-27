// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/sessionstates"
)

// What the session tools say a session is doing or waits for, for every
// combination of its state (sessionstates): a change in a row is a change
// the user sees in list_sessions, the overview or a Koe summary.
//
// The first table is the classifier's (sessionstates.Classified): its
// inputs, each wait with its source, give state, waiting_for (kind,
// signal and a block's reason), Idle, BusyReason and attention_reason. The second reads Sessions without classified
// fields (an older engine's, sessionstates.All), every source unknown.
func TestClassifyGolden(t *testing.T) {
	var b strings.Builder
	b.WriteString("# classified: state | waiting_for | Idle | BusyReason | attentionReason\n")
	for _, c := range sessionstates.Classified() {
		wait := "-"
		if w := c.Session.WaitingFor; w != nil {
			wait = string(w.Kind) + "/" + string(w.Signal)
			if w.Reason != nil {
				wait += "/" + string(*w.Reason)
			}
		}
		if got := session.StateName(c.Session); c.Session.State == nil || got != string(*c.Session.State) {
			t.Errorf("%s: StateName %q, state %v", c.Name, got, c.Session.State)
		}
		fmt.Fprintf(&b, "%s: %s | %s | %t | %s | %s\n", c.Name, session.StateName(c.Session), wait,
			session.Idle(c.Session), session.BusyReason(c.Session), attentionReason(c.Session))
	}
	b.WriteString("\n# unclassified: session.StateName | attentionReason\n")
	for _, c := range sessionstates.All() {
		fmt.Fprintf(&b, "%s: %s | %s\n", c.Name, session.StateName(c.Session), attentionReason(c.Session))
	}
	testutil.Golden(t, filepath.Join("testdata", "golden", "classify.golden"), b.String())
}
