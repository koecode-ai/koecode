// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// baseline is what the repository pins nowhere else (baseline.json): the
// Claude Code SDK's types and the catalogue's agents in the ACP
// registry, as reviewed last. -update rewrites it.
type baseline struct {
	ClaudeSDK   *sdkTypes              `json:"claudeAgentSDK,omitempty"`
	ACPRegistry map[string]matrixEntry `json:"acpRegistry,omitempty"`
}

func loadBaseline(path string) (*baseline, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return &baseline{}, nil
	}
	if err != nil {
		return nil, err
	}
	var b baseline
	if err := json.Unmarshal(data, &b); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &b, nil
}

// updateBaseline writes the baseline from what is published now.
func (w *watch) updateBaseline(ctx context.Context, path string) error {
	sdk, _, err := w.claudeSDK(ctx)
	if err != nil {
		return err
	}
	m, err := w.matrix(ctx)
	if err != nil {
		return err
	}
	b := baseline{ClaudeSDK: sdk, ACPRegistry: catalogueEntries(m)}
	data, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644) //nolint:gosec // a file of the repository
}
