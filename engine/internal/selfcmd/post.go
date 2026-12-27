// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package selfcmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"koecode.ai/engine/internal/term"
)

// Claude Code pipes JSON to its statusLine command on every refresh and to
// a command hook on its event (code.claude.com/docs/en/statusline, /hooks).
// The engine's --settings make both `koecode statusline` and `koecode
// hook`, which POST that JSON to the session's route on the engine's hook
// server, on the loopback, and never fail the agent: an engine that does
// not answer costs the agent the POST's limit, and nothing else.

const (
	statusLineName = "statusline"
	hookName       = "hook"
)

const (
	// connectTimeout bounds the connection to the hook server.
	connectTimeout = time.Second
	// StatusLineTimeout bounds the POST of the status line's data.
	StatusLineTimeout = 2 * time.Second
	// HookTimeout bounds the POST of a command hook's event, as the
	// hook's own timeout does.
	HookTimeout = 5 * time.Second
	// maxInput bounds what is read of the agent's JSON.
	maxInput = 8 << 20
)

// StatusLineCommand is the statusLine command, for the agent's shell
// (term.QuotedLine), that POSTs the data to url and runs then, the user's
// own statusLine ("" for none), with the same data. Where a line cannot
// quote then as one word (Windows: term.QuotesAnyWord), the agent's shell
// runs it itself, after a pipe that feeds it the data (--echo), as it
// would have run it without KoeCode.
func StatusLineCommand(url, then string) (string, error) {
	argv := []string{statusLineName, "--url", url}
	switch {
	case strings.TrimSpace(then) == "":
		return commandLine(argv)
	case term.QuotesAnyWord:
		return commandLine(append(argv, "--then", then))
	}
	line, err := commandLine(append(argv, "--echo"))
	if err != nil {
		return "", err
	}
	return line + " | " + then, nil
}

// HookCommand is a command hook, for the agent's shell, that POSTs the
// event to url.
func HookCommand(url string) (string, error) {
	return commandLine([]string{hookName, "--url", url})
}

// ReplyHookCommand returns the successful hook response to the agent.
func ReplyHookCommand(url string) (string, error) {
	return commandLine([]string{hookName, "--url", url, "--reply"})
}

// commandLine is the command line running the engine's binary with argv
// (term.CommandWord names it; on Windows its folder must be first on the
// agent's PATH: EnginePathDir).
func commandLine(argv []string) (string, error) {
	self, err := Path()
	if err != nil {
		return "", err
	}
	word, _ := term.CommandWord(self)
	return term.QuotedLine(append([]string{word}, argv...))
}

// runStatusLine is `koecode statusline --url <url> [--then <command> |
// --echo]`: it reads the data once, POSTs it to url and runs the command
// with it at the same time, and ends when both did: what the command
// prints, and its exit code, are the status line's. With --echo it writes
// the data to stdout instead, for the user's command after a pipe. With
// neither it prints nothing.
func runStatusLine(args []string, stdio Stdio) int {
	fs := flag.NewFlagSet(statusLineName, flag.ContinueOnError)
	fs.SetOutput(stdio.Err)
	url := fs.String("url", "", "where the data is POSTed")
	then := fs.String("then", "", "the user's statusLine, run with the same data")
	echo := fs.Bool("echo", false, "write the data to stdout, for the user's statusLine after a pipe")
	if fs.Parse(args) != nil || *url == "" || fs.NArg() != 0 || (*echo && *then != "") {
		return 2
	}
	data, err := io.ReadAll(io.LimitReader(stdio.In, maxInput))
	if err != nil {
		fmt.Fprintln(stdio.Err, "koecode statusline:", err)
	}
	var wg sync.WaitGroup
	wg.Go(func() { _ = post(*url, data, StatusLineTimeout, io.Discard) })
	code := 0
	switch {
	case *echo:
		_, _ = stdio.Out.Write(asciiJSON(data))
	case strings.TrimSpace(*then) != "":
		code = runLine(*then, data, stdio)
	}
	wg.Wait()
	return code
}

// runHook is `koecode hook --url <url> [--reply]`: it POSTs the event it reads to
// url. Only --reply writes a successful response to stdout.
func runHook(args []string, stdio Stdio) int {
	fs := flag.NewFlagSet(hookName, flag.ContinueOnError)
	fs.SetOutput(stdio.Err)
	url := fs.String("url", "", "where the event is POSTed")
	reply := fs.Bool("reply", false, "write the response to stdout")
	if fs.Parse(args) != nil || *url == "" || fs.NArg() != 0 {
		return 2
	}
	data, err := io.ReadAll(io.LimitReader(stdio.In, maxInput))
	if err == nil {
		out := io.Discard
		if *reply {
			out = stdio.Out
		}
		_ = post(*url, data, HookTimeout, out)
	}
	return 0
}

// runLine runs line as the agent would have (term.CommandLine), with
// data on its stdin and its output on stdio's, and returns its exit code:
// 127 when it cannot start.
func runLine(line string, data []byte, stdio Stdio) int {
	spec := term.CommandLine(line)
	if spec.Path == "" {
		fmt.Fprintln(stdio.Err, "koecode statusline: no shell for a command line on this system")
		return 127
	}
	cmd := exec.Command(spec.Path, spec.Args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(data), stdio.Out, stdio.Err
	err := cmd.Run()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode()
	}
	fmt.Fprintln(stdio.Err, "koecode statusline:", err)
	return 127
}

// post POSTs data as JSON to url within limit.
func post(url string, data []byte, limit time.Duration, out io.Writer) error {
	ctx, cancel := context.WithTimeout(context.Background(), limit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: &http.Transport{
		Proxy:       nil,
		DialContext: (&net.Dialer{Timeout: connectTimeout}).DialContext,
	}}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || out == io.Discard {
		_, err = io.Copy(io.Discard, resp.Body)
		return err
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxInput+1))
	if err != nil {
		return err
	}
	if len(body) > maxInput {
		return errors.New("hook response too large")
	}
	_, err = out.Write(body)
	return err
}

// asciiJSON is data with every character beyond ASCII written as a JSON
// escape (\uXXXX, a surrogate pair beyond U+FFFF) when data is JSON, which
// means the same: Windows PowerShell 5.1 passes a pipe between two
// programs through its own text encoding, ASCII by default, and would
// turn those characters into «?». Anything else is returned as it is.
func asciiJSON(data []byte) []byte {
	if !json.Valid(data) {
		return data
	}
	var b bytes.Buffer
	b.Grow(len(data))
	for _, r := range string(data) {
		switch {
		case r < utf8.RuneSelf:
			b.WriteRune(r)
		case r > 0xFFFF:
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&b, "\\u%04x\\u%04x", hi, lo)
		default:
			fmt.Fprintf(&b, "\\u%04x", r)
		}
	}
	return b.Bytes()
}
