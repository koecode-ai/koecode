// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.common

import ai.koecode.android.TestFixtures
import ai.koecode.android.feature.chat.ChatPageModel
import ai.koecode.state.ClientState
import ai.koecode.state.SessionRef
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Test

class ProjectPlaceTest {
    @Test
    fun `Web is offered only while the app keeps a page for the session`() {
        // No project and no folder: Web still is with a page.
        val session = TestFixtures.session("s", projectId = null).copy(fullPath = "")
        assertFalse(ProjectPlace.Web.isOffered(session))
        assertTrue(ProjectPlace.Web.isOffered(session, hasWebPage = true))
        assertTrue(ProjectPlace.Web in ProjectPlace.offered(session, hasWebPage = true))
        assertFalse(ProjectPlace.Web in ProjectPlace.offered(session))
    }

    @Test
    fun `Git is offered only once git repos found a repository in the session's folder`() {
        val session = TestFixtures.session("s").copy(fullPath = "/w/app")
        assertFalse(ProjectPlace.Git.isOffered(session))
        assertFalse(ProjectPlace.Git.isOffered(session, hasGitRepository = false))
        assertTrue(ProjectPlace.Git.isOffered(session, hasGitRepository = true))
    }

    @Test
    fun `the chat's page has the Web entry when its session has a page`() {
        val client = ClientState(listOf(TestFixtures.engine("e1", sessions = listOf(TestFixtures.session("s")))))
        val ref = SessionRef("e1", "s")
        assertTrue(ProjectPlace.Web in ChatPageModel.of(client, ref, hasWebPage = true)!!.places)
        assertFalse(ProjectPlace.Web in ChatPageModel.of(client, ref)!!.places)
    }
}
