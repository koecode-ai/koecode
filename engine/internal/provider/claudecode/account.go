// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package claudecode

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"koecode.ai/engine/internal/provider"
)

// The account Claude Code is signed in with, as its own configuration
// says (.claude.json in CLAUDE_CONFIG_DIR, else in the home: AccountDir):
// oauthAccount, which the CLI writes at /login and keeps up to date, and
// cachedUsageUtilization, the usage figures the CLI last fetched, of the
// account it names. The engine reads only these two keys of the file,
// never the token nor the keychain. Measured with Claude Code 2.1.330.

// ClaudeAccount is the account Claude Code is signed in with.
type ClaudeAccount struct {
	// ID is the account and organisation (accountUuid/organizationUuid):
	// one person may use the same account with several organisations,
	// each with its own limits. "" when no one is signed in (an API key,
	// or no /login yet).
	ID string
	// Label is how the user recognises it: the organisation's name for a
	// Team or Enterprise plan, else the e-mail address. It is the user's
	// data: never logged.
	Label string
	// Seed is the usage the CLI cached for this account (SourceCached);
	// nil when it cached none, or of another account.
	Seed *provider.SubscriptionReport
}

// claudeConfig is what the engine reads of ~/.claude.json.
type claudeConfig struct {
	OAuthAccount *struct {
		AccountUUID      string `json:"accountUuid"`
		OrganizationUUID string `json:"organizationUuid"`
		EmailAddress     string `json:"emailAddress"`
		OrganizationName string `json:"organizationName"`
		OrganizationType string `json:"organizationType"`
	} `json:"oauthAccount"`
	CachedUsage *struct {
		AccountUUID string `json:"accountUuid"`
		Utilization struct {
			Limits []usageLimit `json:"limits"`
		} `json:"utilization"`
	} `json:"cachedUsageUtilization"`
}

// ParseClaudeAccount reads the account of a ~/.claude.json's content.
// Windows whose reset is not after now are left out of the seed.
func ParseClaudeAccount(data []byte, now time.Time) (ClaudeAccount, error) {
	var c claudeConfig
	if err := json.Unmarshal(data, &c); err != nil {
		return ClaudeAccount{}, fmt.Errorf("~/.claude.json: %w", err)
	}
	o := c.OAuthAccount
	if o == nil || o.AccountUUID == "" {
		return ClaudeAccount{}, nil
	}
	a := ClaudeAccount{ID: o.AccountUUID}
	if o.OrganizationUUID != "" {
		a.ID += "/" + o.OrganizationUUID
	}
	// claude_team and claude_enterprise are an organisation's plans;
	// claude_pro and claude_max a person's.
	labels := []string{o.EmailAddress, o.OrganizationName}
	if o.OrganizationType == "claude_team" || o.OrganizationType == "claude_enterprise" {
		labels[0], labels[1] = labels[1], labels[0]
	}
	for _, l := range labels {
		if l = strings.TrimSpace(l); l != "" {
			a.Label = l
			break
		}
	}
	if cu := c.CachedUsage; cu != nil && cu.AccountUUID == o.AccountUUID {
		if w := usageWindows(cu.Utilization.Limits, now); len(w) > 0 {
			a.Seed = &provider.SubscriptionReport{Source: provider.SourceCached, Account: a.ID, Windows: w}
		}
	}
	return a, nil
}

// AccountFile follows the account of a ~/.claude.json. The CLI rewrites
// the file often (it is about a megabyte): Read parses it again only when
// its size or modification time changed. It is safe for concurrent use.
type AccountFile struct {
	path string
	now  func() time.Time

	mu      sync.Mutex
	stamp   fileStamp
	account ClaudeAccount
	err     error
}

type fileStamp struct {
	size  int64
	mtime time.Time
	seen  bool
}

// NewAccountFile follows dir/.claude.json (AccountDir); now is the clock,
// nil time.Now.
func NewAccountFile(dir string, now func() time.Time) *AccountFile {
	if now == nil {
		now = time.Now
	}
	return &AccountFile{path: filepath.Join(dir, ".claude.json"), now: now}
}

// AccountDir is the folder of the .claude.json the CLI reads when run with
// env (the process's environment and what is added to it, a later value
// winning): CLAUDE_CONFIG_DIR when it is an absolute path, else home. The
// CLI keeps the rest of its configuration there too.
func AccountDir(env []string, home string) string {
	dir := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "CLAUDE_CONFIG_DIR="); ok {
			dir = v
		}
	}
	if filepath.IsAbs(dir) {
		return dir
	}
	return home
}

// Read is the account the file names now. A file that does not exist is
// no account; one that cannot be read or parsed is an error, and the
// caller keeps the account it knew.
func (f *AccountFile) Read() (ClaudeAccount, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	st, err := os.Stat(f.path)
	if errors.Is(err, fs.ErrNotExist) {
		f.stamp, f.account, f.err = fileStamp{seen: true}, ClaudeAccount{}, nil
		return f.account, nil
	}
	if err != nil {
		return ClaudeAccount{}, err
	}
	stamp := fileStamp{size: st.Size(), mtime: st.ModTime(), seen: true}
	if stamp == f.stamp {
		return f.account, f.err
	}
	data, err := os.ReadFile(f.path)
	if err != nil {
		return ClaudeAccount{}, err
	}
	f.stamp = stamp
	f.account, f.err = ParseClaudeAccount(data, f.now())
	return f.account, f.err
}
