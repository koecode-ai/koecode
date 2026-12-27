// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// `koecode client rpc <method> [<params>]`: any KoeWire method, with its params
// as a JSON object, and its result as JSON. Scripts drive with it the
// methods the client has no subcommand for (plan.*).

import (
	"encoding/json"
	"fmt"
	"io"
	"math"

	"koecode.ai/engine/internal/wire/koewire"
)

func clientRPC(cc *cliRun, args []string) int {
	fs := cc.flags("rpc")
	pos, ok := cc.parse(fs, args, 1, 2)
	if !ok {
		return 2
	}
	method := pos[0]
	info, known := koewire.Methods[method]
	if !known {
		fmt.Fprintln(cc.env.stderr, "error: unknown KoeWire method", method)
		return 2
	}
	var params map[string]any
	if len(pos) == 2 {
		if err := json.Unmarshal([]byte(pos[1]), &params); err != nil {
			fmt.Fprintln(cc.env.stderr, "error: the params are not a JSON object:", err)
			return 2
		}
		params = wholeNumbers(params).(map[string]any)
	}
	ctx, cancel := cc.context(clientTimeout)
	defer cancel()
	var caps []koewire.Capability
	if info.Capability != "" {
		// The client announces the area the method belongs to.
		caps = append(caps, info.Capability)
	}
	conn, err := cc.connect(ctx, caps...)
	if err != nil {
		return cc.fail(err)
	}
	defer conn.Close()
	res, err := conn.RPC(ctx, method, params)
	if err != nil {
		return cc.fail(err)
	}
	if res.Error != nil {
		return cc.fail(res.Error)
	}
	result := res.Result
	if result == nil {
		result = map[string]any{}
	}
	// The result is JSON either way: there is no human form of any
	// method's answer.
	return cc.output(result, func(w io.Writer) {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
	})
}

// wholeNumbers turns the JSON numbers without a fraction into int64, as the
// KoeWire params want their integers (JSON decodes every number as float64).
func wholeNumbers(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, e := range x {
			x[k] = wholeNumbers(e)
		}
	case []any:
		for i, e := range x {
			x[i] = wholeNumbers(e)
		}
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1<<53 {
			return int64(x)
		}
	}
	return v
}
