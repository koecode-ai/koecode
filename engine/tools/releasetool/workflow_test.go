// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// needs is one job or a list of them.
type needs []string

func (n *needs) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode {
		*n = needs{node.Value}
		return nil
	}
	return node.Decode((*[]string)(n))
}

type workflow struct {
	On          map[string]any
	Permissions map[string]string
	Env         map[string]string
	Jobs        map[string]struct {
		Strategy struct {
			FailFast *bool `yaml:"fail-fast"`
			Matrix   struct{ Checks []string }
		}
		Needs                 needs
		If, Environment, Uses string
		RunsOn                string `yaml:"runs-on"`
		Permissions, Env      map[string]string
		With                  map[string]any
		Steps                 []struct {
			Run, If, Uses string
			With          map[string]any
			Env           map[string]string
		}
	}
}

func readWorkflow(t *testing.T, name string) (workflow, string) {
	t.Helper()
	data, err := os.ReadFile("../../../.github/workflows/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var w workflow
	if err := yaml.Unmarshal(data, &w); err != nil {
		t.Fatal(err)
	}
	return w, string(data)
}

// The workflow that holds secrets: who starts it, what it may do and what
// never reaches it. Its code is not executed here.
func TestReleaseWorkflows(t *testing.T) {
	for name, permissions := range map[string]map[string]string{
		"release.yml": {"contents": "read"},
	} {
		t.Run(name, func(t *testing.T) {
			w, text := readWorkflow(t, name)
			if len(w.On) != 1 || w.On["workflow_dispatch"] == nil {
				t.Error("run by hand only")
			}
			if !reflect.DeepEqual(w.Permissions, permissions) {
				t.Errorf("default permissions %v, want %v", w.Permissions, permissions)
			}
			jobs := strings.Split(text[strings.Index(text, "\njobs:\n"):], "\n    steps:\n")
			for job, j := range w.Jobs {
				// Azure and Google trust the OIDC token of the environment.
				oidc := false
				for _, s := range j.Steps {
					oidc = oidc || s.Uses == "./.github/actions/windows-signing" || strings.HasPrefix(s.Uses, "google-github-actions/auth@")
				}
				want := permissions
				if oidc {
					want = map[string]string{"id-token": "write"}
					for k, v := range permissions {
						want[k] = v
					}
				}
				if j.Permissions == nil {
					j.Permissions = permissions
				}
				if !reflect.DeepEqual(j.Permissions, want) || oidc && j.Environment != "release" {
					t.Errorf("%s: permissions %v in environment %q, want %v", job, j.Permissions, j.Environment, want)
				}
				var signs, cleans bool
				read := fmt.Sprint(j.Env, j.Steps)
				// What a build runs of others never has the key that notarizes and uploads, nor Android's.
				if strings.Contains(read, "scripts/release build") && regexp.MustCompile(`secrets\.KOECODE_(NOTARY|UPLOAD)_`).MatchString(read) {
					t.Errorf("%s: builds with a key that is only for signing apart", job)
				}
				// Anybody who can write to the repository changes its variables.
				for _, v := range regexp.MustCompile(`vars\.(\w+)`).FindAllStringSubmatch(read, -1) {
					if j.Environment != "release" && v[1] != "KOECODE_TELEMETRYDECK_APP_ID_DESKTOP" && v[1] != "KOECODE_TELEMETRYDECK_NAMESPACE" {
						t.Errorf("%s reads %s outside the environment", job, v[1])
					}
				}
				for _, s := range j.Steps {
					if strings.HasPrefix(s.Uses, "actions/setup-go@") && s.With["cache"] != false ||
						strings.HasPrefix(s.Uses, "actions/setup-node@") && s.With["package-manager-cache"] != false ||
						strings.HasPrefix(s.Uses, "actions/cache") || s.With["cache"] != nil && s.With["cache"] != false {
						t.Errorf("%s: a cache, which other runs can write", job)
					}
					signs = signs || s.Uses == "./.github/actions/apple-signing"
					cleans = cleans || s.Run == "scripts/apple-signing.sh cleanup" && s.If == "${{ always() }}"
					// What another job of the run ends is not kept. The rest waits for the stores.
					if strings.HasPrefix(s.Uses, "actions/upload-artifact@") {
						var want any = 1
						if strings.HasPrefix(s.With["name"].(string), "KoeCode-") {
							want = "${{ env.RETENTION_DAYS }}"
						}
						if s.With["retention-days"] != want {
							t.Errorf("%s: %s is kept %v days, want %v", job, s.With["name"], s.With["retention-days"], want)
						}
					}
					if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["persist-credentials"] != false {
						t.Errorf("%s: the checkout keeps GitHub's token", job)
					}
				}
				if signs != cleans {
					t.Errorf("%s: a keychain that is not always deleted", job)
				}
			}
			// Each block goes from one job's steps to the next job's, whose settings are outside the steps.
			for _, block := range jobs[:len(jobs)-1] {
				header := block[strings.LastIndex(block, "\n\n  ")+1:]
				if strings.Contains(header, "secrets.") {
					t.Errorf("a secret given to a whole job:\n%s", header)
				}
			}
			for _, never := range []string{
				"KOECODE_RELEASE_KEY", "TAURI_SIGNING_", "GENERATE_APPCAST", "aws", "secrets: inherit", "contents: write",
			} {
				if strings.Contains(text, never) {
					t.Errorf("%s has no place on GitHub: updates are signed and published from the publisher's machine", never)
				}
			}
			for _, uses := range regexp.MustCompile(`(?m)uses: (\S+)`).FindAllStringSubmatch(text, -1) {
				if !strings.HasPrefix(uses[1], "./") && !regexp.MustCompile(`@[0-9a-f]{40}$`).MatchString(uses[1]) {
					t.Errorf("%s is not pinned to a commit", uses[1])
				}
			}
		})
	}
}

// Nothing builds before the versions are checked, nor from anything but a tag.
func TestReleaseWorkflowStartsFromATag(t *testing.T) {
	builds, _ := readWorkflow(t, "release.yml")
	if builds.Jobs["plan"].If != "${{ github.ref_type == 'tag' }}" || !strings.Contains(builds.Jobs["plan"].Steps[1].Run, "scripts/release check") {
		t.Error("check the versions, on a tag, before starting any build")
	}
	for name, job := range builds.Jobs {
		// The second halves of an app only follow their first.
		if name != "plan" && name != "windows" && name != "mac" && name != "android" && !storeJobs[name] && !strings.HasPrefix(job.If, "${{ contains(fromJSON(needs.plan.outputs.pieces), '") {
			t.Errorf("%s runs whatever the plan says", name)
		}
	}
	// Up to Python 3.12, argparse refuses the pieces after an option.
	if !strings.Contains(builds.Jobs["plan"].Steps[1].Run, `scripts/release check "${pieces[@]}" --tag "$GITHUB_REF_NAME" --json`) {
		t.Error("the pieces go before the options, and the tag tells which build numbers are taken")
	}
	if builds.Jobs["plan"].Steps[0].With["fetch-depth"] != 0 {
		t.Error("plan: without the other tags no build number is taken")
	}
	if days := builds.Env["RETENTION_DAYS"]; days != "${{ contains(github.ref_name, 'rehearsal') && 5 || 30 }}" {
		t.Errorf("a version kept for %s days", days)
	}
}

var storeJobs = map[string]bool{"app-store-connect": true, "google-play": true}

// The stores get a version only when all that was asked for is good, never a
// rehearsal, each in a job of its own that builds nothing and reads only its
// credential.
func TestStoresGetOnlyAGoodVersion(t *testing.T) {
	builds, _ := readWorkflow(t, "release.yml")
	for name, want := range map[string]struct {
		piece string
		reads []string
	}{
		"app-store-connect": {"ios", []string{"secrets.KOECODE_NOTARY_ISSUER_ID", "secrets.KOECODE_NOTARY_KEY", "secrets.KOECODE_NOTARY_KEY_ID"}},
		"google-play":       {"android", []string{"vars.KOECODE_PLAY_IDENTITY_PROVIDER", "vars.KOECODE_PLAY_SERVICE_ACCOUNT"}},
	} {
		job := builds.Jobs[name]
		condition := "${{ !cancelled() && !contains(needs.*.result, 'failure') && !contains(needs.*.result, 'cancelled') && " +
			"needs." + want.piece + ".result == 'success' && !contains(github.ref_name, 'rehearsal') }}"
		if job.If != condition {
			t.Errorf("%s runs if %s", name, job.If)
		}
		for other := range builds.Jobs {
			if !storeJobs[other] && !slices.Contains(job.Needs, other) {
				t.Errorf("%s does not wait for %s", name, other)
			}
		}
		if len(job.Needs) != len(builds.Jobs)-len(storeJobs) {
			t.Errorf("%s waits for %v: one store does not wait for the other", name, job.Needs)
		}
		text := fmt.Sprint(job.Env, job.Steps)
		read := regexp.MustCompile(`(?:secrets|vars)\.\w+`).FindAllString(text, -1)
		slices.Sort(read)
		if !slices.Equal(read, want.reads) {
			t.Errorf("%s reads %v, want %v", name, read, want.reads)
		}
		for _, s := range job.Steps {
			if s.Run != "" && s.Run != `scripts/release store `+want.piece+` --tag "$GITHUB_REF_NAME" --from "$RUNNER_TEMP/`+want.piece+`"` {
				t.Errorf("%s runs %s", name, s.Run)
			}
		}
	}
	for name, job := range builds.Jobs {
		if !storeJobs[name] && strings.Contains(fmt.Sprint(job.Steps), "scripts/release store") {
			t.Errorf("%s sends to a store", name)
		}
	}
}

// A version's tests run on GitHub, macOS included, whatever runner the
// repository has for the rest: github.event_name is the caller's in a called
// workflow, so the version has to say it.
func TestReleaseTestsRunOnGitHub(t *testing.T) {
	builds, _ := readWorkflow(t, "release.yml")
	if tests := builds.Jobs["engine-tests"]; tests.Uses != "./.github/workflows/engine-ci.yml" || tests.With["github-runners"] != true {
		t.Errorf("engine-tests: uses %s with %v", tests.Uses, tests.With)
	}
	ci, _ := readWorkflow(t, "engine-ci.yml")
	if on := ci.Jobs["linux"].RunsOn; !strings.HasPrefix(on, "${{ !inputs.github-runners && ") || !strings.HasSuffix(on, " || 'ubuntu-latest' }}") {
		t.Errorf("linux runs on %s", on)
	}
	if mac := ci.Jobs["macos"]; mac.If != "${{ inputs.github-runners || !vars.KOECODE_RUNNER_LINUX }}" || mac.RunsOn != "macos-latest" {
		t.Errorf("macos runs on %s if %s", mac.RunsOn, mac.If)
	}
}

// A failed group must leave the other checks running. Only the group
// building release binaries has a Linux artifact to upload.
func TestLinuxChecksCoverEveryStepOnce(t *testing.T) {
	ci, _ := readWorkflow(t, "engine-ci.yml")
	job := ci.Jobs["linux"]
	if fast := job.Strategy.FailFast; fast == nil || *fast {
		t.Error("one failed group cancels the other checks")
	}
	checks := strings.Fields(strings.Join(job.Strategy.Matrix.Checks, " "))
	slices.Sort(checks)
	if strings.Join(checks, " ") != "1 2 3 4 5 6 7" {
		t.Errorf("Linux checks: %v", checks)
	}
	var runs, uploads int
	for _, step := range job.Steps {
		if step.Run == "scripts/ci.sh ${{ matrix.checks }}" {
			runs++
		}
		if strings.HasPrefix(step.Uses, "actions/upload-artifact@") && step.If == "contains(matrix.checks, '6')" {
			uploads++
		}
	}
	if runs != 1 || uploads != 1 {
		t.Errorf("want one check command and one upload limited to step 6, got %d and %d", runs, uploads)
	}
}
