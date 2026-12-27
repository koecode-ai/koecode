// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"koecode.ai/engine/internal/testutil/fakeclaude/script"
)

// hasStreamInput covers both control requests and plan conversations.
func hasStreamInput(args []string) bool {
	for i := 0; i+1 < len(args); i++ {
		if args[i] == "--input-format" && args[i+1] == "stream-json" {
			return true
		}
	}
	return false
}

// runControl answers the control protocol's initialize requests on stdin
// with the script's Control models, until stdin ends.
func runControl(args []string) int {
	cs := headless(args).Control
	if cs == nil {
		cs = &script.ControlScript{}
	}
	if cs.Fail {
		fmt.Fprintln(os.Stderr, "fakeclaude: control protocol failed")
		return 1
	}
	if cs.Noise != "" {
		os.Stdout.WriteString(cs.Noise + "\n")
	}
	if cs.Hang {
		signal.Ignore(syscall.SIGHUP)
		hang()
	}
	models := cs.Models
	if models == nil {
		models = script.DefaultModels
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for in.Scan() {
		var req struct {
			Type      string `json:"type"`
			RequestID string `json:"request_id"`
			Request   struct {
				Subtype string `json:"subtype"`
			} `json:"request"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil || req.Type != "control_request" || req.Request.Subtype != "initialize" {
			continue
		}
		b, _ := json.Marshal(map[string]any{
			"type": "control_response",
			"response": map[string]any{
				"subtype":    "success",
				"request_id": req.RequestID,
				"response": map[string]any{
					"commands": []any{},
					"models":   models,
				},
			},
		})
		os.Stdout.Write(append(b, '\n'))
	}
	return 0
}
