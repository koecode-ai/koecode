// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package rpc

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/vmihailenco/msgpack/v5"
)

// TestRoom: no budget is Unlimited, a budget leaves what the overhead does
// not take, and never less than nothing.
func TestRoom(t *testing.T) {
	for _, tc := range []struct{ budget, overhead, want int }{
		{0, 512, Unlimited},
		{-1, 256, Unlimited},
		{1000, 256, 744},
		{256, 256, 0},
		{100, 512, 0},
	} {
		if got := Room(tc.budget, tc.overhead); got != tc.want {
			t.Errorf("Room(%d, %d) = %d, want %d", tc.budget, tc.overhead, got, tc.want)
		}
	}
}

// TestTextCost: the cost of a text is never less than either encoding
// takes, and JSONCost is exactly what encoding/json writes between the
// quotes.
func TestTextCost(t *testing.T) {
	for _, s := range []string{
		"",
		"plain text",
		"quotes \" and \\ backslash",
		"lines\nand\ttabs\r\b\f",
		"<html> & co",
		"control \x00\x01\x1f",
		"line separators    ",
		"ñandú, 日本語, 🙂",
		strings.Repeat("x", 70000),
	} {
		j, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := JSONCost(s); got != len(j)-2 {
			t.Errorf("JSONCost(%.20q) = %d, encoding/json writes %d", s, got, len(j)-2)
		}
		m, err := msgpack.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if got := TextCost(s); got < len(j) || got < len(m) {
			t.Errorf("TextCost(%.20q) = %d, less than JSON %d or MessagePack %d", s, got, len(j), len(m))
		}
	}
}
