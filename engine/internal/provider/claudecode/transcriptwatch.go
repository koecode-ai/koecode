// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"koecode.ai/engine/internal/provider/tuihooks"
	"time"
)

const DefaultTranscriptPoll = tuihooks.DefaultLogPoll

type TranscriptWatcher = tuihooks.LogFile[TranscriptEvent]

// WatchTranscript starts watching path. poll is DefaultTranscriptPoll when
// zero.
func WatchTranscript(path string, poll time.Duration, sink func(TranscriptEvent)) *TranscriptWatcher {
	var r transcriptReader
	return tuihooks.WatchLog(path, poll, r.parse, sink)
}

// WatchSubagentTranscript starts watching a subagent's own transcript
// (SubagentTranscriptPath), read with ParseSubagentLine.
func WatchSubagentTranscript(path string, poll time.Duration, sink func(TranscriptEvent)) *TranscriptWatcher {
	return tuihooks.WatchLog(path, poll, ParseSubagentLine, sink)
}
