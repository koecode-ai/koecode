// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package knowledge

import (
	"log/slog"
	"strings"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

// The rpc codes of the store's errors. A disk error has none: it answers
// internal, with its detail in the log.
func init() {
	rpc.RegisterCode(ErrNotFound, koewire.RPCErrorCodeNotFound)
	rpc.RegisterCode(ErrBadScope, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrBadKind, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrTitleRequired, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrSummaryRequired, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrBodyRequired, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrKindRequired, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrInvalidSlug, koewire.RPCErrorCodeInvalidParams)
	rpc.RegisterCode(ErrSlugTaken, koewire.RPCErrorCodeConflict)
}

// Deps is what Register needs from the engine's assembly.
type Deps struct {
	// Dir is the store's folder: <data>/knowledge (DirName).
	Dir string
	// Publisher gets knowledge.upsert and knowledge.removed (the session
	// Manager).
	Publisher session.Publisher
	// ProjectExists says whether the engine has a project (Manager.Project).
	ProjectExists func(id string) bool
	// Sessions reload the procedures of a scope when they change; nil
	// when nobody reloads them.
	Sessions Sessions
	// Log gets the unreadable entries and the disk errors.
	Log *slog.Logger
}

// Sessions is what the store needs from the running sessions (the session
// Manager): that those loading a scope's plugin folder pick up its changed
// procedures. projectID is the project's id, "" for the global
// scope.
type Sessions interface {
	ReloadKnowledge(projectID string)
}

// Register opens the store in d.Dir and serves it on reg as knowledge.list,
// knowledge.get, knowledge.search, knowledge.save, knowledge.set_kind,
// knowledge.mark_reviewed and knowledge.delete. It returns the store for the
// import and the sessions. What a client saves is the user's.
func Register(reg *rpc.Registry, d Deps) (*Store, error) {
	cfg := Config{Dir: d.Dir, Publisher: d.Publisher, ProjectExists: d.ProjectExists, Log: d.Log}
	if d.Sessions != nil {
		cfg.ProceduresChanged = func(sc Scope) { d.Sessions.ReloadKnowledge(sc.ProjectID) }
	}
	s, err := Open(cfg)
	if err != nil {
		return nil, err
	}
	s.register(reg)
	return s, nil
}

func (s *Store) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCKnowledgeList, func(_ rpc.Call, p *koewire.KnowledgeListParams) (*koewire.KnowledgeListResult, error) {
		list, err := s.List(ScopeOf(p.Scope, p.ProjectID))
		if err != nil {
			return nil, err
		}
		return &koewire.KnowledgeListResult{Entries: list}, nil
	})
	rpc.Handle(reg, koewire.RPCKnowledgeGet, func(_ rpc.Call, p *koewire.KnowledgeGetParams) (*koewire.KnowledgeGetResult, error) {
		doc, err := s.Get(ScopeOf(p.Scope, p.ProjectID), ids.Norm(p.EntryID))
		if err != nil {
			return nil, err
		}
		files := doc.Files
		if files == nil {
			files = []string{}
		}
		return &koewire.KnowledgeGetResult{Entry: doc.Entry, Body: doc.Body, Files: files}, nil
	})
	rpc.Handle(reg, koewire.RPCKnowledgeSearch, func(_ rpc.Call, p *koewire.KnowledgeSearchParams) (*koewire.KnowledgeSearchResult, error) {
		hits, err := s.Search(p.Query, searchScopes(p.Scope, p.ProjectID), 0)
		if err != nil {
			return nil, err
		}
		return &koewire.KnowledgeSearchResult{Hits: hits}, nil
	})
	rpc.Handle(reg, koewire.RPCKnowledgeSave, func(_ rpc.Call, p *koewire.KnowledgeSaveParams) (*koewire.KnowledgeSaveResult, error) {
		d := Draft{
			Kind: p.Kind, Slug: p.Slug, Title: p.Title, Description: p.Description,
			Tags: p.Tags, Body: p.Body,
		}
		var err error
		if d.NewID, err = rpc.NewID(p.ID); err != nil {
			return nil, err
		}
		if p.EntryID != nil {
			if d.NewID != "" {
				return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "id: only for a new entry, not with entry_id")
			}
			d.ID = ids.Norm(*p.EntryID)
		}
		e, err := s.Save(ScopeOf(p.Scope, p.ProjectID), d, User)
		if err != nil {
			return nil, err
		}
		return &koewire.KnowledgeSaveResult{Entry: e}, nil
	})
	rpc.Handle(reg, koewire.RPCKnowledgeSetKind, func(_ rpc.Call, p *koewire.KnowledgeSetKindParams) (*koewire.KnowledgeSetKindResult, error) {
		e, err := s.SetKind(ScopeOf(p.Scope, p.ProjectID), ids.Norm(p.EntryID), p.Kind)
		if err != nil {
			return nil, err
		}
		return &koewire.KnowledgeSetKindResult{Entry: e}, nil
	})
	rpc.Handle(reg, koewire.RPCKnowledgeMarkReviewed, func(_ rpc.Call, p *koewire.KnowledgeMarkReviewedParams) (*koewire.KnowledgeMarkReviewedResult, error) {
		e, err := s.MarkReviewed(ScopeOf(p.Scope, p.ProjectID), ids.Norm(p.EntryID))
		if err != nil {
			return nil, err
		}
		return &koewire.KnowledgeMarkReviewedResult{Entry: e}, nil
	})
	rpc.Handle(reg, koewire.RPCKnowledgeDelete, func(_ rpc.Call, p *koewire.KnowledgeDeleteParams) (*koewire.KnowledgeDeleteResult, error) {
		if err := s.Delete(ScopeOf(p.Scope, p.ProjectID), ids.Norm(p.EntryID)); err != nil {
			return nil, err
		}
		return &koewire.KnowledgeDeleteResult{}, nil
	})
}

// searchScopes are the scopes knowledge.search looks in: the one asked for
// or, without one, the global entries and the project's when it names one.
func searchScopes(kind *koewire.KnowledgeScope, projectID *string) []Scope {
	if kind != nil {
		return []Scope{ScopeOf(*kind, projectID)}
	}
	scopes := []Scope{Global()}
	if projectID != nil && strings.TrimSpace(*projectID) != "" {
		scopes = append(scopes, Project(*projectID))
	}
	return scopes
}
