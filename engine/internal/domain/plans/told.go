// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/wire/koewire"
	"koecode.ai/engine/internal/wire/koewire/texts"
)

// What a text is given of a list, or of what someone said in their own
// words, has a limit, and it is the same for its two readers: whoever
// reads the tools and a person in a client are told the same first
// elements and the same count of the rest, and the same words. Nothing a
// plan tells is given a list or a free text as long as it came: the steps
// of a plan, the files of a merge and what git or an agent said are as
// many and as long as they happen to be.
const (
	// maxStepsNamed is how many steps a text names of those it is about:
	// the rest are counted, and get_plan gives the plan's steps.
	maxStepsNamed = 12
	// maxFilesTold is how many files a text names of those it is about:
	// the rest are counted, and git gives them in the working copy.
	maxFilesTold = 10
	// maxSaid is the most characters a text gives of what an agent, git or
	// the system said in its own words: what a step's agent may say in each
	// part of its handoff and in its reason (maxHandoffPart), so what an
	// agent was let say is given whole.
	maxSaid = maxHandoffPart
)

// firstOf is the first most of all and how many more there are: how a list
// is cut for whoever reads it.
func firstOf[T any](all []T, most int) (first []T, more int) {
	if len(all) <= most {
		return all, 0
	}
	return all[:most], len(all) - most
}

// andMore closes a list a client is given cut short with how many more it
// had (firstOf), which the client says in its language; the list as it is
// when it was given whole.
func andMore(list []koewire.Text, more int) []koewire.Text {
	if more == 0 {
		return list
	}
	return append(list, texts.PlanListMore(more))
}

// filesNamed are the first of files, each name whole, in one line, and how
// many more there are: what a client is given of them, the count as a number
// of its own that it says in its language. The line names at most
// maxFilesTold files and has at most maxSaid characters, since a few paths
// of their own can run long, and the names that do not fit in it are counted
// with the rest: every file is either named or counted.
func filesNamed(files []string) (list string, more int) { return filesWithin(files, maxSaid) }

// filesWithin is filesNamed in a line of at most room characters. The first
// file is named whatever its length, cut to room (saidWithin), rather than
// leave a line that names none; with no room at all nothing is named and all
// are counted.
func filesWithin(files []string, room int) (list string, more int) {
	if room <= 0 || len(files) == 0 {
		return "", len(files)
	}
	named, size := 0, 0
	for named < len(files) && named < maxFilesTold {
		n := utf8.RuneCountInString(files[named])
		if named > 0 {
			n += utf8.RuneCountInString(filesBetween)
		}
		if size+n > room {
			break
		}
		named, size = named+1, size+n
	}
	if named == 0 {
		return saidWithin(files[0], room), len(files) - 1
	}
	return strings.Join(files[:named], filesBetween), len(files) - named
}

// filesBetween is what goes between two names in a line of files.
const filesBetween = ", "

// filesTold are those files as whoever reads the tools is told them: the
// same first ones and the same count (filesNamed).
func filesTold(files []string) string { return filesCounted(filesNamed(files)) }

// filesCounted is a line of files that was cut, with how many more there
// are, as whoever reads the tools is told it.
func filesCounted(list string, more int) string {
	if more > 0 {
		list += " and " + strconv.Itoa(more) + " more"
	}
	return list
}

// conflictsIn is how a merge that stopped on conflicts in files is told in
// words, wherever it is: the first of them and how many more (filesTold).
func conflictsIn(files []string) string { return "conflicts in " + filesTold(files) }

// said is what an agent, git or the system said in its own words, as a
// text gives it to its readers: whole up to maxSaid characters, and cut
// there with the mark of the cut.
func said(words string) string { return saidWithin(words, maxSaid) }

// saidWithin is said to a limit of room characters: the one cut of a text
// that is given short.
func saidWithin(words string, room int) string { return ids.ClipWithin(words, room) }

// saidBy is what the failure err said (said).
func saidBy(err error) string { return said(err.Error()) }
