// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package term

import (
	"io"
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"

	"koecode.ai/engine/internal/platform"
)

// A hint must reach the viewer with its intensity intact. Only the hint
// should disappear from the draft reader, even next to bright black text.
func TestConsoleFaint(t *testing.T) {
	const line = "draft\x1b[2mhint\x1b[0;90mgray\x1b[0mend"
	if os.Getenv("KOECODE_TEST_FAINT") == "1" {
		h := windows.Handle(os.Stdout.Fd())
		var info windows.ConsoleScreenBufferInfo
		if err := windows.GetConsoleScreenBufferInfo(h, &info); err != nil {
			t.Fatal(err)
		}
		if info.Size.X != 93 || info.Size.Y != 29 {
			t.Fatalf("console size: %v", info.Size)
		}
		var mode uint32
		if err := windows.GetConsoleMode(h, &mode); err != nil {
			t.Fatal(err)
		}
		if err := windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING); err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(os.Stdout, line); err != nil {
			t.Fatal(err)
		}
		os.Exit(0)
	}

	c, err := platform.NewConsole(80, 24)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err := c.Resize(93, 29); err != nil {
		t.Fatal(err)
	}
	output := make(chan []byte, 1)
	go func() {
		data, _ := io.ReadAll(c)
		output <- data
	}()
	cmd := exec.Command(os.Args[0], "-test.run=^TestConsoleFaint$")
	cmd.Env = append(os.Environ(), "KOECODE_TEST_FAINT=1")
	_, err = platform.StartTree(cmd, platform.TreeSpec{Terminal: true, Console: c}, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = cmd.Wait()
	c.Hangup()
	data := <-output
	t.Logf("wrote %q, read %q", line, data)
	if err != nil {
		t.Fatal(err)
	}
	s := newScreen(93, 29, DefaultScrollback, nil)
	s.write(data)
	if got, want := s.text()[0], "draft    grayend"; got != want {
		t.Fatalf("read %q, want %q", got, want)
	}
}
