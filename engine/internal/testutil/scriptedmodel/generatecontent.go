// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package scriptedmodel

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// GenerateContent is Google's Gemini API (`POST
// /v1beta/models/<model>:streamGenerateContent?alt=sse`, and
// `:generateContent` without streaming): what Gemini CLI speaks to the
// endpoint of GOOGLE_GEMINI_BASE_URL. `:countTokens` answers a fixed
// count.
var GenerateContent Wire = generateContent{}

type generateContent struct{}

// geminiPart is one part of a content: a text, a function call or a
// function's response.
type geminiPart struct {
	Text             string          `json:"text"`
	Thought          bool            `json:"thought"`
	FunctionCall     json.RawMessage `json:"functionCall"`
	FunctionResponse json.RawMessage `json:"functionResponse"`
}

type geminiContent struct {
	Role  string       `json:"role"`
	Parts []geminiPart `json:"parts"`
}

// prompt reports whether the content is the user's prompt, a user content
// with no function response (a tool's output is a user content too), and
// its text, without thoughts.
func (c geminiContent) prompt() (bool, string) {
	user := c.Role == "user"
	var b strings.Builder
	for _, p := range c.Parts {
		if len(p.FunctionResponse) > 0 {
			user = false
		}
		if !p.Thought {
			b.WriteString(p.Text)
		}
	}
	return user, b.String()
}

func (generateContent) decode(w http.ResponseWriter, r *http.Request) (request, bool) {
	_, method, _ := strings.Cut(r.URL.Path, ":")
	if r.Method != http.MethodPost {
		http.NotFound(w, r)
		return request{}, false
	}
	switch method {
	case "countTokens":
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"totalTokens":1200}`))
		return request{}, false
	case "streamGenerateContent", "generateContent":
	default:
		http.NotFound(w, r)
		return request{}, false
	}
	var req struct {
		Contents         []geminiContent `json:"contents"`
		GenerationConfig struct {
			ResponseMimeType string `json:"responseMimeType"`
		} `json:"generationConfig"`
		Tools []struct {
			FunctionDeclarations []struct {
				Name string `json:"name"`
			} `json:"functionDeclarations"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return request{}, false
	}
	var tools []string
	for _, t := range req.Tools {
		for _, f := range t.FunctionDeclarations {
			tools = append(tools, f.Name)
		}
	}
	last := geminiContent{}
	if n := len(req.Contents); n > 0 {
		last = req.Contents[n-1]
	}
	user, text := last.prompt()
	parts, texts := make([]part, len(req.Contents)), make([]string, len(req.Contents))
	for i, c := range req.Contents {
		if prompt, t := c.prompt(); prompt {
			parts[i], texts[i] = partPrompt, t
		} else if c.Role == "user" {
			parts[i] = partOutput
		}
	}
	prompt, round := turnOf(parts, texts)
	return request{user: user, text: text, prompt: prompt, round: round, tools: tools, toolsKnown: true, stream: method == "streamGenerateContent", log: func(call int) string {
		kind := last.Role
		if last.Role == "user" && !user {
			kind = "function_response"
		}
		return fmt.Sprintf("call %d: %s %s mime %q last %s %.300q tools %v", call, r.URL.Path, method, req.GenerationConfig.ResponseMimeType, kind, text, tools)
	}}, true
}

func (generateContent) stream(w http.ResponseWriter, req request, call int, a Answer) {
	usage := map[string]any{"promptTokenCount": 1200, "candidatesTokenCount": 30, "totalTokenCount": 1230}
	response := func(parts []any, finish string) map[string]any {
		cand := map[string]any{"content": map[string]any{"role": "model", "parts": parts}, "index": 0}
		if finish != "" {
			cand["finishReason"] = finish
		}
		return map[string]any{"candidates": []any{cand}, "usageMetadata": usage, "modelVersion": "scripted",
			"responseId": fmt.Sprintf("scripted_%d", call)}
	}
	var parts []any
	if len(a.Calls) > 0 {
		for i, c := range a.Calls {
			args := c.Args
			if args == nil {
				args = map[string]any{}
			}
			parts = append(parts, map[string]any{"functionCall": map[string]any{
				"id": fmt.Sprintf("call_%d_%d", call, i), "name": c.Name, "args": args,
			}})
		}
	}
	if !req.stream {
		var text []any
		if len(a.Calls) == 0 {
			text = []any{map[string]any{"text": strings.Join(a.Chunks, "")}}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(response(append(parts, text...), "STOP"))
		return
	}
	startStream(w)
	if len(a.Calls) > 0 {
		sendData(w, response(parts, "STOP"))
		return
	}
	for i, c := range a.Chunks {
		if a.Pause > 0 {
			time.Sleep(a.Pause)
		}
		finish := ""
		if i == len(a.Chunks)-1 {
			finish = "STOP"
		}
		if !sendData(w, response([]any{map[string]any{"text": c}}, finish)) {
			return
		}
	}
}
