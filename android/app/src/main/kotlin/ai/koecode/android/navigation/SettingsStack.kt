// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.navigation

import ai.koecode.android.feature.guide.GuidePage

/**
 * The sections of Settings: the rows of the phone's Settings and of the side bar of a wide window.
 * [route] is the screen each opens, and [guidePage] the page of the guide its «?» does.
 */
enum class SettingsSection(val route: Any, val guidePage: GuidePage) {
    General(GeneralRoute, GuidePage.General),
    Account(AccountRoute(settings = true), GuidePage.Account),
    Connection(EnginesRoute, GuidePage.Engines),
    Conversation(VoiceSettingsRoute, GuidePage.Conversation),
    Notifications(NotificationSettingsRoute, GuidePage.Notifications),
    Agents(AgentsSettingsRoute(), GuidePage.Agents),
    Mcp(McpSettingsRoute, GuidePage.Mcp),
    About(AboutRoute, GuidePage.Help),
    ;

    companion object {
        /** The section [route] is the screen of, whatever it opens on (Agents on an engine); null for any other screen. */
        fun of(route: Any): SettingsSection? = entries.firstOrNull { it.route::class == route::class }
    }
}

/** The last section of Settings seen, which a wide window opens Settings on. In memory only: the app starts on its base. */
class LastSettingsSection {
    var value: SettingsSection = SettingsSection.Connection
}

/** What an operation does to the back stack: its first [keep] entries stay, and [push] goes on top of them. */
data class StackChange(val keep: Int, val push: Any? = null) {
    fun applyTo(entries: List<Any>): List<Any> = entries.take(keep) + listOfNotNull(push)
}

/**
 * The app's one rule of where Settings opens and where back takes the user (`assets/navigation/README.md`, with its
 * table of cases). It keeps nothing: [entries] are the routes of the NavHost's back stack, bottom first, and each
 * operation says the change the NavHost makes.
 *
 * Under Settings is the base, where the user was: the session list alone, or with a session and its places on top.
 * The base's own back (from a session to the list) is the NavHost's, not this rule's. The table's `up` is the
 * breadcrumbs', which Android does not have.
 */
class SettingsStack(val entries: List<Any>, private val layout: PaneLayout) {

    /** Where Settings starts: its first entry, after the last one of the base. */
    private val start: Int = run {
        val run = entries.indexOfLast { !isSettings(it) && !followsBelow(it) } + 1
        (run until entries.size).firstOrNull { isSettings(entries[it]) } ?: entries.size
    }

    /** Whether a screen of Settings, or one opened from there, is on top. */
    val isInSettings: Boolean get() = start < entries.size

    /** The section of the screen on top: its own or, for a page, the one it belongs to. Null outside Settings. */
    val section: SettingsSection?
        get() = entries.drop(start).asReversed().firstNotNullOfOrNull(::sectionOfPage)

    /** Enters Settings: the last section seen on a wide window, the list of sections on a phone. In Settings, nothing. */
    fun open(last: SettingsSection): StackChange = when {
        isInSettings -> unchanged
        layout == PaneLayout.Two -> push(last.route)
        else -> push(SettingsRoute)
    }

    /** Chooses [section]: on a wide window in place of everything of Settings, on a phone on top of the list. */
    fun section(section: SettingsSection): StackChange = when {
        layout == PaneLayout.Single -> push(section.route)
        entries.getOrNull(start)?.let(::sectionOfRoute) == section -> StackChange(start + 1)
        else -> StackChange(start, section.route)
    }

    /** Opens [page] on top, from a row or a link. The screen already on top does not stack again. */
    fun push(page: Any): StackChange = if (entries.lastOrNull() == page) unchanged else StackChange(entries.size, page)

    /** Where the user was: the screen on top goes. */
    fun back(): StackChange = if (isInSettings) StackChange(entries.size - 1) else unchanged

    /** Leaves [base], a session or one of its places, alone over the list. The same session, already there, stays as it is. */
    fun select(base: Any): StackChange {
        val there = entries.take(start).indexOfLast { isSameBase(it, base) }
        return if (there >= 0) StackChange(there + 1) else StackChange(entries.indexOf(SessionsRoute) + 1, base)
    }

    /** The last section seen, [last] until now: the topmost one in the stack. A phone's list of sections is none. */
    fun seen(last: SettingsSection): SettingsSection = entries.drop(start).asReversed()
        .firstNotNullOfOrNull(::sectionOfRoute) ?: last

    // When the phone widens, its section list becomes the sidebar and the detail shows Engines.
    private fun sectionOfRoute(route: Any): SettingsSection? =
        if (route == SettingsRoute && layout == PaneLayout.Two) SettingsSection.Connection else SettingsSection.of(route)

    private val unchanged get() = StackChange(entries.size)

    private fun isSameBase(entry: Any, base: Any): Boolean = when {
        entry is ChatRoute && base is ChatRoute -> entry.engineId == base.engineId && entry.sessionId == base.sessionId
        else -> entry == base
    }

    private fun sectionOfPage(route: Any): SettingsSection? = when (route) {
        is EngineDetailRoute -> SettingsSection.Connection
        is VoiceTestRoute -> SettingsSection.Conversation
        is LicensesRoute, is LicenseTextRoute -> SettingsSection.About
        is GuideRoute, is GuidePageRoute, is WhatsNewRoute -> SettingsSection.About
        else -> sectionOfRoute(route)
    }

    private companion object {
        /** The screens of Settings, wherever they are opened from. */
        fun isSettings(route: Any): Boolean = when (route) {
            SettingsRoute, EnginesRoute, McpSettingsRoute, VoiceSettingsRoute, NotificationSettingsRoute, GeneralRoute, AboutRoute, LicensesRoute -> true
            is AgentsSettingsRoute, is EngineDetailRoute, is LicenseTextRoute -> true
            is AccountRoute -> route.settings
            is GuideRoute -> route.settings
            is WhatsNewRoute -> route.settings
            else -> false
        }

        /** The screens that are Settings' only when opened from there: a session, the first run or an update open them too. */
        fun followsBelow(route: Any): Boolean = when (route) {
            is AccountRoute, is GuideRoute, is GuidePageRoute, is PairingRoute -> true
            is WhatsNewRoute -> route.versions.isEmpty()
            is VoiceTestRoute -> !route.onboarding
            else -> false
        }
    }
}
