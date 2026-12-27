// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"unicode"

	"koecode.ai/engine/internal/provenance"
	"koecode.ai/engine/internal/wire/koewire"
)

// Cross-session messages as the CLI writes them into a conversation.

// PeerIncoming is one message from another session found in a transcript
// entry or a prompt.
type PeerIncoming struct {
	// PeerName is the sender's name, empty when the CLI gave none.
	PeerName string
	Body     string
	// Kind is who sent it: another session, or a subagent of this one.
	Kind koewire.ChatPeerKind
}

// peerKind is who sent the message: another session when nothing says.
func (p PeerIncoming) peerKind() koewire.ChatPeerKind {
	if p.Kind == "" {
		return koewire.ChatPeerKindSession
	}
	return p.Kind
}

// The tags are the stable part; the English header before them ("Another
// Claude session sent a message:") may change. <cross-session-message>
// carries a message of another session; <agent-message> one of a subagent
// this session delegated to, its final report above all.
//
// A fragile dependency: the transcript says what a peer message is with
// fields (lineOrigin), but the UserPromptSubmit hook gives only the
// prompt's text, so for the hook these tags are the only sign that a
// prompt is not the user's. The CLI renamed one before (<agent-message>
// came with the subagents' hand-back); a new name would show such a
// message as the user's prompt in the live chat until it is added here.
// Plan B, should the CLI stop writing a tag at all: decide on the
// transcript line alone, holding the live user item of a prompt without a
// client id until its line says its origin.
const (
	peerTagOpen          = "<cross-session-message"
	peerTagClose         = "</cross-session-message>"
	subagentTagOpen      = "<agent-message"
	subagentTagClose     = "</agent-message>"
	subagentReportHeader = "[Subagent hand-back]"
	subagentReportStart  = "The report follows:"
	// channelNoticePrefix opens the notices the sender gets when its message
	// is held, released, denied or expires.
	channelNoticePrefix = "[Cross-session"
)

// Prompts the user did not write (CrossSessionMessage.injectedPrompt).
const (
	// legacyKoeHeader opened what the previous engine typed for Koe. The
	// engine no longer writes it (what Koe sends is the user's word, with
	// no mark); it is read only so an old conversation still shows those
	// prompts as Koe's.
	legacyKoeHeader      = "[KoeCode · delegado]"
	taskNotificationOpen = "<task-notification>"
)

// isDeliveredPeerMessage tells whether content is a delivered peer message:
// the tag opens its first or second line (the CLI puts a one-line header
// first). A prompt that merely quotes the tag further down is not one.
func isDeliveredPeerMessage(content string) bool {
	content = strings.TrimLeftFunc(content, unicode.IsSpace)
	lines := strings.SplitN(content, "\n", 3)
	if len(lines) > 2 {
		lines = lines[:2]
	}
	for _, line := range lines {
		for _, tag := range []string{peerTagOpen, subagentTagOpen} {
			if strings.HasPrefix(strings.TrimSpace(line), tag) || strings.Contains(line, ": "+tag) {
				return true
			}
		}
	}
	return false
}

// deliveredPeerMessages are the messages of a delivered peer message entry,
// none for anything else.
func deliveredPeerMessages(content string) []PeerIncoming {
	if !isDeliveredPeerMessage(content) {
		return nil
	}
	return parsePeerMessages(content)
}

// isChannelText is true for anything the messaging channel writes into a
// conversation: peer messages and the delivery notices. None of them is a
// user interruption, whatever words they contain.
func isChannelText(text string) bool {
	return isDeliveredPeerMessage(text) || strings.HasPrefix(strings.TrimSpace(text), channelNoticePrefix)
}

// injectedKind says which prompt the user did not write a text is.
type injectedKind int

const (
	injectedNone injectedKind = iota
	// injectedLegacyKoe: a prompt of an old conversation with the
	// previous engine's header (legacyKoeHeader), shown as Koe's.
	injectedLegacyKoe
	injectedApp
	injectedTaskNotification
	// injectedSession: a message from another session of the engine,
	// typed with its mark (provenance.SessionMarked).
	injectedSession
)

// injectedPrompt recognises a prompt that reaches the conversation as the
// user's without being theirs: an old one with Koe's header or a [KoeCode] message the app
// typed, or the <task-notification> the CLI injects when a background task
// ends, or another session's message the engine typed with its mark.
// body is what to show; from is the sending session's name.
func injectedPrompt(text string) (kind injectedKind, body, from string) {
	trimmed := strings.TrimSpace(text)
	if name, msg, ok := provenance.ParseSessionMark(trimmed); ok {
		return injectedSession, msg, name
	}
	kind, body = injectedOther(trimmed)
	return kind, body, ""
}

// injectedOther is injectedPrompt for the prompts without a sender's name.
func injectedOther(trimmed string) (kind injectedKind, body string) {
	switch {
	case strings.HasPrefix(trimmed, legacyKoeHeader):
		return injectedLegacyKoe, strings.TrimSpace(trimmed[len(legacyKoeHeader):])
	case strings.HasPrefix(trimmed, provenance.AppMessageTag):
		return injectedApp, strings.TrimSpace(trimmed[len(provenance.AppMessageTag):])
	case strings.HasPrefix(trimmed, taskNotificationOpen):
		summaries := tagContents("summary", trimmed)
		if len(summaries) == 0 {
			return injectedTaskNotification, trimmed
		}
		return injectedTaskNotification, strings.Join(summaries, "\n")
	}
	return injectedNone, ""
}

// tagContents is the text inside every <tag>…</tag> of text.
func tagContents(tag, text string) []string {
	var out []string
	open, close := "<"+tag+">", "</"+tag+">"
	rest := text
	for {
		i := strings.Index(rest, open)
		if i < 0 {
			return out
		}
		after := rest[i+len(open):]
		j := strings.Index(after, close)
		if j < 0 {
			return out
		}
		if c := strings.TrimSpace(after[:j]); c != "" {
			out = append(out, c)
		}
		rest = after[j+len(close):]
	}
}

// parsePeerMessages is every <cross-session-message …> and <agent-message
// …> block of text, in order. A body runs to its closing tag, else to the
// next block or the end. For a line the CLI wrote with its origin,
// lineOrigin says the same without reading tags.
func parsePeerMessages(text string) []PeerIncoming {
	var out []PeerIncoming
	rest := text
	for {
		i, open, close, kind := nextPeerTag(rest)
		if i < 0 {
			return out
		}
		afterOpen := rest[i+len(open):]
		tagEnd := endOfOpeningTag(afterOpen)
		if tagEnd < 0 {
			return out
		}
		attrs := afterOpen[:tagEnd]
		bodyAndRest := afterOpen[tagEnd+1:]
		var body string
		if c := strings.Index(bodyAndRest, close); c >= 0 {
			body, rest = bodyAndRest[:c], bodyAndRest[c+len(close):]
		} else if n, _, _, _ := nextPeerTag(bodyAndRest); n >= 0 {
			body, rest = bodyAndRest[:n], bodyAndRest[n:]
		} else {
			body, rest = bodyAndRest, ""
		}
		if kind == koewire.ChatPeerKindSubagent {
			out = append(out, PeerIncoming{Body: subagentReport(body), Kind: kind})
			continue
		}
		out = append(out, PeerIncoming{PeerName: tagAttribute("from-name", attrs), Body: strings.TrimSpace(body), Kind: kind})
	}
}

// nextPeerTag is where the first peer block of text opens (-1 for none),
// with its tags and who sends it.
func nextPeerTag(text string) (at int, open, close string, kind koewire.ChatPeerKind) {
	at = -1
	for _, t := range []struct {
		open, close string
		kind        koewire.ChatPeerKind
	}{
		{peerTagOpen, peerTagClose, koewire.ChatPeerKindSession},
		{subagentTagOpen, subagentTagClose, koewire.ChatPeerKindSubagent},
	} {
		if i := strings.Index(text, t.open); i >= 0 && (at < 0 || i < at) {
			at, open, close, kind = i, t.open, t.close, t.kind
		}
	}
	return at, open, close, kind
}

// subagentReport is a subagent's message without the frame the CLI puts
// around a final report: its notice up to «The report follows:», its own
// notes in brackets right after it, and the two spaces it indents every
// line of the report with. Used only when the line has no
// handbackReportText; any other message is kept as it is.
func subagentReport(body string) string {
	body = strings.TrimSpace(body)
	if !strings.HasPrefix(body, subagentReportHeader) {
		return body
	}
	i := strings.Index(body, subagentReportStart)
	if i < 0 {
		return body
	}
	lines := strings.Split(body[i+len(subagentReportStart):], "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		line = strings.TrimPrefix(line, "  ")
		if len(out) == 0 && (strings.TrimSpace(line) == "" || strings.HasPrefix(line, "[harness:")) {
			continue
		}
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// endOfOpeningTag is the index of the '>' that closes an opening tag,
// skipping quoted values; -1 when there is none.
func endOfOpeningTag(s string) int {
	inQuotes := false
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			inQuotes = !inQuotes
		case '>':
			if !inQuotes {
				return i
			}
		}
	}
	return -1
}

var attrUnescaper = strings.NewReplacer("&quot;", "\"", "&apos;", "'", "&lt;", "<", "&gt;", ">", "&amp;", "&")

func tagAttribute(name, attrs string) string {
	start := -1
	for _, sep := range []string{" ", "\t", "\n"} {
		if i := strings.Index(attrs, sep+name+"=\""); i >= 0 {
			start = i + len(sep+name+"=\"")
			break
		}
	}
	if start < 0 {
		return ""
	}
	end := strings.IndexByte(attrs[start:], '"')
	if end < 0 {
		return ""
	}
	return strings.TrimSpace(attrUnescaper.Replace(attrs[start : start+end]))
}
