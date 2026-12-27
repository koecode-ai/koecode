// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import kotlin.test.Test
import kotlin.test.assertEquals
import kotlin.test.assertFalse
import kotlin.test.assertNotNull
import kotlin.test.assertNull
import kotlin.test.assertTrue
import okhttp3.HttpUrl.Companion.toHttpUrl

/** Which service a build trusts (contract point 17), from `assets/pro/services.json` as it is. */
class ProServicesTest {
    private val services = assertNotNull(ProServices.parse(proCases("services.json").readText()))

    @Test
    fun androidIsAPhoneThatMayDeclareItself() {
        assertEquals(false, services.appPlatforms.single { it.name == "android" }.computer)
    }

    @Test
    fun theReleaseServicesAreHttps() {
        assertEquals("https", services.releaseAccountsService.baseUrl.scheme)
        assertEquals("https", services.releasePushRelay.baseUrl.scheme)
        assertEquals(services.releaseAccountsService.baseUrl.host, services.releaseAccountsService.audience)
        assertTrue(services.releasePushRelay.maxEngines > 0)
    }

    @Test
    fun onlyADebugBuildTrustsTheTestKeyOrAnotherService() {
        assertFalse(AccountConfig.release(services, debugBuild = false).allowTestKey)
        assertTrue(AccountConfig.release(services, debugBuild = true).allowTestKey)
        val local = "http://127.0.0.1:1".toHttpUrl()
        assertNull(AccountConfig.local(local, "billing.test", emptyList(), debugBuild = false))
        assertNull(RelayConfig.local(services, local, "push.test", debugBuild = false))
        assertNotNull(AccountConfig.local(local, "billing.test", emptyList(), debugBuild = true))
    }

    @Test
    fun aBrokenFileIsNoServices() {
        assertNull(ProServices.parse("{}"))
        assertNull(ProServices.parse("not json"))
    }
}
