// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tasks

import (
	"log/slog"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

func init() {
	rpc.RegisterCode(ErrNotFound, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(ErrEmptyTitle, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrBadScope, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrBadValue, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrBadCursor, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrTooLong, koewire.RPCErrorCodeInvalidParams)
}

// Deps is what Register needs from the engine's assembly.
type Deps struct {
	// Dir is the store's folder: <data>/tasks (DirName).
	Dir string
	// Publisher gets the task.* events (the session Manager).
	Publisher session.Publisher
	// Sessions are the engine's sessions, for their task_area.
	Sessions func() []koewire.Session
	// Log gets the files set aside.
	Log *slog.Logger
}

// Register opens the store in d.Dir and serves it on reg as task.list,
// task.get, task.create, task.update, task.delete and task.reorder. It returns
// the store for the MCP tools (internal/mcp/tools) and the import.
func Register(reg *rpc.Registry, d Deps) (*Store, error) {
	s, err := Open(Config{Dir: d.Dir, Publisher: d.Publisher, Sessions: d.Sessions, Log: d.Log})
	if err != nil {
		return nil, err
	}
	s.register(reg)
	return s, nil
}

func (s *Store) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCTaskList, func(c rpc.Call, p *koewire.TaskListParams) (*koewire.TaskListResult, error) {
		sc, f := Scope{Kind: p.Scope, ID: p.ScopeID}, Filter{Area: p.Area}
		q := PageQuery{Filter: f, Cursor: text(p.Cursor), Budget: c.ResultBudget}
		if p.Limit != nil {
			q.Limit = int(min(*p.Limit, MaxPage))
		}
		page, err := s.Page(sc, q)
		if err != nil {
			return nil, err
		}
		res := &koewire.TaskListResult{Tasks: page.Tasks, Areas: page.Areas, Finished: page.Finished}
		if page.Cursor != "" {
			res.Cursor = &page.Cursor
		}
		return res, nil
	})
	rpc.Handle(reg, koewire.RPCTaskGet, func(_ rpc.Call, p *koewire.TaskGetParams) (*koewire.TaskGetResult, error) {
		sc, t, err := s.Get(optScope(p.Scope, p.ScopeID), p.TaskID)
		if err != nil {
			return nil, err
		}
		return &koewire.TaskGetResult{Scope: sc.Kind, ScopeID: sc.ID, Task: t}, nil
	})
	rpc.Handle(reg, koewire.RPCTaskCreate, func(_ rpc.Call, p *koewire.TaskCreateParams) (*koewire.TaskCreateResult, error) {
		id, err := rpc.NewID(p.ID)
		if err != nil {
			return nil, err
		}
		in := NewTask{ID: id, Title: p.Title, Notes: p.Notes, Area: p.Area}
		if p.Priority != nil {
			in.Priority = *p.Priority
		}
		t, err := s.Create(Scope{Kind: p.Scope, ID: p.ScopeID}, in)
		if err != nil {
			return nil, err
		}
		return &koewire.TaskCreateResult{Task: t}, nil
	})
	rpc.Handle(reg, koewire.RPCTaskUpdate, func(_ rpc.Call, p *koewire.TaskUpdateParams) (*koewire.TaskUpdateResult, error) {
		sc, t, err := s.Update(optScope(p.Scope, p.ScopeID), p.TaskID, Change{
			Title: p.Title, Status: p.Status, Priority: p.Priority,
			Notes: p.Notes, Resolution: p.Resolution, Area: p.Area,
		})
		if err != nil {
			return nil, err
		}
		return &koewire.TaskUpdateResult{Scope: sc.Kind, ScopeID: sc.ID, Task: t}, nil
	})
	rpc.Handle(reg, koewire.RPCTaskDelete, func(_ rpc.Call, p *koewire.TaskDeleteParams) (*koewire.TaskDeleteResult, error) {
		sc, removed, err := s.Delete(optScope(p.Scope, p.ScopeID), p.TaskIDs)
		if err != nil {
			return nil, err
		}
		return &koewire.TaskDeleteResult{Scope: sc.Kind, ScopeID: sc.ID, TaskIDs: removed}, nil
	})
	rpc.Handle(reg, koewire.RPCTaskReorder, func(_ rpc.Call, p *koewire.TaskReorderParams) (*koewire.TaskReorderResult, error) {
		ok, err := s.Reorder(Scope{Kind: p.Scope, ID: p.ScopeID}, p.TaskIDs)
		if err != nil {
			return nil, err
		}
		return &koewire.TaskReorderResult{Reordered: ok}, nil
	})
}

// optScope is the scope of update and delete: nil when absent (look in
// every scope). A scope without its id is invalid (Scope.valid).
func optScope(kind *koewire.TaskScope, id *string) *Scope {
	if kind == nil {
		return nil
	}
	sc := Scope{Kind: *kind}
	if id != nil {
		sc.ID = *id
	}
	return &sc
}
