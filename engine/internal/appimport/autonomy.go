// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

// The app's autonomy folder (<app data>/autonomy): only the open items of its
// decision inbox, which legacy.import {global} brings. Its wake settings,
// followed sessions and delegation policy are not imported: Koe's footprint
// replaced them.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"koecode.ai/engine/internal/domain/autonomy"
	"koecode.ai/engine/internal/ids"
)

// AutonomyDirName is the app's autonomy folder in its data folder.
const AutonomyDirName = "autonomy"

// ReadOpenDecisions are the open items of the app's decision inbox in
// src (<app data>/autonomy/decisions.json, the app's DecisionBook): none
// when the app has no file. An item whose id is no UUID, or that is not
// open, is left out.
func ReadOpenDecisions(src string) ([]autonomy.Decision, error) {
	b, err := os.ReadFile(filepath.Join(src, autonomy.DecisionsFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var book struct {
		Items []appDecision `json:"items"`
	}
	if err := json.Unmarshal(b, &book); err != nil {
		return nil, err
	}
	var out []autonomy.Decision
	seen := map[string]bool{}
	for _, a := range book.Items {
		d := a.decision()
		key := ids.Norm(d.ID)
		if !ids.IsUUID(key) || !d.IsOpen() || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, d)
	}
	return out, nil
}

// appDecision is the app's UserDecision as the app writes it: keys in camel
// case, ids upper case, dates in ISO 8601.
type appDecision struct {
	ID      string                    `json:"id"`
	Kind    autonomy.DecisionKind     `json:"kind"`
	Title   string                    `json:"title"`
	Context string                    `json:"context"`
	Options []autonomy.DecisionOption `json:"options"`
	// Recommendation is the index of Koe's pick in Options.
	Recommendation       *int   `json:"recommendation"`
	RecommendationReason string `json:"recommendationReason"`
	ProjectID            string `json:"projectId"`
	SessionID            string `json:"sessionId"`
	ResolvesWhen         *struct {
		Event  string `json:"event"`
		Target string `json:"target"`
	} `json:"resolvesWhen"`
	Urgency autonomy.DecisionUrgency `json:"urgency"`
	Status  autonomy.DecisionStatus  `json:"status"`
	Answer  *struct {
		OptionIndex *int      `json:"optionIndex"`
		Text        string    `json:"text"`
		At          time.Time `json:"at"`
		Device      string    `json:"device"`
	} `json:"answer"`
	ClosedReason string     `json:"closedReason"`
	CreatedAt    time.Time  `json:"createdAt"`
	ClosedAt     *time.Time `json:"closedAt"`
	DeliveredAt  *time.Time `json:"deliveredAt"`
	Series       []string   `json:"series"`
}

// decision is the engine's autonomy.Decision of the app's: its id in upper case,
// as Post writes them (the ids are compared in any case).
func (a appDecision) decision() autonomy.Decision {
	d := autonomy.Decision{
		ID: strings.ToUpper(strings.TrimSpace(a.ID)), Kind: a.Kind, Title: a.Title, Context: a.Context, Options: a.Options,
		Recommendation: a.Recommendation, RecommendationReason: a.RecommendationReason,
		ProjectID: strings.TrimSpace(a.ProjectID),
		Urgency:   a.Urgency, Status: a.Status, ClosedReason: a.ClosedReason,
		CreatedAt: a.CreatedAt, ClosedAt: a.ClosedAt, DeliveredAt: a.DeliveredAt,
	}
	if d.Urgency == "" {
		d.Urgency = autonomy.UrgencyNormal
	}
	// The app's session and closing rule are the item's cause.
	event, target := "", ""
	if w := a.ResolvesWhen; w != nil {
		event, target = w.Event, w.Target
	}
	d.Cause = autonomy.LegacyCause(a.SessionID, event, target, nil)
	if an := a.Answer; an != nil {
		d.Answer = &autonomy.DecisionAnswer{OptionIndex: an.OptionIndex, Text: an.Text, At: an.At, Device: an.Device}
	}
	for _, id := range a.Series {
		d.Series = append(d.Series, strings.TrimSpace(id))
	}
	return d
}
