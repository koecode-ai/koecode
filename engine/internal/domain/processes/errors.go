// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package processes

import (
	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// A failure of a process operation that a client is told is an *rpc.Error: its
// code and English message (KoeWire), and Detail, the reason as a Text a person
// reads (RpcError.detail); nil when the code says enough.

func errNameRequired() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "missing `name`", texts.ProcessErrorNameRequired())
}

func errCommandRequired() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "missing `command`", texts.ProcessErrorCommandRequired())
}

func errNameTaken(name string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "there is already a process called '"+name+"' in this project", texts.ProcessErrorNameTaken(name))
}

func errIDTaken(id string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "process "+id+" already exists in another project", texts.ProcessErrorIDTaken())
}

func errNoRoot() *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeInvalidParams, "the project has no root folder; pass an absolute `folder`", texts.ProcessErrorNoRoot())
}

func errFolderMissing(path string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeUnavailable, "folder does not exist: "+path, texts.ProcessErrorFolderMissing(path))
}

func errLaunch(command string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeUnavailable, "could not launch: "+command, texts.ProcessErrorLaunch(command))
}

func errProcessNotFound(id string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeNotFound, "no process "+id+" in this project", texts.ProcessErrorNotFound())
}

func errProjectNotFound(id string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeNotFound, "project "+id+" does not exist", texts.ProjectNotFound(id))
}

// errBadID is a caller's bug: the code says enough.
func errBadID(id string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeInvalidParams, "process_id is not a UUID: "+id)
}

func errSlotBusy(name string) *rpc.Error {
	return rpc.Fail(koewire.RPCErrorCodeConflict, "another process, renamed while running, still runs as '"+name+"'", texts.ProcessErrorSlotBusy(name))
}

// errNeverRun has no output to show: the code says enough.
func errNeverRun(id string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeNotFound, "process "+id+" has not run since the engine started")
}

// errStopping: the engine is going away, the code says enough.
func errStopping() *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeUnavailable, "the engine is shutting down")
}

// errImporting: the app's import of the project is replacing its
// processes; the code says enough.
func errImporting(projectID string) *rpc.Error {
	return rpc.New(koewire.RPCErrorCodeConflict, "project "+projectID+" is being imported from the app; start the process once the import is done")
}
