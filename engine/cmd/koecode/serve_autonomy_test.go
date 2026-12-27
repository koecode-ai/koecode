// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/domain/messages"
	"koecode.ai/engine/internal/session"
	"koecode.ai/engine/internal/testutil/denied"
	"koecode.ai/engine/internal/wire/koewire"
)

// anySessions is messages.Sessions under a name that does not clash with its
// method Sessions when embedded.
type anySessions = messages.Sessions

// koeSession is the sessions of an engine that has only Koe, with status and
// a turn that never ends: what is queued for it waits.
type koeSession struct {
	anySessions
	messages.Input
	status koewire.SessionStatus
}

func (s *koeSession) Session(id string) (koewire.Session, bool) {
	return koewire.Session{ID: id, Name: "Koe", Status: s.status}, true
}

func (*koeSession) CanTakeInput(string) session.InputHolds { return session.HoldTurn }

// Koe's queue says why it refuses an entry: Koe stopped, or a disk that
// refuses the save.
func TestKoeQueueSaysWhyItRefuses(t *testing.T) {
	path := filepath.Join(t.TempDir(), messages.DirName, messages.FileName)
	koe := &koeSession{status: koewire.SessionStatusRunning}
	m, err := messages.New(messages.Config{Sessions: koe, Input: koe, Path: path,
		Deliver: func(context.Context, string, session.Delivery) (session.NotNow, error) {
			return "", errors.New("delivered with a turn open")
		}})
	if err != nil {
		t.Fatal(err)
	}
	q := koeQueue{&engine{messages: m}}
	hand := func() error {
		return q.Hand("0c000000-0000-4000-8000-0000000000ee", autonomy.KoeTell{Topic: autonomy.TopicEvent, Text: "x"})
	}
	if err := hand(); err != nil {
		t.Fatalf("a running Koe: %v", err)
	}
	denied.Writes(t, filepath.Dir(path))
	if err := hand(); err == nil || !strings.Contains(err.Error(), "could not be saved") {
		t.Fatalf("a queue not saved: %v", err)
	}
	koe.status = koewire.SessionStatusStopped
	if err := hand(); err == nil || err.Error() != "no Koe runs" {
		t.Fatalf("Koe stopped: %v", err)
	}
}
