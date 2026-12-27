// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The subcommands of `koecode client` that work on projects and sessions:
// list and create them, send a prompt, answer a permission or a question,
// one-call actions on a session (cancel, close, restart, clear) and its
// chat's history.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"koecode.ai/engine/internal/client"
	"koecode.ai/engine/internal/wire/koewire"
)

func clientSessions(cc *cliRun, args []string) int {
	fs := cc.flags("sessions")
	if _, ok := cc.parse(fs, args, 0, 0); !ok {
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		list, err := conn.Sessions(ctx)
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(list, func(w io.Writer) {
			if len(list) == 0 {
				fmt.Fprintln(w, "No sessions.")
				return
			}
			projects := map[string]string{}
			if ps, err := conn.Projects(ctx); err == nil {
				for _, p := range ps {
					projects[p.ID] = p.Name
				}
			}
			tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tSTATE\tPROVIDER\tPROJECT\tPATH")
			for _, x := range list {
				fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", x.ID, x.Name, sessionStateText(x), providerText(x), projects[client.Deref(x.ProjectID)], x.Path)
			}
			tw.Flush()
		})
	})
}

func clientProjects(cc *cliRun, args []string) int {
	fs := cc.flags("projects")
	if _, ok := cc.parse(fs, args, 0, 0); !ok {
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		list, err := conn.Projects(ctx)
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(list, func(w io.Writer) {
			if len(list) == 0 {
				fmt.Fprintln(w, "No projects.")
				return
			}
			tw := tabwriter.NewWriter(w, 2, 4, 2, ' ', 0)
			fmt.Fprintln(tw, "ID\tNAME\tPATH")
			for _, p := range list {
				root := ""
				if p.RootDirectory != nil {
					root = *p.RootDirectory
				}
				fmt.Fprintf(tw, "%s\t%s\t%s\n", p.ID, p.Name, root)
			}
			tw.Flush()
		})
	})
}

func clientProject(cc *cliRun, args []string) int {
	fs := cc.flags("project")
	pos, ok := cc.parse(fs, args, 3, 3)
	if !ok {
		return 2
	}
	if pos[0] != "create" {
		fmt.Fprintf(cc.env.stderr, "unknown project command %q (only create)\n", pos[0])
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		p, err := conn.CreateProject(ctx, pos[1], pos[2])
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(p, func(w io.Writer) {
			fmt.Fprintf(w, "Project «%s» created: %s\n", p.Name, p.ID)
		})
	})
}

// exitFolderTrust is session create's exit code when the new session's
// agent waits for the person to trust its folder.
const exitFolderTrust = 3

func clientSession(cc *cliRun, args []string) int {
	fs := cc.flags("session")
	name := fs.String("name", "", "session name")
	cwd := fs.String("cwd", "", "working directory (default: the project's)")
	mode := fs.String("permission-mode", "", "permission mode: default, acceptEdits, plan, bypassPermissions…")
	prov := fs.String("provider", "", "agent provider: claude_code (default), opencode or codex")
	model := fs.String("model", "", "model the agent uses (default: the provider's), e.g. anthropic/claude-haiku-4-5 for opencode or gpt-6-luna for codex")
	noWait := fs.Bool("no-wait", false, "return without waiting for the agent to be ready")
	pos, ok := cc.parse(fs, args, 2, 2)
	if !ok {
		return 2
	}
	switch pos[0] {
	case "create":
	case "show":
		return clientSessionShow(cc, pos[1])
	default:
		fmt.Fprintf(cc.env.stderr, "unknown session command %q (create or show)\n", pos[0])
		return 2
	}
	if *prov != "" && !koewire.AgentProvider(*prov).Known() {
		fmt.Fprintf(cc.env.stderr, "unknown provider %q (claude_code, opencode or codex)\n", *prov)
		return 2
	}
	return cc.withEngine(clientTimeout, func(ctx context.Context, conn *client.Conn) int {
		proj, err := conn.ResolveProject(ctx, pos[1])
		if err != nil {
			return cc.fail(err)
		}
		p := koewire.SessionCreateParams{ProjectID: proj.ID}
		if *name != "" {
			p.Name = name
		}
		if *cwd != "" {
			p.Cwd = cwd
		}
		if *mode != "" {
			m := koewire.PermissionMode(*mode)
			p.PermissionMode = &m
		}
		if *prov != "" {
			k := koewire.AgentProvider(*prov)
			p.Provider = &k
		}
		if *model != "" {
			p.Model = model
		}
		s, err := conn.CreateSession(ctx, p, !*noWait)
		var trust *client.FolderTrustError
		if errors.As(err, &trust) {
			// Created and running, but a person must trust the folder
			// first: the session is printed, the hint goes to stderr and
			// the exit code is 3.
			fmt.Fprintln(cc.env.stderr, err)
			if code := cc.output(s, func(w io.Writer) {
				fmt.Fprintf(w, "Session «%s» created: %s (waiting for folder trust)\n", s.Name, s.ID)
			}); code != 0 {
				return code
			}
			return exitFolderTrust
		}
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(s, func(w io.Writer) {
			state := "starting"
			if !*noWait {
				state = "ready"
			}
			fmt.Fprintf(w, "Session «%s» created: %s (%s)\n", s.Name, s.ID, state)
			if s.Provider != nil && *s.Provider != koewire.AgentProviderClaudeCode {
				fmt.Fprintf(w, "Provider: %s\n", providerText(s))
			}
		})
	})
}

// clientSessionShow is `session show <session>`: the session's provider,
// model and what its agent supports (provider_capabilities), so a script
// knows what to hide before using it.
func clientSessionShow(cc *cliRun, ref string) int {
	return cc.withSession(clientTimeout, ref, func(ctx context.Context, conn *client.Conn, s koewire.Session) int {
		return cc.output(s, func(w io.Writer) {
			fmt.Fprintf(w, "Session «%s» (%s)\n", s.Name, s.ID)
			fmt.Fprintf(w, "State: %s\n", sessionStateText(s))
			fmt.Fprintf(w, "Path: %s\n", s.FullPath)
			if s.Provider == nil {
				return
			}
			fmt.Fprintf(w, "Provider: %s\n", providerText(s))
			if s.AgentSessionID != nil {
				fmt.Fprintf(w, "Agent session: %s\n", *s.AgentSessionID)
			}
			has, lacks := capabilitiesText(s.ProviderCapabilities)
			fmt.Fprintf(w, "Supports: %s\n", has)
			fmt.Fprintf(w, "Lacks: %s\n", lacks)
		})
	})
}

func clientSend(cc *cliRun, args []string) int {
	fs := cc.flags("send")
	wait := fs.Bool("wait", false, "wait for the end of the turn and print the reply")
	pos, ok := cc.parse(fs, args, 2, -1)
	if !ok {
		return 2
	}
	text := strings.Join(pos[1:], " ")
	def := clientTimeout
	if *wait {
		def = clientWaitTimeout
	}
	return cc.withSession(def, pos[0], func(ctx context.Context, conn *client.Conn, s koewire.Session) int {
		var onEvent func(koewire.Frame)
		if !cc.o.json {
			// Tools, permissions and questions as they happen; the reply at
			// the end.
			printer := &turnPrinter{w: cc.env.stdout, sessionID: s.ID, tools: map[string]koewire.ChatToolState{}, session: s}
			onEvent = printer.event
		}
		turn, err := conn.SendPrompt(ctx, s, text, *wait, onEvent)
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(turn, func(w io.Writer) {
			if !*wait {
				fmt.Fprintf(w, "Sent to «%s» (message %s)\n", s.Name, turn.MessageID)
				return
			}
			if turn.Response != "" {
				fmt.Fprintln(w, turn.Response)
			}
			if turn.Outcome != client.OutcomeFinished {
				fmt.Fprintf(w, "(turn %s)\n", turn.Outcome)
			}
		})
	})
}

func clientPermission(cc *cliRun, args []string) int {
	fs := cc.flags("permission")
	always := fs.Bool("always", false, "allow always (only with allow)")
	pos, ok := cc.parse(fs, args, 2, 2)
	if !ok {
		return 2
	}
	decision := koewire.PermissionAnswerParamsDecisionDeny
	switch pos[1] {
	case "allow":
		decision = koewire.PermissionAnswerParamsDecisionAllow
		if *always {
			decision = koewire.PermissionAnswerParamsDecisionAllowAlways
		}
	case "deny":
	default:
		fmt.Fprintf(cc.env.stderr, "permission answer must be allow or deny, not %q\n", pos[1])
		return 2
	}
	if *always && decision == koewire.PermissionAnswerParamsDecisionDeny {
		fmt.Fprintln(cc.env.stderr, "--always goes only with allow")
		return 2
	}
	return cc.withSession(clientTimeout, pos[0], func(ctx context.Context, conn *client.Conn, s koewire.Session) int {
		if err := conn.AnswerPermission(ctx, s.ID, decision); err != nil {
			return cc.fail(err)
		}
		return cc.output(map[string]any{"session_id": s.ID, "decision": decision}, func(w io.Writer) {
			switch decision {
			case koewire.PermissionAnswerParamsDecisionAllowAlways:
				fmt.Fprintln(w, "Permission granted (always).")
			case koewire.PermissionAnswerParamsDecisionAllow:
				fmt.Fprintln(w, "Permission granted.")
			default:
				fmt.Fprintln(w, "Permission denied.")
			}
		})
	})
}

func clientAnswer(cc *cliRun, args []string) int {
	fs := cc.flags("answer")
	pos, ok := cc.parse(fs, args, 2, 2)
	if !ok {
		return 2
	}
	option, err := strconv.Atoi(pos[1])
	if err != nil || option < 0 {
		fmt.Fprintf(cc.env.stderr, "the option must be a number from 0, not %q\n", pos[1])
		return 2
	}
	return cc.withSession(clientTimeout, pos[0], func(ctx context.Context, conn *client.Conn, s koewire.Session) int {
		if err := conn.Answer(ctx, s.ID, option); err != nil {
			return cc.fail(err)
		}
		return cc.output(map[string]any{"session_id": s.ID, "option": option}, func(w io.Writer) {
			fmt.Fprintf(w, "Answered option %d.\n", option)
		})
	})
}

// sessionCall is a client subcommand that makes one call on a session and
// says it is done: cancel, close, restart and clear.
type sessionCall struct {
	name string
	call func(conn *client.Conn, ctx context.Context, sessionID string) error
	// field is the JSON key that is true once the call is done.
	field string
	done  func(s koewire.Session) string
}

var (
	cancelCall = sessionCall{"cancel", (*client.Conn).Cancel, "cancelled",
		func(koewire.Session) string { return "Cancelled." }}
	closeCall = sessionCall{"close", (*client.Conn).CloseSession, "closed",
		func(s koewire.Session) string { return fmt.Sprintf("Session «%s» closed.", s.Name) }}
	restartCall = sessionCall{"restart", (*client.Conn).RestartSession, "restarted",
		func(s koewire.Session) string { return fmt.Sprintf("Session «%s» restarted (ready).", s.Name) }}
	clearCall = sessionCall{"clear", (*client.Conn).ClearSession, "cleared",
		func(s koewire.Session) string { return fmt.Sprintf("Session «%s» cleared.", s.Name) }}
)

func (c sessionCall) run(cc *cliRun, args []string) int {
	fs := cc.flags(c.name)
	pos, ok := cc.parse(fs, args, 1, 1)
	if !ok {
		return 2
	}
	return cc.withSession(clientTimeout, pos[0], func(ctx context.Context, conn *client.Conn, s koewire.Session) int {
		if err := c.call(conn, ctx, s.ID); err != nil {
			return cc.fail(err)
		}
		return cc.output(map[string]any{"session_id": s.ID, c.field: true}, func(w io.Writer) {
			fmt.Fprintln(w, c.done(s))
		})
	})
}

func clientHistory(cc *cliRun, args []string) int {
	fs := cc.flags("history")
	before := fs.String("before", "", "the page before this cursor (an item id)")
	after := fs.String("after", "", "the page after this cursor (an item id)")
	limit := fs.Int("limit", 0, "items in the page (the engine's default when 0)")
	pos, ok := cc.parse(fs, args, 1, 1)
	if !ok {
		return 2
	}
	return cc.withSession(clientTimeout, pos[0], func(ctx context.Context, conn *client.Conn, s koewire.Session) int {
		p := koewire.ChatHistoryParams{SessionID: s.ID}
		if *before != "" {
			p.Before = before
		}
		if *after != "" {
			p.After = after
		}
		if *limit > 0 {
			n := int64(*limit)
			p.Limit = &n
		}
		h, err := conn.History(ctx, p)
		if err != nil {
			return cc.fail(err)
		}
		return cc.output(h, func(w io.Writer) {
			if len(h.Items) == 0 {
				fmt.Fprintln(w, "No history.")
				return
			}
			for _, it := range h.Items {
				fmt.Fprintf(w, "[%s] %s\n", it.Kind, chatItemText(it))
			}
			if h.HasMore && h.Cursor != nil {
				fmt.Fprintf(w, "(more: --before %s)\n", *h.Cursor)
			}
		})
	})
}
