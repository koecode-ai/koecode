// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package antigravity

import (
	"testing"
	"time"
)

func TestUsageReport(t *testing.T) {
	r := usageReport([]byte(`{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[
 {"name":"Example","buckets":[
 {"id":"a","window":"weekly","remaining_fraction":0.25,"reset_time":"2031-02-01T10:00:00+02:00"},
 {"id":"b","window":"weekly","reset_time":"2031-02-01T10:00:00Z"},
 {"id":"c","window":"weekly","remaining_fraction":0,"reset_time":"bad"},
 {"id":"d","window":"unknown","remaining_fraction":1,"reset_time":"2031-02-01T10:00:00Z"}]},
 {"name":"Another","buckets":[{"id":"e","window":"weekly","remaining_fraction":0,"reset_time":"2031-03-01T10:00:00Z"}]}
 ]}}}`))
	if len(r.Windows) != 2 {
		t.Fatal(r)
	}
	w := r.Windows[0]
	if w.ID != "a" || w.Model != "Example" || w.DurationMins != 10080 || *w.UsedPercent != 75 || !w.ResetsAt.Equal(time.Date(2031, 2, 1, 8, 0, 0, 0, time.UTC)) || *r.Windows[1].UsedPercent != 100 {
		t.Fatal(r)
	}
}
