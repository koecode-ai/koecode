// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package mcpconfig

import (
	"context"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// Events is where the service hears of a project's removal
// (project.removed, the session.Manager's bus).
type Events interface {
	Subscribe(opts session.SubscribeOptions) *session.Subscription
}

// ForSession are the MCP servers of a session of project projectID in
// folder (Resolver.ForSession), from the same files and store the
// service writes: what every session of every agent gets.
func (s *Service) ForSession(projectID, folder string) []provider.SessionMCPServer {
	// A CLI replacement removes and adds the definition in separate steps.
	s.mu.RLock()
	defer s.mu.RUnlock()
	return Resolver{Files: s.Files, Store: s.Store, Log: s.Log}.ForSession(projectID, folder)
}

// FollowRemovals follows Events, when set, until Close: the own servers
// and switch of a project that is removed are forgotten (ForgetProject).
// It first sweeps what the engine did not hear of: the files of the
// projects that no longer exist, and what a write cut off left in the
// store (Store.RemoveTemp); a follow cut off for being behind sweeps
// again, so no removal is lost.
func (s *Service) FollowRemovals() {
	ctx, cancel := context.WithCancel(context.Background())
	s.stopFollow = cancel
	if s.Events == nil {
		s.sweep()
		return
	}
	run := session.Follow(ctx, s.Events, session.SubscribeOptions{}, func(ev session.Event) {
		if f, ok := ev.Frame.(*koewire.ProjectRemoved); ok {
			s.ForgetProject(f.ProjectID)
		}
	}, s.sweep)
	s.sweep()
	s.follows.Go(run)
}

// Close ends FollowRemovals and returns once it no longer runs.
func (s *Service) Close() {
	if s.stopFollow != nil {
		s.stopFollow()
	}
	s.follows.Wait()
}

// ForgetProject removes what project id kept of its own: the project is
// gone. It goes one write at a time with the others, so no write of the
// project's file races with its removal: one that comes after finds no
// project.
func (s *Service) ForgetProject(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.Store.Delete(id); err != nil {
		s.log().Warn("cannot remove the MCP servers of a deleted project", "project", id, "err", err)
		return
	}
	s.log().Info("the MCP servers of a deleted project removed", "project", id)
}

// sweep removes the files of the projects that no longer exist and the
// store's leftover temporary files, one write at a time with the others.
func (s *Service) sweep() {
	s.mu.Lock()
	defer s.mu.Unlock()
	exists := func(id string) bool { _, ok := s.Projects.Project(id); return ok }
	for _, id := range s.Store.Sweep(exists) {
		s.log().Info("the MCP servers of a deleted project removed", "project", id)
	}
	if n := len(s.Store.RemoveTemp()); n > 0 {
		s.log().Info("leftover temporary files of the projects' MCP servers removed", "files", n)
	}
}
