// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"koecode.ai/engine/internal/domain/processes"
	"koecode.ai/engine/internal/testutil"
	"koecode.ai/engine/internal/testutil/testclient"
	"koecode.ai/engine/internal/testutil/testshell"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// What is typed into a process that does not read its input is dropped once
// its queue is full, and the typist is told: terminal.in has no answer, so
// the engine sends an engine.notice.
func TestTerminalInputQueueFull(t *testing.T) {
	f, projID := processFixture(t)
	a := testclient.ConnectKoeWire(t, f.dialLocal(t), true)
	deaf := call(t, a, koewire.RPCProcessDefine, &koewire.ProcessDefineParams{ProjectID: projID, Name: "Sordo",
		Command: testshell.Line("stty raw -echo; echo listo; sleep 60", "echo listo; sleep 60")}).Process
	call(t, a, koewire.RPCProcessStart, &koewire.ProcessStartParams{ProjectID: projID, ProcessID: deaf.ID})
	testutil.Eventually(t, "the output listo", 10*time.Second, func() bool {
		out := call(t, a, koewire.RPCProcessOutput, &koewire.ProcessOutputParams{ProjectID: projID, ProcessID: deaf.ID})
		return slices.Contains(out.Lines, "listo")
	})
	want := texts.TerminalInputFull()
	chunk := strings.Repeat("x", 64<<10)

	// 8 MiB, twice the queue and more than the PTY holds.
	for range 128 {
		a.SendKoeWire(&koewire.TerminalIn{SessionID: deaf.ID, Slot: processes.TerminalSlot, Data: []byte(chunk)})
	}
	for {
		fr, _, err := a.Frame(ctxT(t))
		if err != nil {
			t.Fatalf("no engine.notice: %v", err)
		}
		if n, ok := fr.Msg.(*koewire.EngineNotice); ok {
			if n.Level != koewire.EngineNoticeLevelError || !reflect.DeepEqual(n.Message, want) || n.SessionID != nil {
				t.Errorf("notice %+v", n)
			}
			break
		}
	}

}
