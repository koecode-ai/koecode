// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package session

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"koecode.ai/engine/internal/ids"
	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// KoeMarksFile is the session layer's record of the messages the engine
// delivered on Koe's behalf: one line per mark, appended, beside
// sessions.json. A mark names the message, its session, when the agent
// took it and, once known, the key the history names its item by (the
// transcript line's uuid in Claude Code, the provider's id of the prompt in
// the others). It never holds the text. Deleting a session rewrites the
// file without its marks.
const KoeMarksFile = "koe-deliveries.jsonl"

// koeMark is one line of KoeMarksFile. A later line of the same message
// fills its item key.
type koeMark struct {
	MessageID   string `json:"message_id"`
	SessionID   string `json:"session_id"`
	DeliveredAt int64  `json:"delivered_at"`
	ItemID      string `json:"item_id,omitempty"`
}

// koeMarks is the record in memory and on disk. Its methods are safe for
// concurrent use; a nil *koeMarks records nothing.
type koeMarks struct {
	mu    sync.Mutex
	path  string
	marks []koeMark // by delivery, oldest first; one per message
	byMsg map[string]int
}

// openKoeMarks reads the record in dir; a line that cannot be read is
// skipped.
func openKoeMarks(dir string) (*koeMarks, error) {
	k := &koeMarks{path: filepath.Join(dir, KoeMarksFile), byMsg: map[string]int{}}
	data, err := os.ReadFile(k.path)
	if errors.Is(err, os.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 4096), 1<<20)
	for sc.Scan() {
		var mk koeMark
		if json.Unmarshal(sc.Bytes(), &mk) != nil || mk.MessageID == "" || mk.SessionID == "" {
			continue
		}
		k.mergeLocked(mk)
	}
	return k, nil
}

// mergeLocked adds mk, or fills the item key of its message's mark.
func (k *koeMarks) mergeLocked(mk koeMark) {
	if i, ok := k.byMsg[mk.MessageID]; ok {
		if mk.ItemID != "" {
			k.marks[i].ItemID = mk.ItemID
		}
		return
	}
	k.byMsg[mk.MessageID] = len(k.marks)
	k.marks = append(k.marks, mk)
}

// appendLocked writes mk as a new line.
func (k *koeMarks) appendLocked(mk koeMark) error {
	line, err := json.Marshal(mk)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(k.path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// add records the delivery of message messageID to session sessionID at
// at, with its item key when known.
func (k *koeMarks) add(sessionID, messageID, itemID string, at time.Time) error {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.byMsg[messageID]; ok {
		return k.fillLocked(messageID, itemID)
	}
	mk := koeMark{MessageID: messageID, SessionID: ids.Norm(sessionID), DeliveredAt: at.UnixMilli(), ItemID: itemID}
	k.mergeLocked(mk)
	return k.appendLocked(mk)
}

// fill records the item key of message messageID's mark, when it has none.
func (k *koeMarks) fill(messageID, itemID string) error {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.fillLocked(messageID, itemID)
}

func (k *koeMarks) fillLocked(messageID, itemID string) error {
	i, ok := k.byMsg[messageID]
	if !ok || itemID == "" || k.marks[i].ItemID != "" {
		return nil
	}
	k.marks[i].ItemID = itemID
	mk := k.marks[i]
	return k.appendLocked(mk)
}

// of is session sessionID's marks, oldest first.
func (k *koeMarks) of(sessionID string) []koeMark {
	if k == nil {
		return nil
	}
	sessionID = ids.Norm(sessionID)
	k.mu.Lock()
	defer k.mu.Unlock()
	var out []koeMark
	for _, mk := range k.marks {
		if mk.SessionID == sessionID {
			out = append(out, mk)
		}
	}
	return out
}

// forget rewrites the record without session sessionID's marks.
func (k *koeMarks) forget(sessionID string) error {
	if k == nil {
		return nil
	}
	sessionID = ids.Norm(sessionID)
	k.mu.Lock()
	defer k.mu.Unlock()
	if !slices.ContainsFunc(k.marks, func(mk koeMark) bool { return mk.SessionID == sessionID }) {
		return nil
	}
	kept := slices.DeleteFunc(slices.Clone(k.marks), func(mk koeMark) bool { return mk.SessionID == sessionID })
	var buf bytes.Buffer
	for _, mk := range kept {
		line, err := json.Marshal(mk)
		if err != nil {
			return err
		}
		buf.Write(append(line, '\n'))
	}
	tmp := k.path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, k.path); err != nil {
		return err
	}
	k.marks = kept
	k.byMsg = make(map[string]int, len(kept))
	for i, mk := range kept {
		k.byMsg[mk.MessageID] = i
	}
	return nil
}

// recordKoeDelivery marks message messageID, which the agent of l took on
// Koe's behalf, with the key its provider gives the prompt's item when it
// knows it already (provider.PromptItems).
func (m *Manager) recordKoeDelivery(l *liveSession, messageID string) {
	if err := m.koeMarks.add(l.id, messageID, promptItemOf(l, messageID), m.cfg.Now()); err != nil {
		m.cfg.Log.Warn("koe delivery not marked", "session", l.id, "message_id", messageID, "err", err)
	}
}

// promptItemOf is the key the history of l's agent names the prompt sent
// under messageID by, "" when not known (yet).
func promptItemOf(l *liveSession, messageID string) string {
	if l == nil || l.ps == nil {
		return ""
	}
	if pi, ok := l.ps.(provider.PromptItems); ok {
		return pi.PromptItem(messageID)
	}
	return ""
}

// applyKoeMarks makes every user item of session id's history that is a
// message delivered on Koe's behalf (by its message id, or by its item key
// once the provider no longer pairs it) a peer item of kind koe: the one
// place that does it, for every provider. A mark still without its item
// key gets it from the running agent (l, nil when it does not run).
func (m *Manager) applyKoeMarks(id string, l *liveSession, items []koewire.ChatItem) {
	marks := m.koeMarks.of(id)
	if len(marks) == 0 {
		return
	}
	koe := make(map[string]bool, 2*len(marks))
	for _, mk := range marks {
		if mk.ItemID == "" {
			if key := promptItemOf(l, mk.MessageID); key != "" {
				if err := m.koeMarks.fill(mk.MessageID, key); err != nil {
					m.cfg.Log.Warn("koe delivery not marked", "session", id, "message_id", mk.MessageID, "err", err)
				}
				mk.ItemID = key
			}
		}
		koe[mk.MessageID] = true
		if mk.ItemID != "" {
			koe[mk.ItemID] = true
		}
	}
	for i := range items {
		it := &items[i]
		if it.Kind != koewire.ChatItemKindUser || it.User == nil || !koe[it.ID] {
			continue
		}
		it.Kind = koewire.ChatItemKindPeer
		it.Peer = &koewire.ChatPeer{MessageID: it.ID, Text: it.User.Text, PeerKind: koewire.ChatPeerKindKoe}
		it.User = nil
	}
}
