package io.tailcat

import io.tailcat.platform.*
import kotlin.test.*

class DerpMapTest {
    private val tailcatMap = """{"Regions":{"302":{"RegionID":302,"RegionCode":"tc302","RegionName":"Tailcat 302",
        "Nodes":[{"Name":"302a","RegionID":302,"HostName":"tc302a.ipn.dev"}]}}}"""
    private fun cached(fetchedAtMillis: Long) = MemoryDERPMapCache().apply { store(DERPMapCacheEntry(tailcatMap, "\"v1\"", fetchedAtMillis)) }
    // Connection refused locally, so fetches fail without touching the network.
    private val unreachable = "https://127.0.0.1:1/derpmap.json"

    // Local change: neither endpoint has an implicit map.
    @Test fun noDefaultMap() {
        assertTrue(ClientConfiguration().mapProvider.url.isNullOrEmpty())
        assertTrue(ServerConfiguration().mapProvider.url.isNullOrEmpty())
    }
    @Test fun noStaleFallbackEvenForAnExplicitServerMap() {
        var requests = 0
        val provider = DERPMapProvider(unreachable, cached(wallClockMillis())) { _, _, _, _ ->
            requests++
            error("offline")
        }
        assertFails { provider.serverRegions { false } }
        assertEquals(1, requests)
    }
}
