// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package launchrec

import "testing"

func TestReplacePath(t *testing.T) {
	cases := []struct{ s, want string }{
		{"/tmp", "$TMPDIR"},
		{"/tmp/x/y", "$TMPDIR/x/y"},
		{"TMPDIR=/tmp", "TMPDIR=$TMPDIR"},
		{"export TMPDIR='/tmp/a'; cd /tmp", "export TMPDIR='$TMPDIR/a'; cd $TMPDIR"},
		{"/jobs/tmp one", "/jobs/tmp one"},
		{"/tmpfile", "/tmpfile"},
		{"/tmp.d", "/tmp.d"},
		{"a:/tmp:b", "a:$TMPDIR:b"},
	}
	for _, c := range cases {
		if got := replacePath(c.s, "/tmp", "$TMPDIR"); got != c.want {
			t.Errorf("replacePath(%q) = %q, want %q", c.s, got, c.want)
		}
	}
}
