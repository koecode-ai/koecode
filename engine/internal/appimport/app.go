// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"koecode.ai/engine/internal/platform"
)

// The app's projects and sessions, as its SessionStore keeps them: what
// legacy.import copies of a project.

// ErrUnreadable is the error of Load for preferences whose projects or
// sessions cannot be read: the app's data is there but not in a shape the
// engine knows, so nothing is imported from it.
var ErrUnreadable = errors.New("the app's preferences cannot be read")

// AppDate is a Date as the app's JSONEncoder() writes it: seconds since
// 2001-01-01 UTC.
type AppDate float64

// Time is the date in UTC, to the millisecond.
func (d AppDate) Time() time.Time {
	return Date(float64(d)).Truncate(time.Millisecond)
}

// Project is the app's Project: the fields the engine imports.
type Project struct {
	ID             string                `json:"id"`
	Name           string                `json:"name"`
	CreatedAt      *AppDate              `json:"createdAt"`
	SortOrder      *int                  `json:"sortOrder"`
	Color          *string               `json:"color"`
	Icon           *string               `json:"icon"`
	CustomIconPath *string               `json:"customIconPath"`
	RootDirectory  *string               `json:"rootDirectory"`
	MainSessionID  *string               `json:"mainSessionId"`
	Context        *string               `json:"context"`
	ContextChange  *ProjectContextChange `json:"-"`
}

// ProjectContextChange is the app's ProjectContextChange: when and by whom
// the project's context last changed.
type ProjectContextChange struct {
	Date AppDate `json:"date"`
	// Source is user, orchestrator or session; "" when unknown.
	Source string `json:"source"`
	// SessionName is the session's name, for the source session.
	SessionName string `json:"sessionName"`
}

// The app's defaults of a project without color or icon (ProjectColor and
// ProjectIcon .default), as the app's old data was written: fixed values of
// that data, not the current list's (assets/project-icons, whose first icon
// a test keeps as folder.fill).
const (
	DefaultProjectColor = "blue"
	DefaultProjectIcon  = "folder.fill"
)

// UnmarshalJSON reads a project as the app's init(from:): contextChange is
// read with try?, so an unreadable one is no change at all.
func (p *Project) UnmarshalJSON(b []byte) error {
	type plain Project
	var raw struct {
		plain
		ContextChange json.RawMessage `json:"contextChange"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*p = Project(raw.plain)
	if len(raw.ContextChange) > 0 && string(raw.ContextChange) != "null" {
		var c ProjectContextChange
		if json.Unmarshal(raw.ContextChange, &c) == nil {
			p.ContextChange = &c
		}
	}
	return nil
}

// root is the project's root folder, absolute and cleaned; "" without one.
func (p Project) root() string {
	if p.RootDirectory == nil {
		return ""
	}
	root := strings.TrimSpace(*p.RootDirectory)
	if root == "" {
		return ""
	}
	return filepath.Clean(platform.ExpandHome(root))
}

// Session is the app's SessionConfig: the fields the engine imports. The
// layout (tabs and splits) stays in the app.
type Session struct {
	ID string `json:"id"`
	// Name is the session's name.
	Name string `json:"name"`
	// WorkingDirectory is a file URL (file:///path/).
	WorkingDirectory string `json:"workingDirectory"`
	// Type is agent or shell ("claude" for agent in old builds).
	Type           string   `json:"type"`
	CreatedAt      *AppDate `json:"createdAt"`
	LastActivityAt *AppDate `json:"lastActivityAt"`
	SortOrder      *int     `json:"sortOrder"`
	// AgentProvider is claude_code or open_code; absent is claude_code for
	// an agent.
	AgentProvider     *string `json:"agentProvider"`
	ProviderSessionID *string `json:"providerSessionId"`
	ProjectID         *string `json:"projectId"`
	// Role is standard or orchestrator; absent (or unknown) is standard.
	Role *string `json:"role"`
}

// The app's session types and roles.
const (
	SessionTypeAgent  = "agent"
	SessionTypeShell  = "shell"
	RoleOrchestrator  = "orchestrator"
	DefaultProviderID = "claude_code"
)

// Kind is the session's type as the app decodes it: "claude" is an agent;
// "" for a type the app does not know (it fails to decode the list).
func (s Session) Kind() string {
	switch s.Type {
	case SessionTypeAgent, "claude":
		return SessionTypeAgent
	case SessionTypeShell:
		return SessionTypeShell
	}
	return ""
}

// IsOrchestrator: the session is the app's orchestrator (Koe).
func (s Session) IsOrchestrator() bool {
	return s.Role != nil && *s.Role == RoleOrchestrator
}

// Provider is the agent of an agent session: its agentProvider, or
// claude_code without one; "" for a shell.
func (s Session) Provider() string {
	if s.Kind() != SessionTypeAgent {
		return ""
	}
	if s.AgentProvider != nil && strings.TrimSpace(*s.AgentProvider) != "" {
		return strings.TrimSpace(*s.AgentProvider)
	}
	return DefaultProviderID
}

// Dir is the session's working directory as an absolute path, cleaned.
func (s Session) Dir() (string, error) {
	u, err := url.Parse(strings.TrimSpace(s.WorkingDirectory))
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" || u.Path == "" {
		return "", fmt.Errorf("workingDirectory %q is not a file URL", s.WorkingDirectory)
	}
	if !filepath.IsAbs(u.Path) {
		return "", fmt.Errorf("workingDirectory %q is not absolute", s.WorkingDirectory)
	}
	return filepath.Clean(u.Path), nil
}

// BelongsTo: the session is of the project with id (compared without case).
func (s Session) BelongsTo(projectID string) bool {
	return s.ProjectID != nil && strings.EqualFold(strings.TrimSpace(*s.ProjectID), strings.TrimSpace(projectID))
}

// App is what the app's preferences hold of its projects and sessions.
type App struct {
	Projects []Project
	Sessions []Session
}

// Project is the app's project with id (compared without case).
func (a *App) Project(id string) (Project, bool) {
	for _, p := range a.Projects {
		if strings.EqualFold(strings.TrimSpace(p.ID), strings.TrimSpace(id)) {
			return p, true
		}
	}
	return Project{}, false
}

// SessionsOf are the sessions of the project with id, the orchestrator
// never among them, in the app's order (sortOrder, then the list's).
func (a *App) SessionsOf(projectID string) []Session {
	var out []Session
	for _, s := range a.Sessions {
		if s.BelongsTo(projectID) && !s.IsOrchestrator() {
			out = append(out, s)
		}
	}
	return out
}

// Loose are the sessions the app kept outside every project, or in one it no
// longer has, in the order its sidebar showed them (those without sortOrder
// last, as listed). Koe is of no project and never among them.
func (a *App) Loose() []*Session {
	var out []*Session
	for i := range a.Sessions {
		s := &a.Sessions[i]
		if s.IsOrchestrator() {
			continue
		}
		if s.ProjectID != nil {
			if _, ok := a.Project(*s.ProjectID); ok {
				continue
			}
		}
		out = append(out, s)
	}
	slices.SortStableFunc(out, func(x, y *Session) int { return cmp.Compare(x.order(), y.order()) })
	return out
}

// order is the session's place in the app's sidebar.
func (s Session) order() int {
	if s.SortOrder == nil {
		return math.MaxInt
	}
	return *s.SortOrder
}

// Load reads the app's projects and sessions from src. A key that is
// absent is an empty list (an app with no projects or no sessions); a list
// that cannot be decoded, or an entry without the fields the app requires,
// is ErrUnreadable: the app itself would load none of them. A source that
// cannot be read gives its own error (ErrNoApp off macOS).
func Load(ctx context.Context, src Source) (*App, error) {
	plist, err := src(ctx)
	if err != nil {
		return nil, err
	}
	var a App
	if err := decodeKey(plist, ProjectsKey, &a.Projects); err != nil {
		return nil, err
	}
	for i, p := range a.Projects {
		if strings.TrimSpace(p.ID) == "" || p.CreatedAt == nil || p.Name == "" {
			return nil, fmt.Errorf("%w: %s[%d] has no id, name or createdAt", ErrUnreadable, ProjectsKey, i)
		}
	}
	if err := decodeKey(plist, SessionsKey, &a.Sessions); err != nil {
		return nil, err
	}
	for i, s := range a.Sessions {
		if strings.TrimSpace(s.ID) == "" || s.Name == "" || s.WorkingDirectory == "" || s.CreatedAt == nil {
			return nil, fmt.Errorf("%w: %s[%d] has no id, name, workingDirectory or createdAt", ErrUnreadable, SessionsKey, i)
		}
		if s.Kind() == "" {
			return nil, fmt.Errorf("%w: %s[%d] has the unknown type %q", ErrUnreadable, SessionsKey, i, s.Type)
		}
	}
	return &a, nil
}

// decodeKey decodes the JSON in the <data> of key into v; nothing when the
// key is absent.
func decodeKey(plist []byte, key string, v any) error {
	data, found, err := Data(plist, key)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnreadable, err)
	}
	if !found {
		return nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%w: %s: %v", ErrUnreadable, key, err)
	}
	return nil
}
