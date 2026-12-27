// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"errors"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// ActorKind is who performs an operation.
type ActorKind string

// The three actors who can operate a plan.
const (
	ActorUser         ActorKind = "user"
	ActorSession      ActorKind = "session"
	ActorOrchestrator ActorKind = "orchestrator"
)

// Actor is who performs an operation: the MCP tools and the KoeWire methods pass
// it to every operation of the Service.
type Actor struct {
	Kind ActorKind
	// SessionID is, for session and orchestrator, the session that asked.
	SessionID string
	// DeviceID is, for user through KoeWire, rpc.Principal.DeviceID.
	DeviceID string
	// DeviceName is, for user, Principal.Client.DeviceName (also for the cli
	// and the mac_app).
	DeviceName string
}

// Projects resolves the project that owns the plan.
type Projects interface {
	Project(id string) (koewire.Project, bool)
}

// ServiceDeps is what the Service needs.
type ServiceDeps struct {
	// Store holds the plans (required).
	Store *Store
	// Projects finds a plan's project (required).
	Projects Projects
	Catalog  provider.AgentCatalog
	// AgentSettings are the user's agent settings: the default agent of
	// plans and the agents plans may use; nil: Claude Code
	// and every agent.
	AgentSettings AgentSettings
}

// Service is the single layer of plan operations that the MCP tools and the
// KoeWire methods share: the same rule and the same text by both ways. Every
// write goes through Store.Update, so a failed operation leaves
// the plan as it was. It is safe for concurrent use.
type Service struct {
	store *Store
	agentChooser
	// refreshing: what the steps are to be launched with is about to be
	// told again (AgentsChanged).
	refreshing atomic.Bool

	// The run service's, set once by NewRunService: integrating says a
	// plan is being integrated (asked under the store's lock), retired
	// takes a plan just archived or deleted, to remove its workspace.
	starting    func(string) bool
	integrating func(planID string) bool
	retired     func(Record, Actor)
	// stepsEdited carries on a launched plan whose steps its owner just
	// changed, and records the change, what (RunService.stepsEdited); nil
	// without a run service.
	stepsEdited func(planID, what string)

	// holds order the launches of a project's plans with the app's
	// import of the project (HoldProject).
	holds projectHolds
}

// NewService is the plans' service over deps.
func NewService(deps ServiceDeps) (*Service, error) {
	if deps.Store == nil || deps.Projects == nil {
		return nil, errors.New("plans: Store and Projects are required")
	}
	chooser := agentChooser{catalog: deps.Catalog, settings: deps.AgentSettings, projects: deps.Projects}
	// What its steps tell they will be launched with.
	deps.Store.chooseWith(chooser)
	return &Service{store: deps.Store, agentChooser: chooser}, nil
}

// Store is the service's store.
func (s *Service) Store() *Store { return s.store }

// projectName is the project's name as the errors' texts quote it; "?" when
// it is gone.
func (s *Service) projectName(projectID string) string {
	if p, ok := s.projects.Project(projectID); ok {
		return p.Name
	}
	return "?"
}

// ---------------------------------------------------------------------------
// Reading

// List is the project's plans, newest first (list_plans, plan.list).
func (s *Service) List(projectID string) []Record { return s.store.List(projectID) }

// OpenPlans is the project's open plans, the one most in need of the user
// first, then the newest (openPlansByUrgency).
func (s *Service) OpenPlans(projectID string) []Record {
	var open []Record
	for _, r := range s.store.List(projectID) {
		if IsOpen(r.Plan.Status) {
			open = append(open, r)
		}
	}
	sort.SliceStable(open, func(i, j int) bool {
		a, b := &open[i].Plan, &open[j].Plan
		if ra, rb := OpenRank(a.Status), OpenRank(b.Status); ra != rb {
			return ra < rb
		}
		return a.Number > b.Number
	})
	return open
}

// ResolvePlan is the plan ref names: ref is the plan's UUID or its number in
// the project. Empty, it is the project's open plan when it has exactly one;
// with none or several the caller must say which, and the error lists them.
func (s *Service) ResolvePlan(projectID, ref string) (Record, error) {
	projectID = ids.Norm(projectID)
	ref = strings.TrimSpace(ref)
	name := s.projectName(projectID)
	if ref == "" {
		open := s.OpenPlans(projectID)
		switch len(open) {
		case 0:
			return Record{}, rpc.New(koewire.RPCErrorCodeNotFound,
				"project '"+name+"' has no open plan; pass `plan` (UUID or number, see list_plans) or create one with create_plan")
		case 1:
			return open[0], nil
		}
		list := make([]string, len(open))
		for i := range open {
			p := &open[i].Plan
			list[i] = itoa(p.Number) + " «" + p.Title + "» (" + AppStatus(p.Status) + ")"
		}
		return Record{}, rpc.New(koewire.RPCErrorCodeInvalidParams,
			"project '"+name+"' has "+strconv.Itoa(len(open))+" open plans: "+strings.Join(list, ", ")+"; pass `plan` (its number or UUID)")
	}
	notFound := rpc.New(koewire.RPCErrorCodeNotFound, "plan '"+ref+"' not found in project '"+name+"' (see list_plans)")
	if ids.IsUUID(ref) {
		r, err := s.store.Get(ref)
		if err != nil || r.Plan.ProjectID != projectID {
			return Record{}, notFound
		}
		return r, nil
	}
	if n, err := strconv.ParseInt(ref, 10, 64); err == nil {
		for _, r := range s.store.List(projectID) {
			if r.Plan.Number == n {
				return r, nil
			}
		}
	}
	return Record{}, notFound
}

// Get is the plan and the other plans of its project working in the same
// folders: launched ones, which keep it from launching, and completed ones,
// which may conflict when both are integrated (get_plan, plan.get).
func (s *Service) Get(planID string) (Record, []koewire.PlanFolderOverlap, error) {
	r, err := s.store.Get(planID)
	if err != nil {
		return Record{}, nil, err
	}
	return r, s.Overlaps(&r, func(o *koewire.Plan) bool {
		return HoldsFolders(o.Status) || o.Status == koewire.PlanStatusCompleted
	}), nil
}

// AppStatus is the plan's status as the texts for agents write it
// (needsAttention, where KoeWire says needs_attention).
func AppStatus(st koewire.PlanStatus) string {
	if st == koewire.PlanStatusNeedsAttention {
		return "needsAttention"
	}
	return string(st)
}
