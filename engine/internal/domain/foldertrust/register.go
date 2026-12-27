// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package foldertrust

import (
	"path/filepath"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// Register registers the handlers of the folder_trust.* methods in reg, as
// every domain area does. The registry checks the role (only the engine's
// own computer: cli, desktop_app, mac_app).
func Register(reg *rpc.Registry, store *Store) {
	rpc.Handle(reg, koewire.RPCFolderTrustStatus, func(_ rpc.Call, p *koewire.FolderTrustStatusParams) (*koewire.FolderTrustStatusResult, error) {
		if !filepath.IsAbs(p.Path) {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%v", ErrFolder)
		}
		return &koewire.FolderTrustStatusResult{Decision: store.Decision(p.Path)}, nil
	})
	rpc.Handle(reg, koewire.RPCFolderTrustSet, func(_ rpc.Call, p *koewire.FolderTrustSetParams) (*koewire.FolderTrustSetResult, error) {
		if !filepath.IsAbs(p.Path) {
			return nil, rpc.Errorf(koewire.RPCErrorCodeInvalidParams, "%v", ErrFolder)
		}
		if err := store.Set(p.Path, p.Trusted, ByUser); err != nil {
			return nil, rpc.Errorf(koewire.RPCErrorCodeUnavailable, "keep the folder's trust: %v", err)
		}
		return &koewire.FolderTrustSetResult{Decision: store.Decision(p.Path)}, nil
	})
}
