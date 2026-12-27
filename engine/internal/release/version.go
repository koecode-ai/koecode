// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package release

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// tagPattern is a release tag: vMAJOR.MINOR.PATCH, numbers without leading
// zeros. No pre-release is ever published.
var tagPattern = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// CheckTag refuses anything but a release tag.
func CheckTag(tag string) error {
	if !tagPattern.MatchString(tag) {
		return fmt.Errorf("%q is not a release tag: want vX.Y.Z, numbers without leading zeros", tag)
	}
	return nil
}

// Version is a semantic version (semver.org 2.0.0): MAJOR.MINOR.PATCH with
// an optional pre-release (-beta.1) and build metadata (+…, ignored when
// comparing). A leading "v" is accepted.
type Version struct {
	Major, Minor, Patch uint64
	Pre                 []string
}

// ParseVersion parses s; "dev" and anything else that is not a semantic
// version is an error.
func ParseVersion(s string) (Version, error) {
	v := Version{}
	rest := strings.TrimPrefix(strings.TrimSpace(s), "v")
	rest, _, _ = strings.Cut(rest, "+")
	core, pre, hasPre := strings.Cut(rest, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return v, fmt.Errorf("release: %q is not a semantic version", s)
	}
	nums := [3]*uint64{&v.Major, &v.Minor, &v.Patch}
	for i, p := range parts {
		if !numeric(p) || (len(p) > 1 && p[0] == '0') {
			return v, fmt.Errorf("release: %q is not a semantic version", s)
		}
		n, err := strconv.ParseUint(p, 10, 64)
		if err != nil {
			return v, fmt.Errorf("release: %q is not a semantic version", s)
		}
		*nums[i] = n
	}
	if hasPre {
		v.Pre = strings.Split(pre, ".")
		for _, id := range v.Pre {
			if id == "" {
				return v, fmt.Errorf("release: %q is not a semantic version", s)
			}
		}
	}
	return v, nil
}

func numeric(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// Compare returns -1, 0 or 1 as v is older than, the same as or newer than
// w, in semver precedence: a pre-release is below its final version
// (0.5.0-beta.1 < 0.5.0), numeric identifiers compare as numbers and below
// alphanumeric ones, and a longer list of identifiers wins on a tie.
func (v Version) Compare(w Version) int {
	for _, d := range [][2]uint64{{v.Major, w.Major}, {v.Minor, w.Minor}, {v.Patch, w.Patch}} {
		if d[0] != d[1] {
			if d[0] < d[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(v.Pre) == 0 && len(w.Pre) == 0:
		return 0
	case len(v.Pre) == 0:
		return 1
	case len(w.Pre) == 0:
		return -1
	}
	for i := 0; i < len(v.Pre) && i < len(w.Pre); i++ {
		if c := compareIdent(v.Pre[i], w.Pre[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(v.Pre) < len(w.Pre):
		return -1
	case len(v.Pre) > len(w.Pre):
		return 1
	}
	return 0
}

func compareIdent(a, b string) int {
	an, bn := numeric(a), numeric(b)
	switch {
	case an && bn:
		x, _ := strconv.ParseUint(a, 10, 64)
		y, _ := strconv.ParseUint(b, 10, 64)
		switch {
		case x < y:
			return -1
		case x > y:
			return 1
		}
		return 0
	case an:
		return -1
	case bn:
		return 1
	}
	return strings.Compare(a, b)
}

// Newer reports whether candidate is newer than installed. Either one not
// being a semantic version is an error: a "dev" build never updates.
func Newer(installed, candidate string) (bool, error) {
	iv, err := ParseVersion(installed)
	if err != nil {
		return false, err
	}
	cv, err := ParseVersion(candidate)
	if err != nil {
		return false, err
	}
	return cv.Compare(iv) > 0, nil
}
