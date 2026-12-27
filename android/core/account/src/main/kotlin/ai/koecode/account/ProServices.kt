// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.account

import kotlinx.serialization.json.JsonArray
import kotlinx.serialization.json.JsonObject
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrlOrNull

/**
 * The facts about KoeCode's services that the engine, the services and every app share: `assets/pro/services.json`,
 * generated from their one source (`assets/signed/services.go`) and written into the app's assets at build. The
 * app keeps no copy of these values.
 */
data class ProServices(
    val appPlatforms: List<Platform>,
    val releasePushRelay: RelayConfig,
    val releaseAccountsService: Service,
) {
    /** A platform an installation may declare; [computer]: a Mac or desktop app's, the only ones that buy. */
    data class Platform(val name: String, val computer: Boolean)

    /** The accounts service of a release build, with its published keys (`ed25519:<base64>`). */
    data class Service(val baseUrl: HttpUrl, val audience: String, val keys: List<String>)

    companion object {
        /** The file's text; null when it is not the generated file's shape (a broken build). */
        fun parse(text: String): ProServices? {
            val root = Json.parseObject(text) ?: return null
            val platforms = (root["app_platforms"] as? JsonArray)?.map { item ->
                val o = item as? JsonObject ?: return null
                Platform(o.string("name") ?: return null, o.boolean("computer") ?: return null)
            } ?: return null
            val relay = root["release_push_relay"] as? JsonObject ?: return null
            val service = root["release_accounts_service"] as? JsonObject ?: return null
            return ProServices(
                appPlatforms = platforms,
                releasePushRelay = RelayConfig(
                    baseUrl = relay.string("base_url")?.toHttpUrlOrNull() ?: return null,
                    audience = relay.string("audience") ?: return null,
                    maxEngines = relay.long("max_items")?.toInt()?.takeIf { it > 0 } ?: return null,
                ),
                releaseAccountsService = Service(
                    baseUrl = service.string("base_url")?.toHttpUrlOrNull() ?: return null,
                    audience = service.string("audience") ?: return null,
                    keys = (service["keys"] as? JsonArray)?.map { (it as? kotlinx.serialization.json.JsonPrimitive)?.content ?: return null }
                        ?: return null,
                ),
            )
        }
    }
}

/**
 * Which accounts service the app talks to and whose keys it trusts: in a release build the one of [ProServices] (the
 * app holds only public keys). The test-only key, whose seed is public, is trusted only in a debug or test build, and
 * only those may point at another service (`appsim` in the tests and on the emulator).
 */
class AccountConfig private constructor(
    val baseUrl: HttpUrl,
    /** The canonical host name the service checks in every signed request. */
    val audience: String,
    val keys: List<ProProof.PinnedKey>,
    val allowTestKey: Boolean,
) {
    companion object {
        fun release(services: ProServices, debugBuild: Boolean): AccountConfig = services.releaseAccountsService.let {
            AccountConfig(it.baseUrl, it.audience, it.keys.mapNotNull(ProProof.PinnedKey::parse), allowTestKey = debugBuild)
        }

        /** Another service with its keys; only in a debug or test build, where the test-only key counts. */
        fun local(baseUrl: HttpUrl, audience: String, keys: List<String>, debugBuild: Boolean): AccountConfig? =
            if (debugBuild) AccountConfig(baseUrl, audience, keys.mapNotNull(ProProof.PinnedKey::parse), allowTestKey = true) else null
    }
}

/**
 * KoeCode's push relay, where an installation with Pro registers its push destination for its engines (account mode,
 * `docs/push.md`): in a release build the one of [ProServices]; a debug or test build may point
 * at another (`appsim`).
 */
data class RelayConfig(
    val baseUrl: HttpUrl,
    /** The relay's canonical host name, checked in every signed request. */
    val audience: String,
    /** The most engines one registration names; more go in several calls. */
    val maxEngines: Int,
) {
    companion object {
        /** Another relay; only in a debug or test build. It keeps the release relay's cap on engines. */
        fun local(services: ProServices, baseUrl: HttpUrl, audience: String, debugBuild: Boolean): RelayConfig? =
            if (debugBuild) RelayConfig(baseUrl, audience, services.releasePushRelay.maxEngines) else null
    }
}
