// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.sessions

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

/** «Nueva sesión»'s folder: it decides the project, the innermost one; a folder in none goes to «Nuevo proyecto…». */
class NewSessionFolderTest {
    private val koecode = ProjectChoice("p1", "KoeCode", "/home/me/koecode")
    private val app = ProjectChoice("p2", "App", "/home/me/koecode/App/")
    private val web = ProjectChoice("p3", "Web", """C:\work\web""")
    private val rootless = ProjectChoice("koewire", "Old", null)
    private val projects = listOf(koecode, app, web, rootless)

    @Test
    fun `the folder decides the project, the innermost when roots nest`() {
        assertEquals(FolderPlace.InProject(koecode, ""), FolderPlace.of(projects, "/home/me/koecode/"))
        assertEquals(FolderPlace.InProject(koecode, "daemon/cmd"), FolderPlace.of(projects, " /home/me/koecode/daemon/cmd "))
        assertEquals(FolderPlace.InProject(app, ""), FolderPlace.of(projects, "/home/me/koecode/App"))
        assertEquals(FolderPlace.InProject(app, "macOS"), FolderPlace.of(projects, "/home/me/koecode/App/macOS"))
        assertEquals(FolderPlace.InProject(web, "src"), FolderPlace.of(projects, """C:\work\web\src"""))
    }

    @Test
    fun `a folder that only starts like a root, or is in no project, is in none`() {
        assertEquals(FolderPlace.NoProject, FolderPlace.of(projects, "/home/me/koecode-old"))
        assertEquals(FolderPlace.NoProject, FolderPlace.of(projects, "/srv/site"))
    }

    @Test
    fun `nothing written, or a path that is not absolute, has no place yet`() {
        assertEquals(FolderPlace.Empty, FolderPlace.of(projects, "  "))
        assertEquals(FolderPlace.NotAbsolute, FolderPlace.of(projects, "~/koecode"))
        assertEquals(FolderPlace.NotAbsolute, FolderPlace.of(projects, "koecode/App"))
    }

    @Test
    fun `a new project is named after its folder, and never on another project's root`() {
        assertEquals(NewProjectDraft("site", "/srv/site/"), NewProjectDraft.of(" /srv/site/ "))
        assertEquals("web", NewProjectDraft.of("""C:\work\web""").name)
        assertTrue(NewProjectDraft.of("/srv/site").canCreate(projects))
        assertEquals(app, NewProjectDraft("Again", "/home/me/koecode/App").takenBy(projects))
        assertFalse(NewProjectDraft("Again", "/home/me/koecode/App").canCreate(projects))
        assertFalse(NewProjectDraft(" ", "/srv/site").canCreate(projects))
        assertFalse(NewProjectDraft("site", "srv/site").canCreate(projects))
        assertNull(NewProjectDraft("site", "").takenBy(projects))
    }

    @Test
    fun `the project roots complete the folder as typed`() {
        assertEquals(listOf(koecode, app, web), folderSuggestions(projects, ""))
        assertEquals(listOf(koecode, app), folderSuggestions(projects, "/home/me/k"))
        assertEquals("the folder itself is not offered again", listOf(app), folderSuggestions(projects, "/home/me/koecode"))
        assertEquals(emptyList<ProjectChoice>(), folderSuggestions(projects, "/srv"))
    }
}
