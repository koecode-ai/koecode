// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"os/exec"
	"strings"
	"testing"
)

func TestVersionOrder(t *testing.T) {
	order := []string{"0.3.9", "0.4.0-alpha", "0.4.0-alpha.1", "0.4.0-alpha.beta", "0.4.0-beta", "0.4.0-beta.2", "0.4.0-beta.11", "0.4.0-rc.1", "0.4.0", "v0.4.1", "0.10.0", "1.0.0"}
	for i := range order {
		for j := range order {
			a, err := ParseVersion(order[i])
			if err != nil {
				t.Fatal(err)
			}
			b, _ := ParseVersion(order[j])
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := a.Compare(b); got != want {
				t.Errorf("%s vs %s = %d, want %d", order[i], order[j], got, want)
			}
		}
	}
	for _, bad := range []string{"dev", "", "1.2", "1.2.3.4", "01.2.3", "1.2.3-", "1.2.3-a..b", "1.x.3"} {
		if _, err := ParseVersion(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
	if v, err := ParseVersion("1.2.3+build.5"); err != nil || v.Compare(Version{Major: 1, Minor: 2, Patch: 3}) != 0 {
		t.Errorf("build metadata: %v %v", v, err)
	}
	if n, err := Newer("dev", "0.5.0"); err == nil || n {
		t.Errorf("dev is never older: %v %v", n, err)
	}
}

// The workflow compares the Git tag with the version script's release tag.
func TestWorkflowTagPattern(t *testing.T) {
	out, err := exec.Command("bash", "../../scripts/version.sh", "--release").CombinedOutput()
	if err != nil {
		t.Fatalf("release tag: %v: %s", err, out)
	}
	tag := strings.TrimSpace(string(out))
	if err := CheckTag(tag); err != nil {
		t.Error(err)
	}
	for tag, valid := range map[string]bool{"v1.2.3": true, "v10.0.20": true, "v0.4.0-beta.2": false, "v1.2.3-rc.1": false,
		"v01.2.3": false, "1.2.3": false, "v1.2": false, "v1.2.3+build": false, "": false, "v1.2.3\n": false, " v1.2.3": false} {
		if err := CheckTag(tag); (err == nil) != valid {
			t.Errorf("%q: %v", tag, err)
		}
	}
}
