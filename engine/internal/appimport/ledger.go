// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package appimport

import (
	"log/slog"
	"math"
	"time"

	"koecode.ai/engine/internal/jsonfile"
)

// LedgerName is an area's import record in the area's folder.
const LedgerName = "imported.json"

// ledgerVersion is the format of every import record.
const ledgerVersion = 1

type ledgerFile[E any] struct {
	Version int          `json:"version"`
	Sources map[string]E `json:"sources,omitempty"`
}

// Ledger is an area's record of what was imported from the app, so that an
// import at start never brings back what the engine has since deleted.
type Ledger[E any] struct {
	file *jsonfile.File[ledgerFile[E]]
}

// OpenLedger opens the record at path. One that cannot be read is moved
// aside (jsonfile), logged, and starts empty.
func OpenLedger[E any](path string, now func() time.Time, log *slog.Logger) (*Ledger[E], error) {
	f, recovered, err := jsonfile.Open(path, jsonfile.Options[ledgerFile[E]]{Now: now})
	if err != nil {
		return nil, err
	}
	if recovered != "" && log != nil {
		log.Warn("import record unreadable, moved aside", "path", recovered)
	}
	return &Ledger[E]{file: f}, nil
}

// Entries are the record's entries, a copy.
func (l *Ledger[E]) Entries() map[string]E {
	v := l.file.Snapshot()
	return v.Sources
}

// Record saves entry under name.
func (l *Ledger[E]) Record(name string, entry E) error {
	return l.file.Update(func(v *ledgerFile[E]) error {
		v.Version = ledgerVersion
		if v.Sources == nil {
			v.Sources = map[string]E{}
		}
		v.Sources[name] = entry
		return nil
	})
}

// referenceDate is the reference date of Foundation's Date (2001-01-01
// UTC): the app's JSONEncoder writes a Date as seconds since it.
var referenceDate = time.Date(2001, time.January, 1, 0, 0, 0, 0, time.UTC)

// MaxDateSeconds bounds the seconds Date takes (about 31,700 years either
// way), so the conversion cannot overflow.
const MaxDateSeconds = 1e12

// Date is the instant secs seconds after the app's reference date, in UTC,
// kept to the microsecond (a Double of seconds holds no more, and rounding
// there keeps 1.001 from becoming 1.000999…). secs is within
// ±MaxDateSeconds.
func Date(secs float64) time.Time {
	whole := math.Floor(secs)
	micros := math.Round((secs - whole) * 1e6)
	return time.Unix(referenceDate.Unix()+int64(whole), int64(micros)*int64(time.Microsecond)).UTC()
}
