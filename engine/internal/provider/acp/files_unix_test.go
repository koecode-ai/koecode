// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
)

// TestReadTextFileOnlyRegular: fs/read_text_file of a device (/dev/zero),
// a FIFO nobody writes or a file larger than the limit fails at once, and
// the session goes on: the next read is answered and the turn ends.
func TestReadTextFileOnlyRegular(t *testing.T) {
	read := func(path string) script.Step {
		params, _ := json.Marshal(map[string]any{"path": path})
		return script.Step{Request: &script.Request{Method: "fs/read_text_file", Params: params}}
	}
	r := newRig(t, script.Script{Turns: []script.Turn{{Steps: []script.Step{
		read("/dev/zero"), read("{{cwd}}/fifo"), read("{{cwd}}/big.txt"), read("{{cwd}}/in.txt"), {Text: "done"},
	}}}})
	if err := syscall.Mkfifo(filepath.Join(r.Cwd, "fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Cwd, "in.txt"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	big, err := os.Create(filepath.Join(r.Cwd, "big.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := big.Truncate(maxReadFile + 1); err != nil {
		t.Fatal(err)
	}
	_ = big.Close()
	s := r.mustOpen(provider.SessionConfig{})
	evs := prompt(t, s, "read")
	ans := script.Answers(t, r.log, "fs/read_text_file")
	if len(ans) != 4 {
		t.Fatalf("%d reads answered: %+v", len(ans), ans)
	}
	for i, what := range []string{"/dev/zero", "a FIFO", "a file over the limit"} {
		if ans[i].Error == nil || ans[i].Error.Code != codeInternal {
			t.Errorf("read of %s: %+v", what, ans[i])
		}
	}
	if string(ans[3].Result) != `{"content":"hello\n"}` {
		t.Errorf("read after them: %+v", ans[3])
	}
	if rep := of(evs, provider.EvResponse); len(rep) != 1 || rep[0].Text != "done" {
		t.Errorf("replies %+v", rep)
	}
}
