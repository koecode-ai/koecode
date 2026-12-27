// SPDX-License-Identifier: BSD-3-Clause
// Copyright © 2026 Think Big Labs S.L.
package io.tailcat

import kotlin.test.AfterTest
import kotlin.test.Test
import kotlin.test.assertFalse
import kotlin.test.assertTrue

/** An address or a DERP map cannot turn the relay's certificate checks off unless a test allows it. */
class InsecureRelayTrustTest {
    private val insecureAddress = TailcatAddress(
        NodePublicKey(ByteArray(32) { 7 }),
        regions = listOf(DERPRegion(1, listOf(DERPNode("relay.example", derpPort = 443, insecureForTests = true)))),
    ).encode()

    private val insecureMap = """
        {"Regions":{"1":{"RegionID":1,"Nodes":[{"Name":"1a","RegionID":1,"HostName":"relay.example",
        "DERPPort":443,"InsecureForTests":true}]}}}
    """.trimIndent()

    @AfterTest fun reset() { InsecureRelayTrust.enabledForTests = false }

    @Test fun anAddressCannotAskForAnInsecureRelay() {
        val node = TailcatAddress.parse(insecureAddress).regions.single().nodes.single()
        assertFalse(node.insecureForTests)
    }

    @Test fun aDerpMapCannotAskForAnInsecureRelay() {
        assertFalse(DERPMapProvider.parse(insecureMap).single().nodes.single().insecureForTests)
    }

    @Test fun onlyATestCanAllowIt() {
        InsecureRelayTrust.enabledForTests = true
        assertTrue(TailcatAddress.parse(insecureAddress).regions.single().nodes.single().insecureForTests)
        assertTrue(DERPMapProvider.parse(insecureMap).single().nodes.single().insecureForTests)
        assertFalse(InsecureRelayTrust.allows(false))
    }
}
