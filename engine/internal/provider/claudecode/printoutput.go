// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/platform"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// printOutput collects an agent's stream-json: the log file, the `result`
// and `system/init` lines, the tool calls pending (meanwhile the agent
// waits for its own commands, which Bash's timeout bounds, not for the
// model), its last commands and the SendMessage calls delivered.
type printOutput struct {
	clock platform.Clock

	mu          sync.Mutex
	log         *os.File
	finished    bool
	result      map[string]any
	totals      provider.PrintExit
	hasDuration bool
	turnEnd     func(bool)
	initModel   string
	lastEventAt time.Duration
	pending     map[string]bool
	pendingMsgs map[string]bool
	commands    []string
	sent        int
	// streamed: the CLI wrote at least one stream-json event, so it took
	// its arguments.
	streamed bool
	// stderr is the end of what the agent wrote there, for the failure's
	// detail.
	stderr agentkit.Tail
	// subscription receives the rate_limit_event lines' reports
	// (PrintJob.Subscription); nil drops them.
	subscription func(provider.SubscriptionReport)
	// apiError is the API error code of the turn in progress's synthetic
	// assistant message ("" when none); resultAPIError is the last ended
	// turn's. rejectedUntil is the reset of the rate limit that last
	// refused a turn, zero when the last rate_limit_event refused none
	// (apierror.go).
	apiError, resultAPIError string
	rejectedUntil            time.Time
	// retrying is the cause of the retry the last event announced
	// (system/api_retry), "" when it announced none.
	retrying provider.ExternalCause
}

func newPrintOutput(logFile string, clock platform.Clock) *printOutput {
	o := &printOutput{clock: clock, lastEventAt: clock.Awake(), pending: map[string]bool{}, pendingMsgs: map[string]bool{}}
	if logFile != "" {
		if err := os.MkdirAll(filepath.Dir(logFile), 0o700); err == nil {
			o.log, _ = os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		}
	}
	return o
}

// maxLine bounds a stream-json line (a tool result may carry a whole file).
const maxLine = 64 << 20

func (o *printOutput) readStdout(r io.Reader) {
	br := bufio.NewReaderSize(r, 64<<10)
	var line []byte
	for {
		chunk, err := br.ReadSlice('\n')
		o.write(chunk)
		if len(line)+len(chunk) <= maxLine {
			line = append(line, chunk...)
		}
		if err == bufio.ErrBufferFull {
			continue
		}
		if len(line) > 0 {
			o.parse(line)
			line = line[:0]
		}
		if err != nil {
			return
		}
	}
}

func (o *printOutput) write(b []byte) {
	if len(b) == 0 {
		return
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.log != nil && !o.finished {
		_, _ = o.log.Write(b)
	}
}

// closeLog closes the log once the agent's output was read; what comes
// after is not recorded.
func (o *printOutput) closeLog() {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.finished {
		return
	}
	o.finished = true
	if o.log != nil {
		_ = o.log.Close()
	}
}

// streamLine is the part of a stream-json line the runner reads; its
// message is a transcript's (transcriptline.go).
type streamLine struct {
	Type    string        `json:"type"`
	Subtype string        `json:"subtype"`
	Model   string        `json:"model"`
	Message transcriptMsg `json:"message"`
	// Error is an assistant message's API error code (a string), or other
	// lines' own error, which the runner does not read.
	Error json.RawMessage `json:"error"`
}

// parse reads one line. Every event is the agent's output for the stall
// watch; non-JSON noise (the interactive login shell's) is skipped.
func (o *printOutput) parse(line []byte) {
	if len(line) <= 20 {
		return
	}
	var ev streamLine
	if json.Unmarshal(line, &ev) != nil || ev.Type == "" {
		return
	}
	// A follow-up may write to a pipe. Keep the stall watch independent
	// of that write.
	var result map[string]any
	if ev.Type == "result" && json.Unmarshal(line, &result) == nil && o.turnEnd != nil {
		defer o.turnEnd(result["subtype"] == "success" && result["is_error"] != true)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.finished {
		return
	}
	o.lastEventAt = o.clock.Awake()
	o.streamed = true
	o.retrying = ""
	switch ev.Type {
	case "result":
		if result != nil {
			o.result = result
			o.addResult(result)
		}
		o.resultAPIError, o.apiError = o.apiError, ""
	case "system":
		switch ev.Subtype {
		case "init":
			o.initModel = ev.Model
		case "api_retry":
			o.retrying = apiRetryCause(line)
		}
	case "assistant":
		o.toolCalls(ev.Message.Content.blocks)
		var code string
		if json.Unmarshal(ev.Error, &code) == nil && code != "" {
			o.apiError = code
		}
	case "user":
		o.toolResults(ev.Message.Content.userParts())
	case "rate_limit_event":
		if r := rateLimitEvent(line); r != nil && o.subscription != nil {
			o.subscription(*r)
		}
		if until, ok := rateLimitRejected(line); ok {
			o.rejectedUntil = until
		}
	}
}

// toolCalls records an assistant message's tool calls as pending, and its
// last commands. o.mu is held.
func (o *printOutput) toolCalls(blocks []contentBlock) {
	for i, b := range blocks {
		if b.Type != "tool_use" {
			continue
		}
		id := b.ID
		if id == "" {
			id = fmt.Sprintf("anon-%d-%d", len(o.commands), i)
		}
		o.pending[id] = true
		if b.Name == sendMessageToolName {
			o.pendingMsgs[id] = true
		}
		o.commands = append(o.commands, describeCall(b.Name, b.Input))
	}
	if len(o.commands) > 5 {
		o.commands = append([]string(nil), o.commands[len(o.commands)-5:]...)
	}
}

// toolResults ends the pending calls a user message answers, and counts
// the messages SendMessage delivered. o.mu is held.
func (o *printOutput) toolResults(parts []userPart) {
	for _, p := range parts {
		r := p.result
		if r == nil || r.toolUseID == "" {
			continue
		}
		delete(o.pending, r.toolUseID)
		if o.pendingMsgs[r.toolUseID] {
			delete(o.pendingMsgs, r.toolUseID)
			if !r.isError && delivered(r.text) {
				o.sent++
			}
		}
	}
}

// exit is the agent's PrintExit: the usage of the `result` line (cached and
// cache-creation tokens count as input: they are what the agent read), the
// init model, and a failure when it reported an error, exited non-zero or
// never wrote a result. A CLI that exited non-zero rejecting its arguments,
// before writing any event, cannot run (CannotRun); a failure of the model's
// service or of the network, by the CLI's structured fields (printFailure),
// is External; any other failure, with or without a reason, is the agent's
// own. A stop (time limit, stall, cancel) is the core's: its reason replaces
// this failure. now dates a usage limit's reset.
func (o *printOutput) exit(elapsed time.Duration, status int, now time.Time) provider.PrintExit {
	o.mu.Lock()
	defer o.mu.Unlock()
	res := o.result
	usage := o.totals.Usage
	if !o.hasDuration {
		usage.WallClockMs = elapsed.Milliseconds()
	}
	if o.initModel != "" {
		usage.Models = []string{o.initModel}
	}
	exit := provider.PrintExit{
		Usage:        usage,
		Tokens:       o.totals.Tokens,
		LastCommands: slices.Clone(o.commands),
		MessagesSent: o.sent,
	}
	text, _ := res["result"].(string)
	exit.ResultText = text
	var failure string
	if isErr, _ := res["is_error"].(bool); res == nil || isErr || status != 0 {
		detail := text
		if detail == "" {
			detail = o.stderr.Last(stderrDetail)
		}
		code := status
		if code < 0 {
			code = -code // killed by a signal: Foundation's terminationStatus
		}
		failure = fmt.Sprintf("agent exited with status %d", code)
		if detail != "" {
			failure += ": " + ids.Clip(detail, 500)
		}
		if line := o.rejectedArguments(status); line != "" {
			// It never reached the service: the argument error wins over
			// any service words in the rest of its stderr.
			exit.CannotRun = &provider.CannotRunError{Agent: Name, Text: line}
		} else {
			exit.Cause, exit.RetryAt = printFailure(res, o.resultAPIError, o.rejectedUntil, now)
			exit.External = exit.Cause != ""
		}
	}
	exit.Failure = failure
	return exit
}

// argumentWords are, in lower case, Claude Code's own words for arguments
// it rejects besides its parser's (provider.ArgumentWords): «Error: When
// using --print, --output-format=stream-json requires --verbose». The CLI
// writes them on stderr before any stream-json, so no structured field
// tells them: a dependency on its words, of its arguments only, never of a
// failure of its service.
var argumentWords = []*regexp.Regexp{
	regexp.MustCompile(`^error: when using --`),
	regexp.MustCompile(`^error: .*\brequires --`),
}

// rejectedArguments is the CLI's line rejecting its arguments, when it
// exited non-zero (status) with it before writing any event; "". o.mu is
// held.
func (o *printOutput) rejectedArguments(status int) string {
	if status == 0 || o.streamed {
		return ""
	}
	return provider.RejectedArguments(o.stderr.String(), argumentWords...)
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}

// stderrDetail is how much of the end of the agent's stderr a failure
// with no result text reports (before ids.Clip).
const stderrDetail = 2000

// delivered: a refused delivery may come back as {"success":false} in the
// result's text rather than as an error result.
func delivered(text string) bool {
	return !strings.Contains(strings.ReplaceAll(text, " ", ""), `"success":false`)
}

// describeCall is one line of a tool call: its name and its command, path,
// pattern or url.
func describeCall(name string, raw json.RawMessage) string {
	if name == "" {
		name = "?"
	}
	var input map[string]any
	_ = json.Unmarshal(raw, &input)
	var detail string
	for _, k := range []string{"command", "file_path", "pattern", "url"} {
		if s, ok := input[k].(string); ok {
			detail = s
			break
		}
	}
	detail = strings.ReplaceAll(detail, "\n", " ")
	if detail == "" {
		return name
	}
	return name + ": " + ids.Clip(detail, 200)
}

func (o *printOutput) addResult(res map[string]any) {
	usage := &o.totals.Usage
	tokens, _ := res["usage"].(map[string]any)
	count := func(k string) int64 { return int64(num(tokens[k])) }
	if d, ok := res["duration_ms"].(float64); ok {
		o.hasDuration = true
		usage.WallClockMs += int64(d)
	}
	usage.Turns += int64(num(res["num_turns"]))
	if tokens != nil {
		split := provider.PrintTokens{
			Input: count("input_tokens"), Output: count("output_tokens"),
			CacheRead: count("cache_read_input_tokens"), CacheWrite: count("cache_creation_input_tokens"),
		}
		for key, c := range map[string]provider.UsageCounts{
			"input_tokens": provider.CountInput, "output_tokens": provider.CountOutput,
			"cache_read_input_tokens": provider.CountCacheRead, "cache_creation_input_tokens": provider.CountCacheWrite,
		} {
			if _, told := tokens[key]; !told {
				split.Unknown |= c
			}
		}
		o.totals.AddTokens(split)
	}
	if c, ok := res["total_cost_usd"].(float64); ok {
		micro := int64(math.Round(c * 1e6))
		if usage.CostMicroUsd == nil {
			usage.CostMicroUsd = new(int64)
		}
		*usage.CostMicroUsd += micro
	}

}
