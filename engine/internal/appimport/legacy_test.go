// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"context"
	"errors"
	"testing"

	"koecode.ai/engine/internal/rpc"
	"koecode.ai/engine/internal/wire/koewire"
)

// A second import of a project, of the global layers, of the pictures or of
// the loose sessions while one runs is a conflict, so two never mix; once it ends the next one
// runs.
func TestLegacyImportInProgress(t *testing.T) {
	const id = "5e0b7c2a-1d3f-4a6b-8c9d-0e1f2a3b4c5d"
	li := &Legacy{AppDir: t.TempDir(), Prefs: func(context.Context) ([]byte, error) { return nil, errors.New("not read") }}
	ctx := context.Background()
	for _, c := range []struct {
		key string
		run func() error
	}{
		{id, func() error { _, err := li.ImportProject(ctx, id); return err }},
		{legacyGlobalKey, func() error { _, err := li.ImportGlobal(ctx); return err }},
		{legacyLooseKey, func() error { _, err := li.ImportLooseSessions(ctx); return err }},
		{legacyPicturesKey, func() error { _, err := li.ImportProjectImages(ctx); return err }},
	} {
		if !li.busy.take(c.key) {
			t.Fatalf("%s busy", c.key)
		}
		if code := rpc.Code(c.run()); code != koewire.RPCErrorCodeConflict {
			t.Errorf("%s in progress: %s, want conflict", c.key, code)
		}
		li.busy.release(c.key)
		if code := rpc.Code(c.run()); code == koewire.RPCErrorCodeConflict {
			t.Errorf("%s after the first ended: conflict", c.key)
		}
	}
}
