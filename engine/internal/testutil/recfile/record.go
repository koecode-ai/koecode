// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package recfile

import (
	"os"
	"path/filepath"
	"strings"
)

// What a recorder takes from outside, so that a job records an agent's
// new release where it chooses (docs/agent-tests.md, «The canary»):
const (
	// EnvRecordDir is the folder the recorders write their recordings
	// to; unset, the package's own (the test's working folder).
	EnvRecordDir = "KOECODE_RECORD_DIR"
)

// EnvRecordVersion is the variable that gives the version of agent id a
// recorder records: KOECODE_RECORD_<ID>_VERSION.
func EnvRecordVersion(id string) string {
	return "KOECODE_RECORD_" + strings.ToUpper(id) + "_VERSION"
}

// RecordVersion is the version of agent id a recorder records, and the
// agent's binary must report: $KOECODE_RECORD_<ID>_VERSION, or recorded
// (the version its recordings hold; "" takes the binary's) when unset.
func RecordVersion(id, recorded string) string {
	if v := os.Getenv(EnvRecordVersion(id)); v != "" {
		return v
	}
	return recorded
}

// RecordPath is where a recorder writes the recording file name:
// $KOECODE_RECORD_DIR, or the working folder when unset.
func RecordPath(name string) string {
	if dir := os.Getenv(EnvRecordDir); dir != "" {
		return filepath.Join(dir, name)
	}
	return name
}
