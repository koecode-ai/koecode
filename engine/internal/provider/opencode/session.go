// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package opencode

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
)

// session is one engine session: its server and the OpenCode session it
// drives.
type session struct {
	// ServerSession gives Events, Done, AgentSessionID and Close.
	*agentkit.ServerSession

	srv *server

	// events of the OpenCode session, translated.
	mapper *mapper
	// answers collects a question call's answers.
	answers answers
	// lost is closed once the event stream ended after its first event
	// (listen): the connection to the server is lost.
	lost chan struct{}
	// moving is held while the session moves to another OpenCode session
	// (clear, follow), so the two never cross.
	moving sync.Mutex

	// subscribeWait, when set (tests), is called before listen waits
	// for the stream's first event, with that wait's timer.
	subscribeWait func(first <-chan struct{}, timer *time.Timer)
}

var _ provider.Session = (*session)(nil)

func newSession(cfg provider.SessionConfig, host provider.Host, srv *server, prompts *agentkit.PromptIDs) *session {
	s := &session{ServerSession: agentkit.NewServerSession(cfg, host, prompts), srv: srv, lost: make(chan struct{})}
	s.mapper = newMapper("", cfg.Cwd, s.sessionDiff)
	return s
}

// sessionDiff is GET /api/session/:id/diff, the files the session
// changed.
func (s *session) sessionDiff(id string) ([]fileDiff, error) {
	return s.srv.client.diff(s.Ctx, id)
}

// subscribeTimeout bounds the wait for the event stream's first event.
const subscribeTimeout = 10 * time.Second

// listen subscribes to /api/event and returns once the server sent its first
// event (server.connected), so nothing the session does from then on is
// missed: the server does not keep events for later subscribers. It
// returns an error when the stream failed or ended before its first event,
// ctx ended, or subscribeTimeout passed: the stream is then closed. Else
// the stream is read until it ends, every event handled; its end is then
// the end of the connection to the server (lost, for watchServer). It is
// never reopened: a server whose stream ended is stopped, and reopening
// the session resumes its conversation.
func (s *session) listen(ctx context.Context) error {
	sctx, scancel := context.WithCancel(s.Ctx)
	first := make(chan struct{})
	ended := make(chan error, 1)
	go func() {
		defer scancel()
		stream, err := s.srv.client.Subscribe(sctx)
		if err != nil {
			ended <- err
			return
		}
		opened := false
		err = readSSE(stream, func(data []byte) bool {
			if !opened {
				opened = true
				close(first)
			}
			s.handle(data)
			return true
		})
		stream.Close()
		if opened {
			close(s.lost)
		}
		ended <- err
	}()
	err := s.waitFirst(ctx, first, ended)
	if err != nil {
		scancel()
	}
	return err
}

// waitFirst waits for the stream's first event (nil), its end, ctx or
// subscribeTimeout.
func (s *session) waitFirst(ctx context.Context, first <-chan struct{}, ended <-chan error) error {
	timer := time.NewTimer(subscribeTimeout)
	defer timer.Stop()
	if s.subscribeWait != nil {
		s.subscribeWait(first, timer)
	}
	select {
	case <-first:
		return nil
	case err := <-ended:
		if err == nil || errors.Is(err, io.ErrUnexpectedEOF) {
			err = errors.New("opencode: the event stream ended before its first event")
		}
		return err
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return errors.New("opencode: no event from the event stream")
	}
}

// handle maps one event of the stream and hands its events over. A user's
// message queued in another conversation of the server moves the session
// to it (follow), and the event is mapped again as the session's own.
func (s *session) handle(data []byte) {
	s.deliver(s.mapper.Handle(data))
	if id, created := s.mapper.TakeStranger(); id != "" && s.follow(id, created) {
		s.deliver(s.mapper.Handle(data))
	}
}

// deliver hands mapped events to the engine; a prompt's gets the client's
// message id first (its ID is OpenCode's message id, the one the session
// gave a prompt it sent).
func (s *session) deliver(evs []provider.Event) {
	for _, ev := range evs {
		if ev.Kind == provider.EvPromptSubmitted {
			s.ResolvePromptID(&ev, ev.ID)
		}
		s.Emit(ev)
	}
}

// connect resumes the saved OpenCode session, or creates one when there is
// none, and reports it (EvStarted). A saved session the server does not
// have (sessionUnknown, its 404) gives a new one, with a status line that
// says so (agentkit.OpenConversation); any other error fails the open. A
// session opened only to read its history (HistoryOnly) creates none: it
// follows the saved one if the server has it, else nothing.
func (s *session) connect(ctx context.Context) error {
	c := s.srv.client
	opened, err := agentkit.OpenConversation(ctx, agentkit.Conversation[sessionInfo]{
		Agent:       Name,
		ID:          s.Cfg.AgentSessionID,
		HistoryOnly: s.Cfg.HistoryOnly,
		Reopen:      c.getSession,
		NotFound:    sessionUnknown,
		New:         s.newConversation,
	})
	if err != nil || opened.Source == "" {
		return err
	}
	info := opened.Conv
	s.SetAgentSessionID(info.ID)
	s.mapper.Reset(info.ID)
	s.Emit(provider.Event{Kind: provider.EvStarted, AgentSessionID: info.ID, Source: opened.Source, Model: s.Cfg.Model})
	opened.Announce(s.ServerSession)
	return nil
}

// newConversation is POST /api/session: a new OpenCode session in the
// session's folder, with its model and its effort as the model's variant
// (engineModel).
func (s *session) newConversation(ctx context.Context) (sessionInfo, error) {
	return s.srv.client.createSession(ctx, s.Cfg.Cwd, s.Cfg.Name, s.modeAgent(), engineModel(s.Cfg.Model, s.Cfg.Effort))
}

// watchServer ends the session when its server is gone
// (agentkit.ServerSession.WatchServer): its process ended by itself, or the
// event stream ended while it runs (the connection is lost: the server is
// stopped). The turn ends through the one end of a turn
// (mapper.serverEnded).
func (s *session) watchServer() {
	s.WatchServer(agentkit.ServerWatch{
		Agent: Name,
		Proc:  s.srv.Proc,
		Lost:  s.lost,
		End:   s.mapper.serverEnded,
	})
}

// Launch implements provider.Session: the agent terminal is OpenCode's own
// terminal client joined to the server, on demand (attach.go).
func (s *session) Launch() provider.Launch { return s.launch() }

// Attach implements provider.Session: the viewer is not driven.
func (s *session) Attach(provider.PTY) {}

func (s *session) ImageInput() bool { return true }
