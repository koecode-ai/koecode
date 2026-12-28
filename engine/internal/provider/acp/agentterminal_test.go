// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package acp

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"koecode.ai/engine/internal/host"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/term"
	"koecode.ai/engine/internal/testutil/fakeacp/script"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// The catalogue decides whether a session of an agent opens in the agent's
// own terminal: only an entry that names a terminal the catalogue was
// given (qwen), on a system its profile passed on, with its CLI installed
// at the profile's minimum version or newer, and no start in it that
// timed out with this same CLI. A timeout is remembered until the CLI's
// version changes.
func TestCatalogTerminal(t *testing.T) {
	if !ownPATH {
		t.Skip("the CLIs are looked up in the machine's PATH")
	}
	opener := func(context.Context, provider.SessionConfig, provider.Host, string) (provider.Session, error) {
		return nil, errors.New("not opened here")
	}
	// The systems of Qwen Code's profile (qwen.Systems): where its
	// recordings passed.
	terminal := Terminal{Open: opener, MinVersion: agentkit.NewVersion(0, 29, 9), Systems: []string{"darwin", "linux", "windows"}}
	var mu sync.Mutex
	version := "0.29.9"
	reads := 0
	setVersion := func(v string) {
		mu.Lock()
		version = v
		mu.Unlock()
	}
	catalog := func(t *testing.T, terminals map[string]Terminal, system string) (*Catalog, pathShell) {
		t.Helper()
		sh := newPathShell(t)
		c, err := NewCatalog(CatalogOptions{Shell: sh.shell, Terminals: terminals, System: system,
			Version: func(context.Context, string) (string, error) {
				mu.Lock()
				defer mu.Unlock()
				reads++
				if version == "" {
					return "", errors.New("no version")
				}
				return "Qwen Code " + version + "\n", nil
			}})
		if err != nil {
			t.Fatal(err)
		}
		return c, sh
	}
	ctx := context.Background()
	with := map[string]Terminal{"qwen": terminal}

	t.Run("Copilot package changes without replacing the launcher", func(t *testing.T) {
		profile := terminal
		profile.MinVersion = agentkit.NewVersion(1, 0, 128)
		c, sh := catalog(t, map[string]Terminal{"copilot": profile}, "linux")
		sh.install(t, "copilot")
		setVersion("1.0.30")
		if _, ok := c.Terminal(ctx, "copilot"); ok {
			t.Fatal("old package selected")
		}
		setVersion("1.0.129")
		if choice, ok := c.Terminal(ctx, "copilot"); !ok || choice.Version != "1.0.129" {
			t.Fatalf("cached package: %+v", choice)
		}
		setVersion("1.0.128")
		if _, _, ok := c.UsageCLI(ctx, "copilot", agentkit.NewVersion(1, 0, 129)); ok {
			t.Fatal("usage used a stale package version")
		}
	})
	t.Run("profile", func(t *testing.T) {
		setVersion("0.29.9")
		for _, system := range terminal.Systems {
			c, sh := catalog(t, nil, system)
			sh.install(t, "qwen")
			if _, ok := c.Terminal(ctx, "qwen"); ok {
				t.Fatalf("%s: a terminal chosen with no profile given", system)
			}
			c, sh = catalog(t, with, system)
			sh.install(t, "qwen")
			sh.install(t, "gemini")
			choice, ok := c.Terminal(ctx, "qwen")
			if !ok || choice.Exe != filepath.Join(sh.bin, "qwen") || choice.Version != "0.29.9" {
				t.Fatalf("%s: Terminal: %+v, %v", system, choice, ok)
			}
			if _, ok := c.Terminal(ctx, "gemini"); ok {
				t.Fatalf("%s: a terminal chosen for an agent whose entry names none", system)
			}
			if _, ok := c.Terminal(ctx, "nobody"); ok {
				t.Fatalf("%s: a terminal chosen for an unknown agent", system)
			}
		}
	})
	t.Run("system", func(t *testing.T) {
		setVersion("0.29.9")
		// Every other system Go builds for (go tool dist list) stays on
		// ACP: the profile does not name it.
		for _, system := range []string{"aix", "android", "dragonfly", "freebsd", "illumos", "ios", "js", "netbsd", "openbsd", "plan9", "solaris", "wasip1"} {
			c, sh := catalog(t, with, system)
			sh.install(t, "qwen")
			if _, ok := c.Terminal(ctx, "qwen"); ok {
				t.Fatalf("a terminal chosen on %s", system)
			}
		}
	})
	t.Run("not installed", func(t *testing.T) {
		c, _ := catalog(t, with, "darwin")
		if _, ok := c.Terminal(ctx, "qwen"); ok {
			t.Fatal("a terminal chosen with no CLI")
		}
	})
	t.Run("version", func(t *testing.T) {
		for _, c := range []struct {
			version string
			want    bool
		}{{"0.29.8", false}, {"0.29.9-preview.1", false}, {"0.29.9", true}, {"0.29.10", true}, {"0.30.0", true}, {"", false}} {
			setVersion(c.version)
			cat, sh := catalog(t, with, "darwin")
			sh.install(t, "qwen")
			if _, ok := cat.Terminal(ctx, "qwen"); ok != c.want {
				t.Fatalf("version %q: chosen %v, want %v", c.version, ok, c.want)
			}
		}
	})
	t.Run("a timeout is remembered until the version changes", func(t *testing.T) {
		setVersion("0.29.9")
		c, sh := catalog(t, with, "darwin")
		sh.install(t, "qwen")
		if _, ok := c.Terminal(ctx, "qwen"); !ok {
			t.Fatal("not chosen")
		}
		mu.Lock()
		before := reads
		mu.Unlock()
		c.TerminalFailed(ctx, "qwen", texts.AgentTerminalUnavailable("Qwen Code"))
		if _, ok := c.Terminal(ctx, "qwen"); ok {
			t.Fatal("chosen after its start failed with the same CLI")
		}
		mu.Lock()
		if reads != before {
			t.Fatalf("the version was read again (%d reads) for the same file", reads-before)
		}
		mu.Unlock()
		// A new CLI in its place: its file changes, its version is read again.
		setVersion("0.30.0")
		later := time.Now().Add(time.Hour)
		if err := os.Chtimes(filepath.Join(sh.bin, "qwen"), later, later); err != nil {
			t.Fatal(err)
		}
		if choice, ok := c.Terminal(ctx, "qwen"); !ok || choice.Version != "0.30.0" {
			t.Fatalf("not chosen once the CLI changed: %+v, %v", choice, ok)
		}
	})
}

// terminalStub is a session opened in an agent's terminal: Open returns it
// as it is.
type terminalStub struct {
	provider.Session
	cfg provider.SessionConfig
	exe string
}

func (terminalStub) Close() error { return nil }

// An interactive session of an agent the catalogue gives a terminal opens
// there; a plan agent, a read of the history and an agent with no terminal
// chosen open over ACP, with no status line. A terminal that cannot open
// (a machine's defaults file that cannot be read) and a start in it that
// failed (SessionConfig.StartFallback) open
// the same conversation over ACP with a status line that says why.
func TestOpenTerminal(t *testing.T) {
	type rigged struct {
		*rig
		opened []terminalStub
		failed []koewire.Text
	}
	newTerminalRig := func(t *testing.T, chosen bool, openErr error) *rigged {
		r := &rigged{rig: newRig(t, script.Script{})}
		r.p.opts.Terminal = func(_ context.Context, id string) (TerminalChoice, bool) {
			if !chosen || id != "fake" {
				return TerminalChoice{}, false
			}
			return TerminalChoice{Exe: "/opt/fake/qwen", Terminal: Terminal{
				Open: func(_ context.Context, cfg provider.SessionConfig, _ provider.Host, exe string) (provider.Session, error) {
					if openErr != nil {
						return nil, openErr
					}
					s := terminalStub{cfg: cfg, exe: exe}
					r.opened = append(r.opened, s)
					return s, nil
				}}}, true
		}
		r.p.opts.TerminalFailed = func(_ context.Context, id string, reason koewire.Text) {
			if id == "fake" {
				r.failed = append(r.failed, reason)
			}
		}
		return r
	}
	// overACP checks that ps is an ACP session, with the status line want
	// (zero: none) before its first turn.
	overACP := func(t *testing.T, ps provider.Session, want koewire.Text) {
		t.Helper()
		s, ok := ps.(*session)
		if !ok {
			t.Fatalf("opened %T, want an ACP session", ps)
		}
		if err := s.SendPrompt(context.Background(), provider.Prompt{Text: "hi", NewTurn: true}); err != nil {
			t.Fatal(err)
		}
		var lines []koewire.Text
		for _, ev := range until(t, s, provider.EvProcessingFinished) {
			if ev.Kind == provider.EvNotification && ev.Source == provider.StatusLineSource {
				lines = append(lines, ev.Error)
			}
		}
		switch {
		case want.Code == "" && len(lines) != 0:
			t.Fatalf("status lines %+v, want none", lines)
		case want.Code != "" && (len(lines) != 1 || lines[0].Code != want.Code || lines[0].Text != want.Text):
			t.Fatalf("status lines %+v, want %+v", lines, want)
		}
	}

	t.Run("interactive", func(t *testing.T) {
		r := newTerminalRig(t, true, nil)
		ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake"})
		if err != nil {
			t.Fatal(err)
		}
		s, ok := ps.(terminalStub)
		if !ok || len(r.opened) != 1 || s.exe != "/opt/fake/qwen" || s.cfg.Agent != "fake" {
			t.Fatalf("opened %T %+v, want the agent's terminal with the CLI chosen", ps, s)
		}
	})
	t.Run("plan agent", func(t *testing.T) {
		r := newTerminalRig(t, true, nil)
		ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake", PlanAgent: &provider.PlanPolicy{}})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.opened) != 0 {
			t.Fatal("a plan agent opened in the agent's terminal")
		}
		if _, ok := ps.(*session); !ok {
			t.Fatalf("opened %T, want an ACP session", ps)
		}
	})
	t.Run("history only", func(t *testing.T) {
		r := newTerminalRig(t, true, nil)
		ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake", HistoryOnly: true, AgentSessionID: "conv"})
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := ps.(*session); !ok || len(r.opened) != 0 {
			t.Fatalf("opened %T, want an ACP session", ps)
		}
	})
	t.Run("no terminal chosen", func(t *testing.T) {
		r := newTerminalRig(t, false, nil)
		ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake"})
		if err != nil {
			t.Fatal(err)
		}
		overACP(t, ps, koewire.Text{})
	})
	t.Run("untrusted folder", func(t *testing.T) {
		r := newTerminalRig(t, true, provider.ErrFolderUntrusted)
		ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake"})
		if err != nil {
			t.Fatal(err)
		}
		overACP(t, ps, texts.AgentTerminalUntrusted("Fake"))
		if len(r.failed) != 0 {
			t.Fatal("folder trust disabled the terminal for other sessions")
		}
	})
	t.Run("the terminal cannot open", func(t *testing.T) {
		r := newTerminalRig(t, true, errors.New("qwen: the machine's system defaults file cannot be read"))
		ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake"})
		if err != nil {
			t.Fatal(err)
		}
		overACP(t, ps, texts.AgentTerminalUnavailable("Fake"))
		if len(r.failed) != 0 {
			t.Fatal("a terminal that could not open was remembered as failed")
		}
	})
	reason := texts.AgentTerminalUnavailable("Fake")
	for _, c := range []struct {
		name       string
		cause      error
		remembered int
	}{
		{"fallback by the start bound", context.DeadlineExceeded, 1},
		{"fallback by a refused option", errors.New("closed"), 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newTerminalRig(t, true, nil)
			ps, err := r.Open(r.p, nil, "s1", provider.SessionConfig{Agent: "fake",
				StartFallback: &provider.FallbackError{Reason: reason, Err: c.cause}})
			if err != nil {
				t.Fatal(err)
			}
			if len(r.opened) != 0 {
				t.Fatal("the terminal that did not start was opened again")
			}
			if len(r.failed) != c.remembered || len(r.failed) > 0 && r.failed[0].Code != reason.Code {
				t.Fatalf("the catalogue was told %+v", r.failed)
			}
			overACP(t, ps, reason)
		})
	}
}

type gatedProbe struct {
	provider.Spawner
	started chan struct{}
	release chan struct{}
}

func (g gatedProbe) StartPiped(slot string, spec term.Spec) (*term.Piped, error) {
	g.started <- struct{}{}
	<-g.release
	return g.Spawner.StartPiped(slot, spec)
}

func TestTerminalModeDiscovery(t *testing.T) {
	for id, command := range map[string]string{"antigravity": "agy", "copilot": "copilot"} {
		t.Run(id, func(t *testing.T) {
			sc := script.Script{}
			want := []koewire.PermissionMode{"default"}
			if id == "antigravity" {
				sc.Modes = []byte(agyModes)
				want = append(want, "acceptEdits", "autoMode", "plan")
			}
			r := newRig(t, sc)
			a, err := r.p.opts.Agents(t.Context(), "fake")
			if err != nil {
				t.Fatal(err)
			}
			a.ID, a.ModeIDs = id, agentModeIDs(command)
			changed := make(chan struct{}, 8)
			c, err := NewCatalog(CatalogOptions{OnChange: func() { changed <- struct{}{} }})
			if err != nil {
				t.Fatal(err)
			}
			choice := TerminalChoice{Exe: a.Command, Version: "1.6.0", catalog: c}
			choice.Open = func(context.Context, provider.SessionConfig, provider.Host, string) (provider.Session, error) {
				return terminalStub{}, nil
			}
			r.p.opts.Terminal = func(context.Context, string) (TerminalChoice, bool) { return choice, true }
			owner := host.SessionOwner("test")
			if err := r.Procs.Open(owner); err != nil {
				t.Fatal(err)
			}
			defer r.Procs.CloseOwner(context.Background(), owner)
			gate := gatedProbe{r.Procs.For(owner), make(chan struct{}, 8), make(chan struct{})}
			release := sync.OnceFunc(func() { close(gate.release) })
			defer release()
			open := func() {
				done := make(chan provider.Session, 1)
				go func() {
					s, _ := r.p.openTerminal(t.Context(), provider.SessionConfig{Spawner: gate}, nil, a)
					done <- s
				}()
				select {
				case s := <-done:
					if _, ok := s.(terminalStub); !ok {
						t.Fatalf("opened %T", s)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("terminal waited for discovery")
				}
			}
			wait := func(ch chan struct{}) {
				select {
				case <-ch:
				case <-time.After(10 * time.Second):
					t.Fatal("missing discovery event")
				}
			}
			open()
			wait(gate.started)
			open()
			release()
			wait(changed)
			open()
			var modes []koewire.PermissionMode
			for _, info := range c.Snapshot() {
				if info.ID == id {
					modes = info.PermissionModes
				}
			}
			if !slices.Equal(modes, want) || len(script.Requests(t, r.log, "session/new")) != 1 || len(script.Requests(t, r.log, "session/prompt")) != 0 {
				t.Fatalf("modes %v, methods %v", modes, script.Methods(t, r.log))
			}
			choice.Version = "1.6.1"
			open()
			wait(gate.started)
			wait(changed)
			c.Report(id, provider.AgentLoginRequired, koewire.Text{})
			wait(changed)
			c.Report(id, provider.AgentLoginOK, koewire.Text{})
			wait(changed)
			open()
			wait(gate.started)
			wait(changed)
			if len(script.Requests(t, r.log, "session/new")) != 3 {
				t.Fatal("expected one check per version and login")
			}
		})
	}
}

func TestLiveModesOverrideTerminalProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := NewCatalog(CatalogOptions{})
		if err != nil {
			t.Fatal(err)
		}
		a := Agent{ID: "antigravity"}
		choice := TerminalChoice{Exe: "agy", Version: "1.6.0"}
		release := make(chan struct{})
		calls := 0
		probe := func() (terminalAnnouncement, error) {
			calls++
			<-release
			return terminalAnnouncement{modes: []koewire.PermissionMode{"default", "bypassPermissions"}}, nil
		}
		c.learnModes(a, choice, probe)
		synctest.Wait()
		c.ReportModes(a.ID, []koewire.PermissionMode{"default"})
		close(release)
		synctest.Wait()
		c.learnModes(a, choice, probe)
		synctest.Wait()
		if calls != 1 || !slices.Equal(c.modes[a.ID], []koewire.PermissionMode{"default"}) {
			t.Fatalf("calls %d, modes %v", calls, c.modes[a.ID])
		}
	})
}

func TestUsageCLIVersion(t *testing.T) {
	if !ownPATH {
		t.Skip("requires a private PATH")
	}
	for _, version := range []string{"1.5.0", "1.6.0"} {
		sh := newPathShell(t)
		sh.install(t, "agy")
		c, err := NewCatalog(CatalogOptions{Shell: sh.shell, Version: func(context.Context, string) (string, error) { return version, nil }})
		if err != nil {
			t.Fatal(err)
		}
		exe, _, ok := c.UsageCLI(t.Context(), "antigravity", agentkit.NewVersion(1, 6, 0))
		if ok != (version == "1.6.0") || ok && exe != filepath.Join(sh.bin, "agy") {
			t.Fatal(version, exe, ok)
		}
	}
}
