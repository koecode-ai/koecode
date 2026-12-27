// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build unix

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/release"
)

// fakeEngine says a version as the engine does and carries a public key.
const fakeEngine = `package main

import "fmt"

var tag, key string

func main() { fmt.Println("koecode", tag, "(fake; "+key+")") }
`

// publish.sh against a stand-in for the aws CLI that only records its calls:
// a pre-release, and a release without one of its binaries, are refused with
// nothing uploaded.
func TestPublishRefusesAnIncompleteRelease(t *testing.T) {
	pub, _, pemKey := testKey(t)
	tmp := t.TempDir()
	write := func(name, text string, mode os.FileMode) string {
		t.Helper()
		p := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil { //nolint:gosec // G301: a test folder
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), mode); err != nil {
			t.Fatal(err)
		}
		return p
	}
	key := write("release.key", pemKey, 0o600)
	write("bin/aws", "#!/bin/sh\necho \"$*\" >>\"$AWS_CALLS\"\n", 0o755)
	src := write("src/main.go", fakeEngine, 0o600)

	var all []string
	for _, b := range release.Binaries {
		all = append(all, b.File)
	}
	const stable, beta = "v3.0.0", "v3.0.0-beta.1"
	exe := filepath.Join(tmp, "koecode")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.tag="+stable+" -X main.key="+release.EncodePublicKey(pub), "-o", exe, src)
	cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	built, _ := os.ReadFile(exe)

	for _, c := range []struct {
		name, tag string
		files     []string
		refused   string // "" when it publishes
	}{
		{"complete", stable, all, ""},
		{"incomplete", stable, all[1:], "missing binaries"},
		{"pre-release", beta, all, "is not a release tag"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dist := t.TempDir()
			for _, f := range c.files {
				if err := os.WriteFile(filepath.Join(dist, f), built, 0o755); err != nil { //nolint:gosec // G306: executables
					t.Fatal(err)
				}
			}
			calls := filepath.Join(t.TempDir(), "calls")
			cmd := exec.Command("bash", "../../packaging/publish.sh", "--publish", "--endpoint-url", "http://127.0.0.1:9",
				"--bucket", "test", "--test-key", "--no-notarize", "--key", key, "--from-dist", dist, c.tag)
			cmd.Env = append(os.Environ(), "PATH="+filepath.Join(tmp, "bin")+":"+os.Getenv("PATH"), "AWS_CALLS="+calls, "AWS_PROFILE=")
			out, err := cmd.CombinedOutput()
			data, _ := os.ReadFile(calls)
			uploads := ""
			for _, line := range strings.Split(string(data), "\n") {
				if strings.HasPrefix(line, "s3 cp ") {
					uploads += line[strings.LastIndex(line, " ")+1:] + "\n"
				}
			}
			if c.refused != "" {
				if err == nil || !strings.Contains(string(out), c.refused) || uploads != "" {
					t.Fatalf("err %v, uploads %q, output:\n%s", err, uploads, out)
				}
				return
			}
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			files := []string{"stable.json", "stable.json.sig", "install.sh", "install.ps1"}
			for _, f := range all {
				files = append(files, "releases/"+c.tag+"/"+f)
			}
			for _, f := range files {
				if !strings.Contains(uploads, "/"+f+"\n") {
					t.Errorf("no %s in the uploads:\n%s", f, uploads)
				}
			}
			if n := strings.Count(uploads, "\n"); n != len(files) {
				t.Errorf("%d uploads, want %d:\n%s", n, len(files), uploads)
			}
		})
	}
}

// publish.sh --dry-run --from-dist signs the binaries GitHub built with the
// release key and checks them, before anything of a version is published. It
// runs in a copy of the module whose release keys are of this test.
func TestDryRunSignsWhatIsPublished(t *testing.T) {
	pub, _, pemKey := testKey(t)
	next, _, _ := testKey(t)
	_, _, otherKey := testKey(t)
	tmp := t.TempDir()
	module := filepath.Join(tmp, "repo", "engine")
	must := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v\n%s", name, args, err, out)
		}
	}
	link := func(from, to, except string) {
		t.Helper()
		entries, err := os.ReadDir(from)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			target, _ := filepath.Abs(filepath.Join(from, e.Name()))
			if e.Name() != except {
				if err := os.Symlink(target, filepath.Join(to, e.Name())); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	must("mkdir", "-p", module)
	link("../../..", filepath.Dir(module), "engine")
	link("../..", module, "packaging")
	must("cp", "-R", "../../packaging", module)
	keys := release.EncodePublicKey(pub) + "\n" + release.EncodePublicKey(next) + "\n"
	files := map[string]string{
		filepath.Join(module, "packaging/keys/release.pub"): keys,
		filepath.Join(tmp, "release.key"):                   pemKey,
		filepath.Join(tmp, "other.key"):                     otherKey,
		filepath.Join(tmp, "src/main.go"):                   fakeEngine,
	}
	must("mkdir", filepath.Join(tmp, "src"))
	for name, text := range files {
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	must(filepath.Join(module, "packaging/gen-installers.sh"))
	dist := filepath.Join(tmp, "dist")
	must("mkdir", dist)
	built := filepath.Join(tmp, "koecode")
	must("env", "CGO_ENABLED=0", "go", "build", "-ldflags",
		"-X main.tag=v3.0.0 -X main.key="+strings.ReplaceAll(strings.TrimSpace(keys), "\n", ","), "-o", built, filepath.Join(tmp, "src/main.go"))
	for _, b := range release.Binaries {
		must("cp", built, filepath.Join(dist, b.File))
	}
	for _, c := range []struct{ name, key, missing, refused string }{
		{"complete", "release.key", "", ""},
		{"another key", "other.key", "", "neither key"},
		{"incomplete", "release.key", release.Binaries[0].File, "missing binaries"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.missing != "" {
				must("rm", filepath.Join(dist, c.missing))
			}
			site := t.TempDir()
			out, err := exec.Command("bash", filepath.Join(module, "packaging/publish.sh"), "--dry-run", //nolint:gosec // G204: this repository's script
				"--key", filepath.Join(tmp, c.key), "--from-dist", dist, "--site", site, "v3.0.0").CombinedOutput()
			_, signed := os.Stat(filepath.Join(site, "stable.json.sig"))
			if (err == nil) != (c.refused == "") || (signed == nil) != (c.refused == "") || !strings.Contains(string(out), c.refused) {
				t.Fatalf("err %v, signed %v, output:\n%s", err, signed == nil, out)
			}
		})
	}
}

// A publication cut in the middle goes on when it is run again with the same
// build: what is published stays, and the rest is uploaded. With another
// build nothing is uploaded.
func TestPublishGoesOnAfterACut(t *testing.T) {
	pub, _, pemKey := testKey(t)
	tmp := t.TempDir()
	path := func(name string) string { return filepath.Join(tmp, name) }
	// The bucket is a folder, and the upload number $AWS_CUT fails.
	const aws = `#!/bin/bash
if [[ $1 == s3api ]]; then
	while [[ $1 != --prefix ]]; do shift; done
	cd "$AWS_BUCKET" && find . -type f | sed "s|^\\./||" | grep "^$2"
	exit 0
fi
args=("$@") from=${args[$# - 2]} to=${args[$# - 1]}
if [[ $from == s3://test/* ]]; then
	exec cp "$AWS_BUCKET/${from#s3://test/}" "$to"
fi
echo "${to#s3://test/}" >>"$AWS_CALLS"
[[ $(wc -l <"$AWS_CALLS") -ne ${AWS_CUT:-0} ]] || exit 1
mkdir -p "$(dirname "$AWS_BUCKET/${to#s3://test/}")" && cp "$from" "$AWS_BUCKET/${to#s3://test/}"
`
	for _, dir := range []string{"bin", "src", "dist", "bucket"} {
		if err := os.Mkdir(path(dir), 0o755); err != nil { //nolint:gosec // G301: a test folder
			t.Fatal(err)
		}
	}
	for name, text := range map[string]string{"release.key": pemKey, "bin/aws": aws, "src/main.go": fakeEngine} {
		if err := os.WriteFile(path(name), []byte(text), 0o700); err != nil { //nolint:gosec // G306: an executable
			t.Fatal(err)
		}
	}
	build := func() {
		t.Helper()
		cmd := exec.Command("go", "build", "-ldflags", "-X main.tag=v3.0.0 -X main.key="+release.EncodePublicKey(pub), "-o", path("koecode"), path("src/main.go"))
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		data, _ := os.ReadFile(path("koecode"))
		for _, b := range release.Binaries {
			if err := os.WriteFile(filepath.Join(path("dist"), b.File), data, 0o755); err != nil { //nolint:gosec // G306: executables
				t.Fatal(err)
			}
		}
	}
	publish := func(cut string) (uploads []string, output string, err error) {
		t.Helper()
		_ = os.Remove(path("calls"))
		cmd := exec.Command("bash", "../../packaging/publish.sh", "--publish", "--endpoint-url", "http://127.0.0.1:9", "--bucket", "test", //nolint:gosec // G204: this repository's script
			"--test-key", "--no-notarize", "--key", path("release.key"), "--from-dist", path("dist"), "v3.0.0")
		cmd.Env = append(os.Environ(), "PATH="+path("bin")+":"+os.Getenv("PATH"), "AWS_CALLS="+path("calls"),
			"AWS_BUCKET="+path("bucket"), "AWS_CUT="+cut, "AWS_PROFILE=")
		out, err := cmd.CombinedOutput()
		calls, _ := os.ReadFile(path("calls"))
		return strings.Fields(string(calls)), string(out), err
	}

	build()
	if uploads, out, err := publish("3"); err == nil || len(uploads) != 3 {
		t.Fatalf("err %v, uploads %v, output:\n%s", err, uploads, out)
	}
	data, _ := os.ReadFile(path("koecode"))
	if err := os.WriteFile(filepath.Join(path("dist"), "koecode-linux-amd64"), append(data, 'x'), 0o755); err != nil { //nolint:gosec // G306: an executable
		t.Fatal(err)
	}
	if uploads, out, err := publish(""); err == nil || len(uploads) != 0 || !strings.Contains(out, "is not the binary of this build") {
		t.Fatalf("another build: err %v, uploads %v, output:\n%s", err, uploads, out)
	}
	build()
	uploads, out, err := publish("")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	binaries := 0
	for _, name := range uploads {
		if strings.HasPrefix(name, "releases/") {
			binaries++
		}
	}
	if binaries != len(release.Binaries)-2 || !strings.Contains(strings.Join(uploads, " "), " stable.json stable.json.sig ") {
		t.Fatalf("uploads %v, output:\n%s", uploads, out)
	}
	if uploads, out, err = publish(""); err != nil || strings.Contains(strings.Join(uploads, " "), "releases/") {
		t.Fatalf("complete: err %v, uploads %v, output:\n%s", err, uploads, out)
	}
}
