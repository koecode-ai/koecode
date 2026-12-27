// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package tools

import (
	"fmt"
	"testing"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/claudecode"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/wire/koewire"
)

type benchmarkRecipients struct {
	*session.Manager
	all []koewire.Session
}

func (r benchmarkRecipients) Sessions() []koewire.Session { return r.all }

// Isolate address generation (all visible, only projects persisted) and
// registry size (one visible, all persisted). The combined case also
// includes reading the sessions from the manager.
func BenchmarkListRecipients(b *testing.B) {
	for _, n := range []int{210, 1000} {
		for _, scenario := range []string{"addresses", "registry", "combined"} {
			b.Run(fmt.Sprintf("%d/%s", n, scenario), func(b *testing.B) {
				dir := b.TempDir()
				store, _, err := session.OpenStore(dir, nil)
				if err != nil {
					b.Fatal(err)
				}
				var all []koewire.Session
				err = store.Update(func(reg *session.Registry) error {
					for i := range 13 {
						reg.Projects = append(reg.Projects, koewire.Project{ID: fmt.Sprintf("p%d", i), Name: fmt.Sprintf("Project%d", i)})
					}
					for i := range n {
						s := koewire.Session{ID: fmt.Sprintf("s%d", i), Name: fmt.Sprintf("Name%d", i%19), ProjectID: &reg.Projects[i%13].ID, Kind: koewire.SessionKindAgent}
						if scenario != "registry" || i == 0 {
							s.ProviderCapabilities = []koewire.ProviderCapability{koewire.ProviderCapabilityCrossSessionMessaging}
						}
						all = append(all, s)
						if scenario != "addresses" {
							reg.Sessions = append(reg.Sessions, session.Record{Session: s})
						}
					}
					return nil
				})
				if err != nil {
					b.Fatal(err)
				}
				m, err := session.NewManager(session.Config{StateDir: dir, Providers: []provider.Provider{claudecode.New(claudecode.Options{})}})
				if err != nil {
					b.Fatal(err)
				}
				defer m.Shutdown(b.Context())
				var source Sessions = benchmarkRecipients{m, all}
				if scenario == "combined" {
					source = m
					if rows := m.Sessions(); len(rows) != n || !canMessage(rows[0]) {
						b.Fatal("missing saved recipients")
					}
				}
				t := &Tools{deps: Deps{Sessions: source}}
				for b.Loop() {
					if _, err := t.listRecipients(Call{}, nil); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
