// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine.domain

import ai.koecode.koewire.RpcErrorCode
import ai.koecode.testing.engine.FakeRpcError
import ai.koecode.testing.scenario.catalogText
import ai.koecode.testing.scenario.Scenario

/**
 * The sessions and projects the engine knows, as its domain backends look them up (git, files, knowledge
 * and processes share one): [FakeDomain.seed] fills it from a scenario, a test sets what it needs.
 */
class FakeProjects {
    /** A session's folder (`full_path`); null for a session the engine does not know. */
    @Volatile var sessionFolder: (sessionId: String) -> String? = { null }

    /** Whether the engine knows the project. */
    @Volatile var exists: (projectId: String) -> Boolean = { true }

    /** A known project's root folder (`root_directory`); null when it has none. */
    @Volatile var rootOf: (projectId: String) -> String? = { "/fake/projects/$it" }

    /** The sessions and projects of [scenario]. */
    fun follow(scenario: Scenario) {
        sessionFolder = { id -> scenario.sessions.firstOrNull { it.id == id }?.fullPath }
        exists = { id -> scenario.projects.any { it.id == id } }
        rootOf = { id -> scenario.projects.firstOrNull { it.id == id }?.rootDirectory }
    }

    /** [projectId], when the engine knows it; `not_found` otherwise. */
    internal fun known(projectId: String): String =
        projectId.takeIf(exists) ?: throw FakeRpcError(RpcErrorCode.NotFound, "no project $projectId", catalogText("project_not_found", "project" to projectId))

    /**
     * The folder of a call's scope, as every `git.*` and `files.*` method names it: exactly one of
     * [sessionId] and [projectId] (none or both is `invalid_params`), and a session or project without a
     * folder here is `not_found`.
     */
    internal fun folder(sessionId: String?, projectId: String?): String {
        if ((sessionId == null) == (projectId == null)) throw FakeRpcError(RpcErrorCode.InvalidParams, "exactly one of session_id and project_id")
        val folder = if (sessionId != null) sessionFolder(sessionId) else projectId?.takeIf(exists)?.let(rootOf)
        return folder ?: throw FakeRpcError(RpcErrorCode.NotFound, "no session or project ${sessionId ?: projectId}")
    }
}
