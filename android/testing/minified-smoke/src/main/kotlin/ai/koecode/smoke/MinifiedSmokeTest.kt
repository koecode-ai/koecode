// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.smoke

import ai.koecode.testing.control.FakeEngineAddress
import ai.koecode.testing.control.FakeEngineArguments
import ai.koecode.testing.control.pollUntil as poll
import ai.koecode.testtags.ChatTestTags
import ai.koecode.testtags.EngineDetailTestTags
import ai.koecode.testtags.OnboardingTestTags
import ai.koecode.testtags.PairingTestTags
import ai.koecode.testtags.RemoteTerminalTestTags
import ai.koecode.testtags.SessionsTestTags
import ai.koecode.testtags.SettingsTestTags
import ai.koecode.testtags.TerminalTestTags
import ai.koecode.testtags.VoiceBarTestTags
import ai.koecode.testtags.VoiceTestTestTags
import android.Manifest
import android.content.res.Resources
import android.hardware.camera2.CameraManager
import android.media.AudioManager
import android.os.Handler
import android.os.Looper
import android.os.ParcelFileDescriptor
import android.util.Log
import android.view.accessibility.AccessibilityNodeInfo
import android.view.accessibility.AccessibilityNodeInfo.AccessibilityAction
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.uiautomator.By
import androidx.test.uiautomator.BySelector
import androidx.test.uiautomator.Direction
import androidx.test.uiautomator.StaleObjectException
import androidx.test.uiautomator.UiDevice
import androidx.test.uiautomator.UiObject2
import androidx.test.uiautomator.Until
import java.io.ByteArrayOutputStream
import java.util.Collections
import java.util.regex.Pattern
import org.junit.After
import org.junit.Assume.assumeTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/**
 * The smoke test of the minified build: the app as R8 leaves it for Play (build type
 * `minified`: the release signed with the debug key), driven from this separate APK, against the fake hosts
 * of scripts/fake-hosts.sh («demo»). With the fake engine (KoeWire: koewire, the Keystore identity's mTLS):
 *
 * 1. pair by PIN from the pairing screen, opened from the first run's welcome (the voice test comes after: skipped,
 *    then the first run's last page);
 * 2. see its sessions and open the chat of «koecode»;
 * 3. send a message and see the agent's answer;
 * 4. open the agent's terminal (Termux's view): the app subscribes, and a line typed reaches the host;
 * 5. turn voice on until it listens (the foreground service, the microphone, its notification; the frames go
 *    through Silero VAD, sherpa-onnx's JNI, all along), and finish it;
 * 6. unpair it from Settings.
 *
 * And the QR scanner opens the camera through CameraX (its frames go to zxing-cpp) and lets it go.
 *
 * Nothing here calls the app's code: the test tags are :core:testtags's (the app's screens set the same), the
 * strings are read from the installed app's resources by name, and the rest is the shell, the platform's services and the hosts'
 * control port. Recognition is not part of it (VoiceModeUiTest dictates WAVs into the debug build).
 *
 *     KOECODE_CHECK_DEVICE=emulator-5554 scripts/minified-smoke.sh
 */
@RunWith(AndroidJUnit4::class)
class MinifiedSmokeTest {

    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.context
    private val device = UiDevice.getInstance(instrumentation)
    private val appResources: Resources by lazy { context.packageManager.getResourcesForApplication(APP) }

    /** The fake engine given to this run, if any. */
    private val engine: FakeEngineAddress? by lazy {
        FakeEngineAddress.parse(InstrumentationRegistry.getArguments().getString(FakeEngineArguments.ENGINE))
    }

    private val pin: String get() = InstrumentationRegistry.getArguments().getString(FakeEngineArguments.PIN) ?: FakeEngineArguments.DEFAULT_PIN

    /** The device's heads-up setting before the test, given back after it. */
    private var headsUp: String = ""

    @Before
    fun freshApp() {
        // The app's notifications (a host's permission, its question) would drop over the top bar, where the
        // taps go to the screen, not to the app's view: no heads-up while the test runs.
        headsUp = shell("settings get global $HEADS_UP").trim()
        shell("settings put global $HEADS_UP 0")
        // Nothing paired from an earlier test, then allowed beforehand so that no system dialog covers the app:
        // the voice test and voice mode ask for the microphone, pairing for the notifications, the scanner for
        // the camera.
        shell("pm clear $APP")
        PERMISSIONS.forEach { instrumentation.uiAutomation.grantRuntimePermission(APP, it) }
        shell("am start -W -n $APP/$ACTIVITY")
        check(device.wait(Until.hasObject(By.pkg(APP).depth(0)), TIMEOUT_MS)) { "the app did not start" }
        // A fresh install starts on the first run's welcome, whose button opens pairing.
        await(By.res(OnboardingTestTags.WELCOME))
    }

    @After
    fun stopApp() {
        shell("am force-stop $APP")
        if (headsUp == "null" || headsUp.isEmpty()) shell("settings delete global $HEADS_UP") else shell("settings put global $HEADS_UP $headsUp")
    }

    @Test
    fun pairsChatsOpensTheAgentsTerminalAndTurnsVoiceOnAndOffWithTheFakeEngine() {
        val engine = engine
        assumeTrue("No fake hosts: run scripts/fake-hosts.sh and pass their addresses (scripts/minified-smoke.sh does both)", engine != null)
        runCatching { exercise(engine!!) }.onFailure {
            logScreen()
            throw AssertionError("With the fake engine $engine: ${it.message}", it)
        }
    }

    @Test
    fun theQrScannerOpensTheCameraAndLetsItGo() {
        val cameras = context.getSystemService(CameraManager::class.java)
        assumeTrue("This device has no camera", cameras.cameraIdList.isNotEmpty())
        val inUse = Collections.synchronizedSet(mutableSetOf<String>())
        val watch = object : CameraManager.AvailabilityCallback() {
            override fun onCameraAvailable(cameraId: String) {
                inUse -= cameraId
            }

            override fun onCameraUnavailable(cameraId: String) {
                inUse += cameraId
            }
        }
        cameras.registerAvailabilityCallback(watch, Handler(Looper.getMainLooper()))
        try {
            await(By.res(OnboardingTestTags.START)).click()
            val scan = By.res(PairingTestTags.SCAN)
            await(scan).click()
            check(device.wait(Until.gone(scan), TIMEOUT_MS)) { "the scanner did not open" }
            pollUntil("the camera opened by the scanner") { inUse.isNotEmpty() }
            Thread.sleep(SCANNER_RUN_MS)
            device.pressBack()
            await(scan)
            pollUntil("the camera released") { inUse.isEmpty() }
            device.pressBack()
            await(By.res(OnboardingTestTags.WELCOME))
        } finally {
            cameras.unregisterAvailabilityCallback(watch)
        }
    }

    // --- The engine ------------------------------------------------------------------------------------

    private fun exercise(host: FakeEngineAddress) {
        val control = host.control
        control.up()
        control.reset()

        // 1. Pairing by PIN, from the first run's welcome.
        await(By.res(OnboardingTestTags.START)).click()
        tap(By.text(string("engine_card_window_address")))
        find(By.res(PairingTestTags.HOST_FIELD)).text = "${host.host}:${host.port}"
        tap(By.text(string("engine_card_window_continue")))
        pollUntil("the PIN step") {
            check(!device.hasObject(By.res(PairingTestTags.FAILED))) { "the connection failed (the release writes no logcat: try the debug build)" }
            device.hasObject(By.res(PairingTestTags.PIN_FIELD))
        }
        find(By.res(PairingTestTags.PIN_FIELD)).text = pin
        pollUntil("paired") {
            check(!device.hasObject(By.res(PairingTestTags.FAILED))) { "pairing failed (the release writes no logcat: try the debug build)" }
            device.hasObject(By.res(PairingTestTags.PAIRED))
        }
        tap(By.text(string("next")))
        await(By.res(VoiceTestTestTags.SKIP)).click()
        await(By.res(OnboardingTestTags.ALERTS_NEXT)).click()
        await(By.res(OnboardingTestTags.FINISH)).click()
        await(By.res(SessionsTestTags.LIST))

        // 2. Its projects, the sessions of «KoeCode», and the chat of «koecode».
        tap(By.res(KOECODE_PROJECT))
        val row = find(By.res(KOECODE_ROW))
        val key = row.resourceName.removePrefix(SessionsTestTags.SESSION_PREFIX)
        row.click()
        val page = await(By.res(ChatTestTags.page(key)))

        // 3. A message, and the agent's answer.
        val message = "Prueba de humo KoeWire"
        page.findObject(By.res(ChatTestTags.INPUT)).text = message
        // Send shows once there is text (with the keyboard down the button is voice's wave until then).
        await(By.res(ChatTestTags.SEND).hasAncestor(By.res(ChatTestTags.page(key)))).click()
        await(By.text(message))
        await(By.textContains("Recibido: $message. Hecho."))

        // 4. The agent's terminal: the app subscribes, and a line typed reaches the host.
        val sessionId = key.substringAfter('/')
        toggleTerminal("agent_terminal")
        val terminalPage = await(By.res(ChatTestTags.terminal(key)))
        // The key row comes with a terminal that takes input; Termux's view, a plain View inside Compose's
        // AndroidView, shows no tag: it is the page's largest focusable node.
        await(By.res(TerminalTestTags.KEY_ESC))
        check(device.wait(Until.gone(By.res(RemoteTerminalTestTags.LOADING)), TIMEOUT_MS)) { "the terminal kept loading" }
        val terminal = terminalPage.findObjects(By.focusable(true)).maxByOrNull { it.visibleBounds.width() * it.visibleBounds.height() }
            ?: throw AssertionError("no terminal view on the page")
        pollUntil("the app subscribed to the agent's terminal") { control.agentTerminal(sessionId).subscribers.isNotEmpty() }
        // `input` types into whatever has the focus: the terminal, once a tap gave it the keyboard.
        terminal.click()
        pollUntil("the keyboard up for the terminal") { "mInputShown=true" in shell("dumpsys input_method") }
        shell("input text hola%shumo")
        shell("input keyevent KEYCODE_ENTER")
        pollUntil("the line typed on the host") { "hola humo" in control.agentTerminal(sessionId).typed }
        toggleTerminal("show_chat")
        check(device.wait(Until.gone(By.res(ChatTestTags.terminal(key))), TIMEOUT_MS)) { "the terminal did not close" }

        // 5. Voice on until it listens, then off.
        val chat = await(By.res(ChatTestTags.page(key)))
        hideKeyboard()
        chat.findObject(By.res(VoiceBarTestTags.WAVE)).click()
        val listening = string("voice_phase_listening")
        pollUntil("voice listening, in the foreground with the microphone open", VOICE_TIMEOUT_MS) {
            failOnVoiceError()
            device.hasObject(By.res(VoiceBarTestTags.FINISH)) && voiceServiceInForeground() && recording() && voiceNotificationSays(listening)
        }
        // Listening for a while: the microphone's frames go through Silero VAD all along.
        Thread.sleep(VOICE_LISTEN_MS)
        failOnVoiceError()
        await(By.res(VoiceBarTestTags.FINISH)).click()
        await(By.res(VoiceBarTestTags.WAVE))
        pollUntil("the voice service stopped", VOICE_TIMEOUT_MS) { !voiceServiceInForeground() }
        pollUntil("the microphone released", VOICE_TIMEOUT_MS) { !recording() }

        // 6. Back to the list, and the host unpaired from Settings.
        device.pressBack()
        await(By.res(SessionsTestTags.LIST))
        // Out of the project, to the first level (Settings is there).
        await(By.res(SessionsTestTags.PROJECT_BACK)).click()
        await(By.desc(string("settings"))).click()
        tap(By.res(SettingsTestTags.CONNECTION))
        tap(By.res(SettingsTestTags.HOST))
        tap(By.res(EngineDetailTestTags.UNPAIR))
        val unpair = string("unpair")
        pollUntil("the confirmation, tapped") { confirmButton(unpair)?.let { runCatching { it.click() }.isSuccess } == true }
        await(By.res(SettingsTestTags.ADD_HOST))
        check(device.wait(Until.gone(By.res(SettingsTestTags.HOST)), TIMEOUT_MS)) { "the host is still paired" }
        device.pressBack()
        await(By.res(SettingsTestTags.CONNECTION))
        device.pressBack()
        await(By.res(SessionsTestTags.EMPTY))
    }

    // --- The screen ------------------------------------------------------------------------------------

    /** The node matching [selector], waiting for it. */
    private fun await(selector: BySelector, timeoutMs: Long = TIMEOUT_MS): UiObject2 =
        device.wait(Until.findObject(selector), timeoutMs) ?: throw AssertionError("Timed out waiting for $selector")

    /**
     * The node matching [selector], waiting for it and scrolling the screen to it meanwhile: a scrolled screen shows
     * only what is in sight. It scrolls down to the end, then up to the top, and so on: the node may be above what is
     * shown (a screen opened scrolled, or a row that came after the first look).
     *
     * Where the end is comes from the scrollable's accessibility actions ([canScroll]), not from what
     * [UiObject2.scroll] answers: on a Compose screen it answers «no more» after the first gesture with content still
     * below, and the search went down and up half a screen for ever (the engine's detail, whose Unpair is further
     * down than half a screen).
     */
    private fun find(selector: BySelector): UiObject2 {
        val until = System.currentTimeMillis() + TIMEOUT_MS
        var direction = Direction.DOWN
        while (true) {
            device.findObject(selector)?.let { return it }
            check(System.currentTimeMillis() < until) { "Not found, even scrolling: $selector; on screen: ${onScreen()}" }
            if (!canScroll(direction)) direction = Direction.reverse(direction)
            // The screen may change under it (the scrollable goes stale): found again on the next turn.
            if (canScroll(direction)) runCatching { device.findObject(By.scrollable(true))?.scroll(direction, 0.5f) }
            Thread.sleep(POLL_MS)
        }
    }

    /**
     * Whether the screen's scrollable (the first, as `By.scrollable(true)` finds it) can still scroll [direction]:
     * it offers the accessibility action to scroll that way only while there is more content that way (Compose's
     * scroll containers and the platform's alike). False with no scrollable, or while the screen changes.
     */
    private fun canScroll(direction: Direction): Boolean = runCatching {
        val scrollable = instrumentation.uiAutomation.rootInActiveWindow?.let(::firstScrollable) ?: return false
        val action = when (direction) {
            Direction.DOWN -> AccessibilityAction.ACTION_SCROLL_DOWN
            Direction.UP -> AccessibilityAction.ACTION_SCROLL_UP
            Direction.LEFT -> AccessibilityAction.ACTION_SCROLL_LEFT
            Direction.RIGHT -> AccessibilityAction.ACTION_SCROLL_RIGHT
        }
        action in scrollable.actionList
    }.getOrDefault(false)

    /** The first scrollable node under [node], depth first (UiAutomator's order), [node] itself included. */
    private fun firstScrollable(node: AccessibilityNodeInfo): AccessibilityNodeInfo? {
        if (node.isScrollable) return node
        for (i in 0 until node.childCount) node.getChild(i)?.let(::firstScrollable)?.let { return it }
        return null
    }

    /**
     * Finds [selector] ([find]) and taps it, again when the screen recomposed between finding and tapping (the node went
     * stale).
     */
    private fun tap(selector: BySelector) {
        var stale: StaleObjectException? = null
        repeat(STALE_RETRIES) {
            try {
                find(selector).click()
                return
            } catch (e: StaleObjectException) {
                stale = e
                Thread.sleep(POLL_MS)
            }
        }
        throw AssertionError("$selector kept going stale before the tap", stale)
    }

    /** What the screen shows, for a failure's message: each node's tag, text or description. */
    private fun onScreen(): String = runCatching {
        device.findObjects(By.pkg(device.currentPackageName)).mapNotNull { node ->
            listOfNotNull(node.resourceName, node.text, node.contentDescription).joinToString("/").takeIf { it.isNotEmpty() }
        }.distinct().joinToString(", ")
    }.getOrElse { "(unreadable: ${it.message})" }

    /**
     * The confirmation dialog's button labelled [label], not the screen's button of the same label; null while
     * there is none (or the screen changes under the search).
     */
    private fun confirmButton(label: String): UiObject2? = runCatching {
        device.findObjects(By.text(label)).firstOrNull { node ->
            node.resourceName != EngineDetailTestTags.UNPAIR && node.parent?.resourceName != EngineDetailTestTags.UNPAIR
        }
    }.getOrNull()

    private fun failOnVoiceError() {
        device.findObject(By.res(VoiceBarTestTags.ERROR))?.let { error ->
            val text = (listOf(error.text) + error.children.map { it.text }).filterNotNull().joinToString(" ")
            throw AssertionError("voice mode failed: $text")
        }
    }

    /** Hides the keyboard, if it is up (the terminal brought it), without the back that would leave the chat. */
    private fun hideKeyboard() {
        if ("mInputShown=true" in shell("dumpsys input_method")) {
            device.pressBack()
            pollUntil("the keyboard hidden") { "mInputShown=true" !in shell("dumpsys input_method") }
        }
    }

    /** What the screen shows, as UiAutomator sees it, to logcat (tag MinifiedSmokeTest): for a failure. */
    private fun logScreen() {
        val dump = ByteArrayOutputStream().also { runCatching { device.dumpWindowHierarchy(it) } }.toString()
        dump.chunked(LOG_CHUNK).forEach { Log.e(LOG_TAG, it) }
    }

    /** One of the installed app's strings, by name, in the device's language. */
    /**
     * The «⋯» menu's entry between the chat and the agent's terminal, read as the string [label]: the menu is a popup
     * of its own, where the window's test tags are not resource ids.
     */
    private fun toggleTerminal(label: String) {
        await(By.res(ChatTestTags.MORE)).click()
        await(By.text(string(label))).click()
    }

    private fun string(name: String): String {
        val id = appResources.getIdentifier(name, "string", APP)
        check(id != 0) { "the app has no string $name" }
        return appResources.getString(id)
    }

    // --- The platform's view ---------------------------------------------------------------------------

    /** The app's voice service is running in the foreground. */
    private fun voiceServiceInForeground(): Boolean = "isForeground=true" in shell("dumpsys activity services $APP/$VOICE_SERVICE")

    /** Some recording is active: on the emulator, only the app's. */
    private fun recording(): Boolean = context.getSystemService(AudioManager::class.java).activeRecordingConfigurations.isNotEmpty()

    /** One of the app's notifications (the voice service's) says [text]. */
    private fun voiceNotificationSays(text: String): Boolean =
        shell("dumpsys notification --noredact").lineSequence().any { "android.text=String ($text)" in it }

    private fun shell(command: String): String {
        val output = instrumentation.uiAutomation.executeShellCommand(command)
        return ParcelFileDescriptor.AutoCloseInputStream(output).use { it.readBytes().decodeToString() }
    }

    private fun pollUntil(what: String, timeoutMs: Long = TIMEOUT_MS, condition: () -> Boolean) = poll(what, timeoutMs, POLL_MS, condition)

    private companion object {
        /** How many times a tap is tried while its node goes stale. */
        const val STALE_RETRIES = 5

        const val APP = "ai.koecode.android.minified"
        // Manifest classes keep their names under R8.
        const val ACTIVITY = "ai.koecode.android.MainActivity"
        const val VOICE_SERVICE = "ai.koecode.android.voice.VoiceService"
        const val HEADS_UP = "heads_up_notifications_enabled"
        val PERMISSIONS = listOf(Manifest.permission.RECORD_AUDIO, Manifest.permission.POST_NOTIFICATIONS, Manifest.permission.CAMERA)

        /**
         * The row of «koecode» in the list: `session_<engine>/<session>`, its id the scenario's
         * (testing/fake-engine Scenario.KOECODE), not a menu's
         * `session_actions_…`.
         */
        val KOECODE_ROW: Pattern = Pattern.compile(
            Pattern.quote(SessionsTestTags.SESSION_PREFIX) + "(?!actions_)[^/]+/6f9619ff-8b86-d011-b42d-00c04fc964ff",
            Pattern.CASE_INSENSITIVE,
        )

        /** The card of the project «KoeCode» on the list's first level (Scenario.PROJECT_KOECODE). */
        val KOECODE_PROJECT: Pattern = Pattern.compile(
            Pattern.quote(SessionsTestTags.project("c56a4180-65aa-42ec-a945-5fd21dec0538")),
            Pattern.CASE_INSENSITIVE,
        )

        const val LOG_TAG = "MinifiedSmokeTest"
        const val LOG_CHUNK = 3_000
        const val TIMEOUT_MS = 30_000L
        const val VOICE_TIMEOUT_MS = 45_000L
        const val PROMPT_WAIT_MS = 2_000L
        const val POLL_MS = 250L
        const val VOICE_LISTEN_MS = 3_000L
        const val SCANNER_RUN_MS = 3_000L
    }
}
