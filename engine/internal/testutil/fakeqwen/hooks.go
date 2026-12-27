// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/testutil/fakekit"
	"koecode.ai/engine/internal/testutil/fakeqwen/recordings"
	"koecode.ai/engine/internal/testutil/recfile"
)

// hookDef is one hook of the system defaults file.
type hookDef struct {
	Type    string `json:"type"`
	URL     string `json:"url"`
	Command string `json:"command"`
}

// hooks are the hooks of the system defaults file, by event, as the CLI
// reads them from $QWEN_CODE_SYSTEM_DEFAULTS_PATH: none when it is unset.
type hooks map[string][]hookDef

func readHooks() (hooks, error) {
	out := hooks{}
	path := os.Getenv(defaultsVar)
	if path == "" {
		return out, nil
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var s struct {
		Hooks map[string][]struct {
			Hooks []hookDef `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, err
	}
	for name, ms := range s.Hooks {
		for _, m := range ms {
			out[name] = append(out[name], m.Hooks...)
		}
	}
	return out, nil
}

// url is the URL of the HTTP hooks, "" when there is none.
func (h hooks) url() string {
	for _, defs := range h {
		for _, d := range defs {
			if d.Type == "http" {
				return d.URL
			}
		}
	}
	return ""
}

// fire posts body to every HTTP hook of event name, as the CLI does, and
// logs each answer. The CLI's command hooks (an administrator's) are not
// run: a replay has none to play.
func (h hooks) fire(log *logger, name string, body []byte) {
	for _, d := range h[name] {
		if d.Type != "http" {
			log.printf("hook %s (%s) not run", name, d.Type)
			continue
		}
		status, answer, err := fakekit.PostHook(d.URL, body)
		if err != nil {
			log.printf("hook %s: %v", name, err)
			continue
		}
		log.printf("hook %s -> %d %s", name, status, bytes.TrimSpace(answer))
	}
}

// values fill in a recording's placeholders with this run's.
type values struct {
	rep *strings.Replacer
	ids func(n int) string
}

// newValues are the placeholders' values of a replay: the conversation,
// the project, the folder of the session's files, the hooks' URL and the
// engine's MCP server's command; the folders of the CLI after its home
// and its executable; a new id for each recorded one.
func newValues(session, dir, files, hookURL, mcp string) values {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	r := recfile.Placeholders(
		recordings.Session, session,
		recordings.Dir, dir,
		recordings.Home, home,
		recordings.Root, filepath.Dir(dir),
		recordings.Files, files,
		recordings.HookURL, hookURL,
		recordings.ModelURL, "http://127.0.0.1:0/v1",
		recordings.KoeCodeMCP, mcp,
		recordings.Install, filepath.Dir(exe),
		recordings.Project, recordings.ProjectName(dir),
		recordings.Hash, "0000000000000000",
		recordings.Date, time.Now().Format("Monday, January 2, 2006"),
	)
	return values{rep: r, ids: recfile.NewIDs(ids.UUID)}
}

func (v values) expand(b []byte) []byte {
	return []byte(recfile.Expand(v.rep.Replace(string(b)), func() string {
		return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}, v.ids))
}
