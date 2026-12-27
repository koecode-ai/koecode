// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"strings"
	"sync"

	"koecode.ai/engine/internal/provider/agentkit"
	"koecode.ai/engine/internal/provider/tuihooks"
)

// The transcript does not know the client's id of a prompt (the
// message_id of session.send), and the live chat names the prompt's item
// with it. promptIDs pairs the two: when the agent accepts a prompt sent
// with an id (UserPromptSubmit, through the engine's provenance) and its
// line reaches the transcript with the same text, the line's uuid is
// remembered, so the history names that prompt as the live chat did. A
// reply the session emitted from the Stop hook is paired the same way, by
// the item id of its line (replied). The record keeps the last agentkit.PromptRecordMax pairs, as the other
// providers' do.

// promptPairWait is how many prompts of a session wait for their other
// half at most; the oldest is dropped.
const promptPairWait = 16

// promptIDs is the provider's record: line uuid (or a reply's item id) →
// the live chat's id. Its methods
// are safe on a nil *promptIDs (no record).
type promptIDs struct {
	mu   sync.Mutex
	ids  *agentkit.Recent[string, string]
	wait map[string]*promptPairs // by engine session
}

// promptPairs are a session's halves waiting for each other.
type promptPairs struct {
	submitted []promptHalf // id = message id
	written   []promptHalf // id = line uuid
}

type promptHalf struct{ text, id string }

// get is the message id of the prompt whose transcript line is uuid, ""
// when unknown.
func (p *promptIDs) get(uuid string) string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil {
		return ""
	}
	return p.ids.Value(uuid)
}

// submitted records that the agent accepted the prompt text sent with
// messageID.
func (p *promptIDs) submitted(sessionID, text, messageID string) {
	if p != nil && messageID != "" {
		p.pair(sessionID, promptHalf{normPrompt(text), messageID}, true)
	}
}

// written records the transcript line uuid of the prompt text.
func (p *promptIDs) written(sessionID, text, uuid string) {
	if p != nil && uuid != "" {
		p.pair(sessionID, promptHalf{normPrompt(text), uuid}, false)
	}
}

// withdraw drops a submitted half that will have no line (its prompt was
// not typed).
func (p *promptIDs) withdraw(sessionID, text, messageID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	w := p.wait[sessionID]
	if w == nil {
		return
	}
	h := promptHalf{normPrompt(text), messageID}
	for i, o := range w.submitted {
		if o == h {
			w.submitted = append(w.submitted[:i:i], w.submitted[i+1:]...)
			return
		}
	}
}

// absorbed records the line uuid of a prompt the running turn took
// (isQueuedPrompt). When the hook reported the prompt, its half waits and
// the two pair as for written, and absorbed reports true: the prompt is
// already in the chat. Otherwise nothing waits for the line, and when
// messageID is known (the prompt's provenance) the line takes it.
func (p *promptIDs) absorbed(sessionID, text, uuid, messageID string) bool {
	if p == nil || uuid == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if w := p.wait[sessionID]; w != nil {
		text = normPrompt(text)
		for i, o := range w.submitted {
			if o.text == text {
				w.submitted = append(w.submitted[:i:i], w.submitted[i+1:]...)
				p.ids.Set(uuid, o.id)
				return true
			}
		}
	}
	if messageID != "" {
		p.init()
		p.ids.Set(uuid, messageID)
	}
	return false
}

// replied records that the reply whose transcript item is itemID (ItemID
// of its line) is in the live chat under id: the session emitted it from
// the Stop hook before its line was read (tuihooks.FinalReply).
func (p *promptIDs) replied(itemID, id string) {
	if p == nil || itemID == "" || id == "" {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.init()
	p.ids.Set(itemID, id)
}

// forget drops what a session's halves still wait for.
func (p *promptIDs) forget(sessionID string) {
	if p == nil {
		return
	}
	p.mu.Lock()
	delete(p.wait, sessionID)
	p.mu.Unlock()
}

// pair matches h with the oldest other half of the same text, or queues it.
func (p *promptIDs) pair(sessionID string, h promptHalf, submitted bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.init()
	w := p.wait[sessionID]
	if w == nil {
		w = &promptPairs{}
		p.wait[sessionID] = w
	}
	mine, other := &w.written, &w.submitted
	if submitted {
		mine, other = other, mine
	}
	for i, o := range *other {
		if o.text != h.text {
			continue
		}
		*other = append((*other)[:i:i], (*other)[i+1:]...)
		if submitted {
			p.ids.Set(o.id, h.id)
		} else {
			p.ids.Set(h.id, o.id)
		}
		return
	}
	*mine = append(*mine, h)
	if len(*mine) > promptPairWait {
		*mine = (*mine)[1:]
	}
}

// init makes the record's maps; p.mu is held.
func (p *promptIDs) init() {
	if p.ids == nil {
		p.wait, p.ids = map[string]*promptPairs{}, agentkit.NewRecent[string, string](agentkit.PromptRecordMax)
	}
}

// normPrompt is a prompt's text as both halves see it: without its line
// breaks, since the prompt of a line the CLI wrapped (UnwrapPasted) may
// lack the one a paste was cut at.
func normPrompt(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(UnwrapPasted(tuihooks.TypedKeys(text)), "\n", ""))
}

// key is the transcript line uuid of the prompt the live chat names
// messageID, "" when unknown.
func (p *promptIDs) key(messageID string) string {
	if p == nil || messageID == "" {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.ids == nil {
		return ""
	}
	for _, k := range p.ids.Keys() {
		if p.ids.Value(k) == messageID {
			return k
		}
	}
	return ""
}
