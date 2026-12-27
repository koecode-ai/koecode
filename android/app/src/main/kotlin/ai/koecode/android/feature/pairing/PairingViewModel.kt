// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.android.feature.pairing

import ai.koecode.android.feature.connection.ConnectionErrorTexts
import ai.koecode.android.feature.connection.ErrorAction
import ai.koecode.android.feature.connection.ErrorText
import ai.koecode.connection.ConnectionError
import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.engine.PairingLink
import ai.koecode.connection.log
import ai.koecode.connection.tls.Spki
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import kotlin.coroutines.cancellation.CancellationException
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Where the pairing screen is. */
sealed interface PairingStep {
    /** The ways to pair: scan a QR, paste a link, or a host for the PIN (found on the LAN or typed). */
    data object Choose : PairingStep

    /** The camera is looking for a QR code. */
    data object Scanning : PairingStep

    /**
     * A link opened from outside the app (another app, a web page): who it would pair with, shown before
     * anything is sent, so that a link the user did not open never pairs the phone by itself.
     */
    data class ConfirmLink(val name: String?, val host: String, val fingerprint: String, val remote: Boolean = false) : PairingStep

    /** Pairing with the engine of a link ([name] from the link, when it has one). */
    data class Linking(val name: String?) : PairingStep

    /** Connecting to [host]:[port] for the PIN. */
    data class Connecting(val host: String, val port: Int) : PairingStep

    /**
     * Connected and waiting for the PIN.
     * [claiming] while the PIN is checked; [wrongPin] after an engine refused it (it allows another try).
     */
    data class EnterPin(
        val host: String,
        val port: Int,
        val hostName: String?,
        val claiming: Boolean = false,
        val wrongPin: Boolean = false,
    ) : PairingStep

    /** Done: the host is in the registry and its connection starts. */
    data class Paired(val name: String) : PairingStep

    /**
     * Refused before anything was sent: another engine is shown and showing several at once is Pro.
     * The engine that is shown can be paired again.
     */
    data object NeedsPro : PairingStep

    /** It failed: the localized text and its action. */
    data class Failed(val error: ErrorText) : PairingStep
}

/**
 * The pairing screen's state: a QR code, a pasted or opened link
 * (engines), or a PIN (engines on the LAN). Each failure becomes a localized
 * [ErrorText] whose action [act] carries out.
 */
class PairingViewModel(
    private val pairer: Pairer,
    private val io: CoroutineDispatcher = Dispatchers.IO,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
    /** Whether the engine of this SPKI hash would be shown once paired ([ai.koecode.connection.engine.EngineRegistry.admits]). */
    private val admits: (spkiSha256: ByteArray) -> Boolean = { true },
) : ViewModel() {

    private sealed interface Request {
        data class Link(val link: PairingLink) : Request
        data class Pin(val host: String, val port: Int) : Request
    }

    private val _step = MutableStateFlow<PairingStep>(PairingStep.Choose)
    val step: StateFlow<PairingStep> = _step.asStateFlow()

    private var job: Job? = null
    private var pin: PinSession? = null
    private var last: Request? = null

    private var openedLink: String? = null

    /** The link of [PairingStep.ConfirmLink], waiting for the user's yes. */
    private var linkToConfirm: PairingLink? = null

    /**
     * The `koecode://pair?…` link that opened the screen (from another app, or `am start -d`), once per
     * link (not again after a rotation): who it pairs with is shown first ([PairingStep.ConfirmLink]), and
     * it pairs only on [confirmLink].
     */
    fun openLink(link: String?) {
        if (link == null || link == openedLink) return
        openedLink = link
        previewLink(link)
    }

    fun previewLink(link: String) {
        val parsed = parseLink(link) ?: return
        reset()
        linkToConfirm = parsed
        _step.value = PairingStep.ConfirmLink(parsed.name, parsed.hosts.firstOrNull().orEmpty(), Spki.shortFingerprint(parsed.spkiSha256), parsed.tailcat != null)
    }

    /** The user said yes to the link of [PairingStep.ConfirmLink]. */
    fun confirmLink() {
        val link = linkToConfirm ?: return
        linkToConfirm = null
        run(Request.Link(link))
    }

    /** A link from a QR code the user scanned, or one they pasted. */
    fun pairWithLink(text: String) {
        val parsed = parseLink(text) ?: return
        run(Request.Link(parsed))
    }

    /** [text] as a pairing link, or null after showing why it is not one. */
    private fun parseLink(text: String): PairingLink? = try {
        PairingLink.parse(text)
    } catch (e: IllegalArgumentException) {
        // Never the message: it may repeat the link, and with it its token.
        logger.log("pairing_link_invalid", "error" to e::class.simpleName)
        fail(e, viaLink = true)
        null
    }

    fun showPaired(name: String) {
        _step.value = PairingStep.Paired(name)
    }

    fun startScanning() {
        reset()
        _step.value = PairingStep.Scanning
    }

    /** Connects to [host]:[port] for the PIN (a host found on the LAN, or typed). */
    fun connectForPin(host: String, port: Int) {
        if (host.isBlank() || port !in PORTS) return
        run(Request.Pin(host.trim(), port))
    }

    /** Claims with [pin] on the open PIN pairing. */
    fun claim(pin: String) {
        val session = this.pin ?: return
        val current = _step.value as? PairingStep.EnterPin ?: return
        if (current.claiming) return
        _step.value = current.copy(claiming = true, wrongPin = false)
        job = viewModelScope.launch {
            val engine = attempt(
                "pairing_claim_failed",
                onFailure = { e ->
                    if (e is ConnectionError.InvalidCredentials) {
                        // The engine allows another try on the same pairing.
                        _step.value = current.copy(claiming = false, wrongPin = true)
                    } else {
                        closePin()
                        fail(e, viaLink = false)
                    }
                },
            ) { session.claim(pin) } ?: return@launch
            this@PairingViewModel.pin = null
            _step.value = PairingStep.Paired(engine.name)
        }
    }

    /** The button next to a failure. */
    fun act(action: ErrorAction) {
        when (action) {
            ErrorAction.Retry -> last?.let(::run) ?: reset()
            ErrorAction.ScanAgain, ErrorAction.UseQr -> startScanning()
            ErrorAction.StartOver, ErrorAction.Dismiss -> reset()
        }
    }

    /** Abandons what is under way and goes back to the ways to pair. */
    fun reset() {
        job?.cancel()
        job = null
        linkToConfirm = null
        closePin()
        _step.value = PairingStep.Choose
    }

    override fun onCleared() {
        job?.cancel()
        closePin()
    }

    private fun run(request: Request) {
        job?.cancel()
        closePin()
        last = request
        job = viewModelScope.launch {
            when (request) {
                is Request.Link -> {
                    if (!admits(request.link.spkiSha256)) {
                        _step.value = PairingStep.NeedsPro
                        return@launch
                    }
                    _step.value = PairingStep.Linking(request.link.name)
                    val engine = attempt(
                        "pairing_link_failed",
                        onFailure = { e -> fail(e, viaLink = true) },
                    ) { pairer.pair(request.link) } ?: return@launch
                    _step.value = PairingStep.Paired(engine.name)
                }
                is Request.Pin -> {
                    _step.value = PairingStep.Connecting(request.host, request.port)
                    var opened: PinSession? = null
                    val session = attempt(
                        "pairing_pin_failed",
                        onFailure = { e -> fail(e, viaLink = false) },
                        // Abandoned while connecting: a pairing that opened anyway is closed.
                        onCancelled = { opened?.takeIf { it !== pin }?.let(::closeLater) },
                    ) { pairer.startPin(request.host, request.port).also { opened = it } } ?: return@launch
                    // Which engine it is comes with the handshake: refused here, before the PIN is sent.
                    if (!admits(session.spkiSha256)) {
                        closeLater(session)
                        _step.value = PairingStep.NeedsPro
                        return@launch
                    }
                    pin = session
                    _step.value = PairingStep.EnterPin(
                        host = session.host,
                        port = session.port,
                        hostName = session.hostName,
                    )
                }
            }
        }
    }

    /**
     * Runs [block] on [io]: its result, or null once a failure was logged as [event] and handed to
     * [onFailure]. A cancellation (the user went back) is no failure: [onCancelled] runs and it propagates.
     */
    private suspend fun <T : Any> attempt(
        event: String,
        onFailure: (Exception) -> Unit,
        onCancelled: () -> Unit = {},
        block: suspend () -> T,
    ): T? = try {
        withContext(io) { block() }
    } catch (e: CancellationException) {
        onCancelled()
        throw e
    } catch (e: Exception) {
        logger.log(event, "error" to e::class.simpleName, "message" to e.message)
        onFailure(e)
        null
    }

    private fun fail(error: Throwable, viaLink: Boolean) {
        _step.value = PairingStep.Failed(ConnectionErrorTexts.pairing(error, viaLink))
    }

    private fun closePin() {
        val session = pin ?: return
        pin = null
        closeLater(session)
    }

    // Closing sends a WebSocket close: off the main thread, and also after the view model is cleared.
    private fun closeLater(session: PinSession) {
        CoroutineScope(io).launch { runCatching { session.close() } }
    }

    companion object {
        /** The ports a host can listen on (the port field and [connectForPin] accept only these). */
        val PORTS = 1..65535
    }
}
