// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package server

import (
	"encoding/json"
	"maps"
	"slices"

	"github.com/vmihailenco/msgpack/v5"

	"koecode.ai/engine/internal/provider"
	"koecode.ai/engine/internal/wire/koewire"
)

// A chat item as it goes to the clients. The session keeps each item whole; chat.upsert and chat.history carry a
// tool call's input clipped, since a write brings the whole file in it and a chat shows one line of it, and
// chat.item gives the item whole. No item is ever larger than a frame.

const (
	// inputTextLimit is how many bytes of each text of a call's input travel in chat.upsert and chat.history.
	inputTextLimit = 4 << 10
	// inputLimit is how many bytes they take together, whatever the shape of the input.
	inputLimit = 32 << 10
	// itemOverhead is what a frame takes besides its item: chat.upsert's keys and seq, or chat.item's.
	itemOverhead = 256
)

// listedItem is it as chat.upsert and chat.history carry it, within room bytes.
func listedItem(it koewire.ChatItem, room int) koewire.ChatItem {
	return fitItem(clipInput(it, inputTextLimit, inputLimit), room)
}

// fitItem is it within room bytes: as it is when it fits, else with its long texts cut, all to the same length.
func fitItem(it koewire.ChatItem, room int) koewire.ChatItem {
	fit := it
	for limit := room / 2; limit > itemOverhead && itemCost(&fit) > room; limit /= 2 {
		fit = clipInput(it, limit, limit)
		if it.User != nil {
			user := *it.User
			user.Text = provider.ClipUTF8(user.Text, limit)
			fit.User = &user
		}
		if it.Assistant != nil {
			assistant := *it.Assistant
			assistant.Text = provider.ClipUTF8(assistant.Text, limit)
			fit.Assistant = &assistant
		}
		if it.Peer != nil {
			peer := *it.Peer
			peer.Text = provider.ClipUTF8(peer.Text, limit)
			fit.Peer = &peer
		}
	}
	return fit
}

// itemCost is what it takes in the costliest encoding a connection may use.
func itemCost(it *koewire.ChatItem) int {
	fields, _ := koewire.ToMap(it)
	b, errPack := msgpack.Marshal(fields)
	j, errJSON := json.Marshal(fields)
	if errPack != nil || errJSON != nil {
		return int(^uint(0) >> 1)
	}
	return max(len(b), len(j)+1)
}

// clipInput is it with its call's input clipped to perText bytes in each text and total in all, and marked.
func clipInput(it koewire.ChatItem, perText, total int) koewire.ChatItem {
	if it.Tool == nil || it.Tool.Input == nil {
		return it
	}
	c := inputClipper{perText: perText, left: total}
	input := c.fields(it.Tool.Input)
	if !c.cut {
		return it
	}
	tool := *it.Tool
	tool.Input, tool.InputTruncated = input, new(true)
	it.Tool = &tool
	return it
}

type inputClipper struct {
	perText, left int
	cut           bool
}

// take spends n bytes of what is left; false, and the input is cut, when there are not as many.
func (c *inputClipper) take(n int) bool {
	if n > c.left {
		c.cut = true
		return false
	}
	c.left -= n
	return true
}

// fields clips a map: first what says the call (a path, a command), then its lists and maps, which may be long.
func (c *inputClipper) fields(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	keys := slices.Sorted(maps.Keys(m))
	for _, nested := range []bool{false, true} {
		for _, k := range keys {
			if isNested(m[k]) == nested && c.take(len(k)+2) {
				out[k] = c.value(m[k])
			}
		}
	}
	return out
}

func isNested(v any) bool {
	switch v.(type) {
	case map[string]any, []any:
		return true
	}
	return false
}

func (c *inputClipper) value(v any) any {
	switch v := v.(type) {
	case string:
		clipped := provider.ClipUTF8(v, min(c.perText, c.left))
		c.cut = c.cut || clipped != v
		c.left = max(0, c.left-len(clipped))
		return clipped
	case map[string]any:
		return c.fields(v)
	case []any:
		out := make([]any, 0, min(len(v), c.left))
		for _, x := range v {
			if !c.take(1) {
				break
			}
			out = append(out, c.value(x))
		}
		return out
	default:
		c.left = max(0, c.left-8)
		return v
	}
}
