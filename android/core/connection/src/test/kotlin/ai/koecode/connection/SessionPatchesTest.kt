// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.connection

import ai.koecode.testing.fixtures.KoeWireFixtures
import ai.koecode.koewire.SessionActivity
import ai.koecode.koewire.SessionChanges
import ai.koecode.koewire.SessionStatus
import ai.koecode.koewire.TurnOrigin
import kotlin.test.Test
import kotlin.test.assertEquals

/** A session's patches both ways: what [SessionDiff] writes, [patched] applies, field by field generically. */
class SessionPatchesTest {
    private val base = KoeWireFixtures.session("s1", name = "api", projectId = "p1")
    private val permission = KoeWireFixtures.permission(tool = "Bash", toolUseId = "toolu_1", words = "ls", allowAlways = true)

    /** Pairs of versions of one session: fields that change, appear and go. */
    private val versions = listOf(
        base,
        base.copy(activity = SessionActivity.Working, currentTool = "Bash", turnOrigin = TurnOrigin.User),
        base.copy(activity = SessionActivity.WaitingPermission, pendingPermission = permission, model = "opus"),
        base.copy(status = SessionStatus.Stopped, projectId = null, awaitingReplySince = 1_700_000_000_000),
        base.copy(name = "api-2", activeSubagentIds = listOf("a1", "a2"), holdingPeerMessage = true, taskArea = "web"),
    )

    @Test
    fun aPatchWrittenByTheDiffTakesEveryVersionToTheNext() {
        for (before in versions) {
            for (after in versions) {
                val diff = SessionDiff(before, after)
                val patch = diff.patch(before.id, before.rev + 1)
                assertEquals(after.copy(rev = before.rev + 1), before.patched(patch.rev, patch.changes, patch.unset), "$before → $after")
            }
        }
    }

    @Test
    fun anUnsetNameThatIsRequiredOrUnknownIsIgnored() {
        val withModel = base.copy(model = "opus")
        val patched = withModel.patched(2, SessionChanges(), listOf("name", "a_field_of_a_later_schema", "model"))
        assertEquals(withModel.copy(rev = 2, model = null), patched)
    }
}
