// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Register opens the processes with deps and registers the handlers of the
// process.* methods in reg, as every domain area does. The registry checks
// the role; the errors are rpc ones
// (not_found, invalid_params, conflict, unavailable) with English
// messages. With deps.Terminals, the processes' terminals are
// served as terminal.* slot TerminalSlot.
func Register(reg *rpc.Registry, deps Deps) (*Service, error) {
	s, err := New(deps)
	if err != nil {
		return nil, err
	}
	s.register(reg)
	if deps.Terminals != nil {
		deps.Terminals.RouteTerminals(TerminalSlot, s.Terminal)
	}
	return s, nil
}

func (s *Service) register(reg *rpc.Registry) {
	rpc.Handle(reg, koewire.RPCProcessList, func(_ rpc.Call, p *koewire.ProcessListParams) (*koewire.ProcessListResult, error) {
		var project string
		if p.ProjectID != nil {
			project = *p.ProjectID
		}
		list, err := s.List(project)
		if err != nil {
			return nil, err
		}
		return &koewire.ProcessListResult{Processes: list}, nil
	})
	rpc.Handle(reg, koewire.RPCProcessDefine, func(_ rpc.Call, p *koewire.ProcessDefineParams) (*koewire.ProcessDefineResult, error) {
		in := Input{Name: p.Name, Command: p.Command}
		if p.ProcessID != nil {
			in.ID = *p.ProcessID
		}
		if p.Folder != nil {
			in.Folder = *p.Folder
		}
		if p.URL != nil {
			in.URL = *p.URL
		}
		d, err := s.Define(p.ProjectID, in)
		if err != nil {
			return nil, err
		}
		return &koewire.ProcessDefineResult{Process: d.Process, Created: d.Created, Warnings: d.Warnings}, nil
	})
	rpc.Handle(reg, koewire.RPCProcessStart, func(_ rpc.Call, p *koewire.ProcessStartParams) (*koewire.ProcessStartResult, error) {
		pp, already, err := s.Start(p.ProjectID, p.ProcessID)
		if err != nil {
			return nil, err
		}
		res := &koewire.ProcessStartResult{Process: pp}
		if already {
			res.AlreadyRunning = &already
		}
		return res, nil
	})
	rpc.Handle(reg, koewire.RPCProcessStop, func(_ rpc.Call, p *koewire.ProcessStopParams) (*koewire.ProcessStopResult, error) {
		pp, err := s.Stop(p.ProjectID, p.ProcessID)
		if err != nil {
			return nil, err
		}
		return &koewire.ProcessStopResult{Process: pp}, nil
	})
	rpc.Handle(reg, koewire.RPCProcessRestart, func(_ rpc.Call, p *koewire.ProcessRestartParams) (*koewire.ProcessRestartResult, error) {
		pp, err := s.Restart(p.ProjectID, p.ProcessID)
		if err != nil {
			return nil, err
		}
		return &koewire.ProcessRestartResult{Process: pp}, nil
	})
	rpc.Handle(reg, koewire.RPCProcessOutput, func(c rpc.Call, p *koewire.ProcessOutputParams) (*koewire.ProcessOutputResult, error) {
		lines, pp, err := s.Output(p.ProjectID, p.ProcessID, p.Lines, c.ResultBudget)
		if err != nil {
			return nil, err
		}
		return &koewire.ProcessOutputResult{Lines: lines, Process: pp}, nil
	})
	rpc.Handle(reg, koewire.RPCProcessRemove, func(_ rpc.Call, p *koewire.ProcessRemoveParams) (*koewire.ProcessRemoveResult, error) {
		return nil, s.Remove(p.ProjectID, p.ProcessID)
	})
}
