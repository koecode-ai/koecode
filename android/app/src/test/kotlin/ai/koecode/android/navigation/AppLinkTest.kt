// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class AppLinkTest {

    @Test
    fun sessionLinkOpensTheChat() {
        val link = AppLink.parse("koecode://session/x/y")
        assertEquals(AppLink.Session("x", "y"), link)
        assertEquals(ChatRoute(engineId = "x", sessionId = "y"), link?.route)
    }

    @Test
    fun sessionIdsArePercentDecoded() {
        assertEquals(
            AppLink.Session("engine 1", "a+b/c"),
            AppLink.parse("koecode://session/engine%201/a+b%2Fc"),
        )
    }

    @Test
    fun sessionLinkIsWrittenBackAsItIsRead() {
        assertEquals("koecode://session/x/y", AppLink.Session("x", "y").uri)
        val odd = AppLink.Session("engine 1", "a+b/c")
        assertEquals("koecode://session/engine%201/a%2Bb%2Fc", odd.uri)
        assertEquals(odd, AppLink.parse(odd.uri))
    }

    @Test
    fun filesLinkOpensTheFileInTheSessionsFiles() {
        val link = AppLink.Files("x", "y", "/home/dev/mi web/a+b.ts")
        assertEquals("koecode://files/x/y?path=%2Fhome%2Fdev%2Fmi%20web%2Fa%2Bb.ts", link.uri)
        assertEquals(link, AppLink.parse(link.uri))
        assertEquals(FilesRoute(engineId = "x", sessionId = "y", path = "/home/dev/mi web/a+b.ts", file = true), link.route)
        assertNull(AppLink.parse("koecode://files/x/y"))
    }

    @Test
    fun webLinkOpensTheSessionsPage() {
        val link = AppLink.parse("koecode://web/x/y")
        assertEquals(AppLink.Web("x", "y"), link)
        assertEquals(WebViewRoute(engineId = "x", sessionId = "y"), link?.route)
        assertEquals("koecode://web/x/y", AppLink.Web("x", "y").uri)
        val odd = AppLink.Web("engine 1", "a+b/c")
        assertEquals(odd, AppLink.parse(odd.uri))
        assertNull(AppLink.parse("koecode://web/x"))
    }

    @Test
    fun escalationLinkOpensTheListWithItsSheet() {
        val link = AppLink.parse("koecode://escalation/e1/d1")
        assertEquals(AppLink.Escalation("e1", "d1"), link)
        assertEquals(SessionsRoute, link?.route)
        assertEquals("koecode://escalation/e1/d1", AppLink.Escalation("e1", "d1").uri)
        assertEquals(null, AppLink.parse("koecode://escalation/e1"))

        // With the list in the stack: back to it, no new copy, and the escalation's sheet over it.
        val opened = mutableListOf<Any>()
        val sheets = mutableListOf<Pair<String, String>>()
        link!!.follow(backToList = { true }, open = { opened += it }, openEscalation = { e, d -> sheets += e to d })
        assertEquals(emptyList<Any>(), opened)
        assertEquals(listOf("e1" to "d1"), sheets)
        // Without it (the first run just ended): the list opens, then the sheet.
        link.follow(backToList = { false }, open = { opened += it }, openEscalation = { e, d -> sheets += e to d })
        assertEquals(listOf<Any>(SessionsRoute), opened)
        assertEquals(2, sheets.size)
    }

    @Test
    fun otherLinksOpenTheirScreenAndNoSheet() {
        val opened = mutableListOf<Any>()
        var backs = 0
        AppLink.Session("e1", "s1").follow(backToList = { backs++; true }, open = { opened += it }, openEscalation = { _, _ -> error("no sheet") })
        assertEquals(listOf<Any>(ChatRoute(engineId = "e1", sessionId = "s1")), opened)
        assertEquals(0, backs)
        AppLink.Sessions.follow(backToList = { backs++; true }, open = { opened += it }, openEscalation = { _, _ -> error("no sheet") })
        assertEquals(1, backs)
        assertEquals(1, opened.size)
    }

    @Test
    fun pairLinkKeepsTheWholeLink() {
        val uri = "koecode://pair?host=192.168.1.5&port=8743&token=abc"
        val link = AppLink.parse(uri)
        assertEquals(AppLink.Pair(uri), link)
        assertEquals(PairingRoute(link = uri), link?.route)
        assertEquals(AppLink.Pair("koecode://pair"), AppLink.parse("koecode://pair"))
    }

    @Test
    fun otherLinksAreIgnored() {
        assertNull(AppLink.parse("https://koecode.ai/session/x/y"))
        assertNull(AppLink.parse("koecode://session/x"))
        assertNull(AppLink.parse("koecode://session/x/y/z"))
        assertNull(AppLink.parse("koecode://settings"))
        assertNull(AppLink.parse("koecode://session/%20/y"))
        assertNull(AppLink.parse("not a uri"))
    }
}
