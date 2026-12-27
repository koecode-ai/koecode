// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package platform

// ScheduledTask is what ReadScheduledTask reads of a task of the Task
// Scheduler: the program its first action starts and that program's
// arguments, as the task has them (a task made with schtasks /TR keeps the
// program's quotes; one made from XML has the program as written). Both
// are empty when the task's first
// action starts no program (it sends an e-mail or shows a message, both
// deprecated) or it has no action.
type ScheduledTask struct {
	Command   string
	Arguments string
}
