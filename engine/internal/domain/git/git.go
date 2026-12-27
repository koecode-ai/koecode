// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package git is the git area of the engine: the repositories
// of a session's or a project's folder, their changes as raw git output,
// the versions of a file, the state of each file, and the actions of the git
// viewer. Every git goes through one runner that bounds it
// (internal/gitexec).
//
// Its methods are registered with Register. It does not import the wire,
// the server, the transport, nor another area.
package git

import (
	"errors"
	"log/slog"

	"koecode.ai/engine/internal/domain/workspace"
	"koecode.ai/engine/internal/gitexec"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/textsave"
	"koecode.ai/engine/internal/watch"
	"koecode.ai/engine/internal/wire/koewire"
)

// The errors of the area, for errors.Is. Each answers with its rpc code (registered in init); the scope's
// own errors are workspace's.
var (
	// ErrRepoRoot: repo_root is not one of the scope's repositories
	// (invalid_params).
	ErrRepoRoot = errors.New("repo_root is not a repository of the scope")
	// ErrPath: a path or pathspec that is empty, absolute or has a ".."
	// component, or that leads outside the repository (invalid_params).
	ErrPath = errors.New("the path must be relative to the repository, with no .. component")
	// ErrSha: a sha that is not 4 to 64 hexadecimal characters
	// (invalid_params).
	ErrSha = errors.New("sha must be 4 to 64 hexadecimal characters")
	// ErrRequest: a request the method cannot do (an unknown kind, a
	// missing sha) (invalid_params).
	ErrRequest = errors.New("invalid request")
	// ErrFailed: git ran and failed (an action, a commit); the message is
	// git's (conflict).
	ErrFailed = errors.New("git failed")
	// ErrNotFound: git.save into a folder that does not exist (not_found).
	ErrNotFound = errors.New("the file's folder does not exist")
	// ErrWrite: git.save could not write the file (no permission, no
	// space, a folder in its place) (conflict: the disk refuses it).
	ErrWrite = errors.New("the file could not be written")
	// ErrUnavailable: git is not installed, did not start, or ran past its
	// deadline (unavailable).
	ErrUnavailable = gitexec.ErrUnavailable
)

func init() {
	rpc.RegisterCode(ErrRepoRoot, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrPath, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrSha, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrRequest, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrFailed, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(ErrNotFound, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(ErrWrite, koewire.RPCErrorCodeConflict)
	rpc.RegisterCode(ErrUnavailable, koewire.RPCErrorCodeUnavailable)
}

// Deps is what the area needs from the engine.
type Deps struct {
	// Resolver finds the sessions and projects a scope names
	// (session.Manager).
	Resolver workspace.Resolver
	// Events is where git.changed goes, and where the removals of
	// sessions and projects come from (session.Manager). Without it the
	// watches are counted but nothing is published.
	Events Bus
	// Saves writes the edited files, shared with the other areas that do. Nil:
	// the area has its own.
	Saves *textsave.Saves
	// Log gets what fails inside the area (discarded when nil).
	Log *slog.Logger
}

// service is the area: its deps, its runner, its watches and its saves.
type service struct {
	deps    Deps
	log     *slog.Logger
	git     *gitexec.Runner
	watches *watch.Watches
	saves   *textsave.Saves
}

func newService(deps Deps, watches watch.Options) *service {
	log := deps.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	saves := deps.Saves
	if saves == nil {
		saves = new(textsave.Saves)
	}
	return &service{deps: deps, log: log, git: gitexec.New(gitexec.Options{}), watches: newWatches(deps, watches), saves: saves}
}

// Area is the registered area: FollowRemovals starts it, Close stops its
// watchers when the engine stops.
type Area struct {
	s *service
}

// Register registers the area's methods in reg. It starts nothing: no
// goroutine, no subscription to deps.Events (FollowRemovals).
func Register(reg *rpc.Registry, deps Deps) *Area {
	s := newService(deps, watch.Options{})
	s.register(reg)
	return &Area{s: s}
}

// FollowRemovals follows deps.Events, when set, until Close: the watches of
// a session or project that is removed are dropped.
func (a *Area) FollowRemovals() { a.s.watches.FollowRemovals() }

// Close stops every watch, its system observer and the follow of the
// removals.
func (a *Area) Close() { a.s.watches.Close() }

// Observers is how many system observers of repositories are alive (one
// per watched repository): tests check that watches are released.
func (a *Area) Observers() int { return a.s.watches.Observers() }

// register registers s's methods in reg.
func (s *service) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCGitRepos, s.repos)
	rpc.Handle(reg, koewire.RPCGitBranch, s.branch)
	rpc.Handle(reg, koewire.RPCGitChanges, s.changes)
	rpc.Handle(reg, koewire.RPCGitFingerprint, s.fingerprint)
	rpc.Handle(reg, koewire.RPCGitCommitDiff, s.commitDiff)
	rpc.Handle(reg, koewire.RPCGitCommitSubject, s.commitSubject)
	rpc.Handle(reg, koewire.RPCGitContent, s.content)
	rpc.Handle(reg, koewire.RPCGitStatus, s.status)
	rpc.Handle(reg, koewire.RPCGitSave, s.save)
	rpc.Handle(reg, koewire.RPCGitAction, s.action)
	rpc.Handle(reg, koewire.RPCGitCommit, s.commit)
	rpc.Handle(reg, koewire.RPCGitWatch, s.gitWatch)
	rpc.Handle(reg, koewire.RPCGitUnwatch, s.gitUnwatch)
}
