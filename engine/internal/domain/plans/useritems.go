// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package plans

// What the plans have for the user, read from the same view as the blocks
// (NeedsOf) and never from a memory of what was told: the plans' source of
// the engine's alerts. A need of a plan reaches the user here only when no
// session answers for it: the plan is the user's, or Koe answers for it and there is no Koe's session. A need a
// session or Koe answers for blocks that session instead (RecomputeNeeds),
// and its alert is that block's. News (a plan completed) is
// the user's when it is for the user, and also when the session it is for
// cannot take it now (stopped, gone, unavailable or held by a draft): derived
// from the state, it goes once that session can take it again.

// UserItem is one thing a plan has for the user: a need (Need) or news
// (Info), exactly one of them set.
type UserItem struct {
	// Plan is the plan's record, as the store had it.
	Plan *Record
	Need *Need
	Info *Info
}

// UserItems are the user's items of every plan, in the store's order.
func (rs *RunService) UserItems() []UserItem {
	var out []UserItem
	for _, rec := range rs.svc.store.All() {
		out = append(out, rs.userItems(&rec)...)
	}
	return out
}

// userItems are the user's items of the plan rec.
func (rs *RunService) userItems(rec *Record) []UserItem {
	pn := rs.Needs(rec)
	var out []UserItem
	for i := range pn.Needs {
		if rs.recipient(pn.Needs[i].Responsible) == "" {
			out = append(out, UserItem{Plan: rec, Need: &pn.Needs[i]})
		}
	}
	for i := range pn.Info {
		if to := rs.recipient(pn.Info[i].To); to == "" || !rs.available(to) ||
			(rs.cfg.DraftHoldsNotice != nil && rs.cfg.DraftHoldsNotice(to, rec.Plan.ID)) {
			out = append(out, UserItem{Plan: rec, Info: &pn.Info[i]})
		}
	}
	return out
}
