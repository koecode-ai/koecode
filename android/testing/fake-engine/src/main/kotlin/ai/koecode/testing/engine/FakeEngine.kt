// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

package ai.koecode.testing.engine

import ai.koecode.connection.ConnectionLogger
import ai.koecode.connection.covers
import ai.koecode.connection.log
import ai.koecode.connection.pairing.PinExchange
import ai.koecode.testing.fixtures.MtlsWebSocketServer
import ai.koecode.testing.fixtures.clientCertificate
import ai.koecode.connection.tls.Spki
import ai.koecode.connection.tls.toHex
import ai.koecode.connection.toFields
import ai.koecode.connection.transport.TransportConfig
import ai.koecode.koewire.AuthStatus
import ai.koecode.koewire.AuthStatusReason
import ai.koecode.koewire.Capability
import ai.koecode.koewire.ChatUpsert
import ai.koecode.koewire.ChatWatch
import ai.koecode.koewire.ChatWatchParams
import ai.koecode.koewire.ChatWatchResult
import ai.koecode.koewire.ClientInfo
import ai.koecode.koewire.Close
import ai.koecode.koewire.CloseCode
import ai.koecode.koewire.EngineInfo
import ai.koecode.koewire.EngineInfoResult
import ai.koecode.koewire.EngineKind
import ai.koecode.koewire.EnginePingResult
import ai.koecode.koewire.Frame
import ai.koecode.koewire.Hello
import ai.koecode.koewire.KoeProtocol
import ai.koecode.koewire.KoeValue
import ai.koecode.koewire.KoeValueConvertible
import ai.koecode.koewire.KoeWireException
import ai.koecode.koewire.Message
import ai.koecode.koewire.PairingClaimParams
import ai.koecode.koewire.PairingClaimResult
import ai.koecode.koewire.PairingPinConfirmParams
import ai.koecode.koewire.PairingPinConfirmResult
import ai.koecode.koewire.PairingPinExchangeParams
import ai.koecode.koewire.PairingPinExchangeResult
import ai.koecode.koewire.Resync
import ai.koecode.koewire.ResyncComplete
import ai.koecode.koewire.Rpc
import ai.koecode.koewire.RpcError
import ai.koecode.koewire.RpcErrorCode
import ai.koecode.koewire.RpcMethod
import ai.koecode.koewire.RpcMethods
import ai.koecode.koewire.RpcResult
import ai.koecode.koewire.SessionListResult
import ai.koecode.koewire.SessionSendParams
import ai.koecode.koewire.SessionSendResult
import ai.koecode.koewire.Text
import ai.koecode.koewire.VoiceHandoff
import ai.koecode.koewire.VoiceHandoffHandoff
import ai.koecode.koewire.Welcome
import ai.koecode.koewire.params
import ai.koecode.testing.terminal.FakeAgentTerminals
import ai.koecode.testing.terminal.FakeTerminal
import ai.koecode.testing.terminal.TerminalViewer
import java.io.Closeable
import java.io.IOException
import java.net.InetAddress
import java.net.URLEncoder
import java.security.SecureRandom
import java.security.cert.X509Certificate
import java.util.UUID
import java.util.concurrent.CompletableFuture
import java.util.concurrent.ConcurrentHashMap
import java.util.concurrent.CopyOnWriteArrayList
import java.util.concurrent.TimeUnit
import java.util.concurrent.TimeoutException
import java.util.concurrent.atomic.AtomicLong
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import mockwebserver3.RecordedRequest
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import okhttp3.internal.ws.RealWebSocket
import okhttp3.tls.HeldCertificate
import okio.ByteString
import okio.ByteString.Companion.toByteString

/**
 * A fake KoeWire engine (protocol/schema/koewire/README.md «Connection»), for the JVM tests of the KoeWire
 * connection and, through [main], for the emulator. It speaks KoeWire with koewire over a mutual TLS
 * WebSocket ([MtlsWebSocketServer]: client certificate required, self-signed server certificate):
 *
 * - every connection starts with `auth_status` ([protocolVersion]),
 *   authenticated when the client certificate's SPKI belongs to a paired device ([devices]), else
 *   `pairing_required`;
 * - `hello` gets `welcome` (with the engine's `last_seq`), or `close protocol_incompatible` for a
 *   client of an older protocol, or the `close` set in [closeOnHello];
 * - `rpc` calls get their `rpc_result`: while a window is open ([openPairing]), `pairing.claim` by
 *   token, and by PIN `pairing.pin_exchange` → `pairing.pin_confirm`, the engine's side (B) of the CPace
 *   exchange ([PinExchange.Responder]) bound to the certificates of that connection's TLS; the default
 *   methods below, those set with [onRpc]; `unknown_method` otherwise;
 * - events ([emit]) carry a `seq` and go to every authenticated connection; the last
 *   [eventBufferSize] are kept for `resync`, which replays them or answers `gap` when the client's
 *   `seq` is older than the buffer;
 * - the engine can drop connections without a word
 *   ([dropConnections]), call the client ([callClient], device RPC) and replay the contract
 *   fixtures of `protocol/schema/koewire/fixtures` ([replayFixtures]);
 * - what a client sends besides `hello`, `rpc`, `rpc_result` and `resync` (`terminal.in`…) goes to the
 *   listeners set with [onMessage]; a `voice.handoff` is also relayed to the other clients, as the engine
 *   does ([requestVoice] plays another device that wants voice).
 *
 * `chat.upsert` events only go to the connections that watch their session (protocol/schema/koewire/README.md «Which
 * chats arrive»: all of them until `chat.watch` narrows the set), live and in `resync`.
 *
 * Default methods: `engine.ping`, `engine.info`, `chat.watch` (recorded per connection),
 * `session.send` (idempotent by `message_id`, every delivery recorded in [sessionSends]) and
 * `session.list` (empty). [EngineScenario] replaces them with a scenario's state and actions.
 *
 * Thread safety: the server's threads call in; the state is guarded by one lock, and frames are
 * queued on OkHttp's sockets under it so that their order on the wire is the order of [emit].
 */
class FakeEngine(
    val engine: EngineInfo = defaultEngineInfo(),
    val certificate: HeldCertificate = MtlsWebSocketServer.newServerCertificate("KoeCode-${engine.engineName}"),
    val devices: DeviceStore = InMemoryDeviceStore(),
    /** `auth_status.protocol_version`: 4, or lower to play an older host (the protocol choice tests). */
    val protocolVersion: Long = KoeProtocol.VERSION.toLong(),
    /** `welcome.capabilities`, of the connections from now on. */
    @Volatile var capabilities: List<Capability> = emptyList(),
    /** How many events are kept for `resync`; an older `last_seq` is a gap. */
    val eventBufferSize: Int = 1_000,
    /** Wrong claims and PIN exchanges allowed while a window is open; then `rate_limited`. */
    val maxPairingAttempts: Int = 5,
    /**
     * A lying engine: `auth_status` and `welcome` say `authenticated` to every client, paired or not (what a fake engine
     * on the LAN could say to be kept without a PIN). What it serves still follows the real pairing.
     */
    val claimsEveryoneAuthenticated: Boolean = false,
    private val logger: ConnectionLogger = ConnectionLogger.NONE,
) : Closeable {
    /** What the engine says to a call: a result, an error, or nothing at all (the call times out). */
    sealed interface RpcAnswer {
        /** The result; [then] runs once it is on the wire (what the engine sends after the answer, in order). */
        class Result(val value: Map<String, KoeValue>, val then: (() -> Unit)? = null) : RpcAnswer {
            constructor(result: KoeValueConvertible, then: (() -> Unit)? = null) : this(result.toFields(), then)
        }

        class Error(val code: RpcErrorCode, val message: String, val retryAfterMs: Long? = null, val detail: Text? = null) : RpcAnswer

        data object NoAnswer : RpcAnswer
    }

    /** Answers the calls of one method. */
    fun interface RpcHandler {
        fun answer(connection: Connection, rpc: Rpc): RpcAnswer
    }

    /** A pairing window: the PIN to type and the one-time token of the QR link. */
    data class PairingWindow(val pin: String, val token: String)

    private val lock = Any()
    private val server = MtlsWebSocketServer(certificate) { request -> newConnection(request) }
    private val handlers = ConcurrentHashMap<String, RpcHandler>()
    private val messageListeners = CopyOnWriteArrayList<(Connection, Message) -> Unit>()
    private val connectionIds = AtomicLong()
    private val callIds = AtomicLong()
    private val random = SecureRandom()

    /** Its `terminal.*`, routed by slot to the backend that serves it ([FakeTerminals.serve]). */
    val terminals: FakeTerminals = FakeTerminals(this)

    /**
     * The agents' terminals of its sessions (`slot: agent`): none until someone follows the sessions
     * ([EngineScenario] does), so an engine without sessions answers `not_found`.
     */
    val agentTerminals: FakeAgentTerminals = FakeAgentTerminals().also { agents ->
        terminals.serve(FakeAgentTerminals.SLOT, agents.lock) { _, sessionId ->
            agents.find(sessionId) ?: throw FakeRpcError(RpcErrorCode.NotFound, "session $sessionId has no agent terminal")
        }
    }

    /** The [requestVoice] calls waiting for a client's `response`. */
    private val voiceRequests = CopyOnWriteArrayList<CompletableFuture<Unit>>()

    private var seq: Long = 0
    private val buffer = ArrayDeque<Frame>()
    private var window: PairingWindow? = null
    private var failedAttempts = 0
    private val sentItems = HashMap<String, String>()

    /** Every connection the engine accepted, open or not, oldest first. */
    val connections: MutableList<Connection> = CopyOnWriteArrayList()

    /** Every `session.send` received, in order, resends included. */
    val sessionSends: MutableList<SessionSendParams> = CopyOnWriteArrayList()

    /** When set, the answer to every `hello`: the connection is closed with it. */
    @Volatile var closeOnHello: Close? = null

    /**
     * When set, `pairing.claim` and `pairing.pin_confirm` return this certificate instead of the engine's
     * own (a host whose claimed identity is not the one of the handshake).
     */
    @Volatile var claimCertificate: X509Certificate? = null

    /**
     * When true, a successful claim leaves the window open (same PIN and token) instead of closing it:
     * the emulator's instrumented test pairs again on every run against one engine (`--keep-window-open`).
     * A real engine closes it.
     */
    @Volatile var keepWindowOpen: Boolean = false

    /** When false, new connections are dropped as soon as they open: an engine out of reach. */
    @Volatile var reachable: Boolean = true

    val port: Int get() = server.port

    /** The SHA-256 of the engine's SPKI: the `fp` of its pairing links, the pin of its devices. */
    val spkiSha256: ByteArray get() = Spki.sha256(certificate.certificate)

    /** The engine's current `seq` (0 before any event). */
    val lastSeq: Long get() = synchronized(lock) { seq }

    /** The pairing window, if one is open. */
    val pairingWindow: PairingWindow? get() = synchronized(lock) { window }

    init {
        handlers[RpcMethods.EnginePing.name] = RpcHandler { _, _ -> RpcAnswer.Result(EnginePingResult(ts = System.currentTimeMillis())) }
        handlers[RpcMethods.EngineInfo.name] = RpcHandler { _, _ -> RpcAnswer.Result(EngineInfoResult(engine = engine, capabilities = capabilities)) }
        handlers[RpcMethods.ChatWatch.name] = RpcHandler { connection, rpc ->
            connection.watch = rpc.params(RpcMethods.ChatWatch)
            RpcAnswer.Result(ChatWatchResult())
        }
        handlers[RpcMethods.SessionSend.name] = RpcHandler { _, rpc -> RpcAnswer.Result(SessionSendResult(itemId = itemFor(rpc.params(RpcMethods.SessionSend)))) }
        handlers[RpcMethods.SessionList.name] = RpcHandler { _, _ -> RpcAnswer.Result(SessionListResult(sessions = emptyList())) }
    }

    fun start(port: Int = 0, address: InetAddress = InetAddress.getLoopbackAddress()): FakeEngine {
        server.start(port, address)
        logger.log("listening", "address" to address.hostAddress, "port" to this.port, "spki_sha256" to spkiSha256.toHex(), "engine_id" to engine.engineId)
        return this
    }

    /** Stops listening; the open connections are dropped. */
    override fun close() {
        dropConnections()
        server.close()
    }

    // --- Behaviour ------------------------------------------------------------------------------------

    /**
     * Answers [method] with [block], which gets the params and returns the result or throws
     * [FakeRpcError] (replacing the default handler, if any).
     */
    fun <P : KoeValueConvertible, R : KoeValueConvertible> handle(method: RpcMethod<P, R>, block: (P) -> R) =
        onRpc(method.name) { _, rpc -> RpcAnswer.Result(block(rpc.params(method))) }

    /** Answers [method] with [handler] (replacing the default one, if any). */
    fun onRpc(method: String, handler: RpcHandler) {
        handlers[method] = handler
    }

    /** Hears every other message a client sends (`terminal.in`…), on the connection's thread. */
    fun onMessage(listener: (Connection, Message) -> Unit) {
        messageListeners += listener
    }

    /** Never answers [method]: its calls time out on the client. */
    fun holdAnswers(method: String) = onRpc(method) { _, _ -> RpcAnswer.NoAnswer }

    /** Opens a pairing window: a PIN and a one-time token. Any previous window is replaced. */
    fun openPairing(pin: String = newPin(), token: String = newToken()): PairingWindow = synchronized(lock) {
        PairingWindow(pin, token).also {
            window = it
            failedAttempts = 0
            logger.log("pairing_open", "pin" to pin)
        }
    }

    /**
     * The QR link of the open window: `koecode://pair?h=<host>&p=<port>&fp=<SPKI
     * SHA-256, hex>&t=<token>&n=<name>`.
     */
    fun pairingLink(host: String): String {
        val open = pairingWindow ?: error("No pairing window open")
        fun enc(s: String) = URLEncoder.encode(s, Charsets.UTF_8)
        return "koecode://pair?h=${enc(host)}&p=$port&fp=${spkiSha256.toHex()}&t=${enc(open.token)}&n=${enc(engine.engineName)}"
    }

    /** Forgets a device: its open connections get `close revoked`. */
    fun revoke(deviceId: String) {
        devices.remove(deviceId)
        connections.filter { it.device?.deviceId == deviceId && it.isOpen }.forEach { it.close(CloseCode.Revoked, "device revoked") }
    }

    // --- Events ---------------------------------------------------------------------------------------

    /** Sends an event, with the next `seq`, to every authenticated connection; returns its `seq`. */
    fun emit(message: Message): Long = synchronized(lock) {
        seq++
        val frame = Frame(message, seq)
        buffer.addLast(frame)
        while (buffer.size > eventBufferSize) buffer.removeFirst()
        for (connection in live()) if (connection.receives(message)) connection.send(frame)
        seq
    }

    /** Sends a stream frame (no `seq`, never replayed) to every authenticated connection. */
    fun stream(message: Message) = synchronized(lock) {
        val frame = Frame(message)
        for (connection in live()) connection.send(frame)
    }

    /**
     * Replays the contract fixtures of `protocol/schema/koewire/fixtures` ([ContractFixtures]) to the connected clients,
     * in name order: the events with a new `seq` each ([emit]), the stream frames the engine sends as
     * they are. Connection frames (`auth_status`, `welcome`, `close`, `rpc_result`…) are skipped.
     */
    fun replayFixtures(fixtures: List<ContractFixtures.Fixture> = ContractFixtures.load()): ContractFixtures.Replay {
        val events = mutableListOf<String>()
        val streams = mutableListOf<String>()
        for (fixture in fixtures) {
            when (ContractFixtures.kindOf(fixture.frame)) {
                ContractFixtures.Kind.Event -> {
                    emit(fixture.frame.message)
                    events += fixture.name
                }
                ContractFixtures.Kind.Stream -> {
                    stream(fixture.frame.message)
                    streams += fixture.name
                }
                ContractFixtures.Kind.Other -> Unit
            }
        }
        logger.log("fixtures_replayed", "events" to events.size, "streams" to streams.size)
        return ContractFixtures.Replay(events, streams)
    }

    private fun live(): List<Connection> = connections.filter { it.isOpen && it.welcomed && it.authenticated }

    // --- Connections ----------------------------------------------------------------------------------

    /** Drops every open connection without a word (a host that vanished, a network that went away). */
    fun dropConnections() = connections.filter { it.isOpen }.forEach { it.drop() }

    /** Calls the client of [connection] (device RPC) and waits for its `rpc_result`; null when none comes in [timeoutMs]. */
    suspend fun callClient(connection: Connection, method: String, params: Map<String, KoeValue>? = null, timeoutMs: Long = 5_000): RpcResult? {
        val id = "e${callIds.incrementAndGet()}"
        val answer = CompletableDeferred<RpcResult>()
        connection.calls[id] = answer
        connection.send(Frame(Rpc(id = id, method = method, params = params)))
        return try {
            withTimeoutOrNull(timeoutMs) { answer.await() }
        } finally {
            connection.calls.remove(id)
        }
    }

    /**
     * Calls the app's device (device RPC) with [method] and [params], as the engine does when an agent
     * uses one of its MCP tools: an `rpc` to its newest client that announced `device_rpc`. Blocks until
     * the answer: `{result: {…}}` or `{error: {code, message}}`. Null when no client can take it or none
     * answers in [timeoutMs].
     */
    fun callDevice(method: String, params: Map<String, KoeValue>, timeoutMs: Long = DEVICE_CALL_TIMEOUT_MS): KoeValue? {
        val connection = connections.lastOrNull { it.isOpen && it.authenticated && it.announced(Capability.DeviceRpc) } ?: return null
        val result = runBlocking { callClient(connection, method, params, timeoutMs) } ?: return null
        val error = result.error
        return if (error != null) {
            KoeValue.obj("error" to KoeValue.obj("code" to error.code.rawValue, "message" to error.message))
        } else {
            KoeValue.Obj(mapOf("result" to KoeValue.Obj(result.result.orEmpty())))
        }
    }

    /**
     * Another device of the engine wants voice mode: `voice.handoff {handoff: request}` to every
     * authenticated client. Blocks until one answers `response`; false when none does in [timeoutMs]. A
     * client's own handoff frames are relayed to the other clients, as the engine does.
     */
    fun requestVoice(timeoutMs: Long = VOICE_RESPONSE_TIMEOUT_MS): Boolean {
        val answered = CompletableFuture<Unit>()
        voiceRequests += answered
        return try {
            logger.log("voice_request")
            stream(VoiceHandoff(handoff = VoiceHandoffHandoff.Request))
            answered.get(timeoutMs, TimeUnit.MILLISECONDS)
            true
        } catch (e: TimeoutException) {
            false
        } finally {
            voiceRequests -= answered
        }
    }

    /** Every prompt the clients sent (`session.send`), oldest first, resends included. */
    fun prompts(): List<ReceivedPrompt> =
        sessionSends.map { ReceivedPrompt(it.sessionId, it.text, voice = it.voice != null, language = it.voice?.language) }

    /**
     * Another device of the engine subscribes to the agent terminal of the session [sessionId] and drives
     * it: the app's subscription is told `terminal.driver` with someone else's id. False when that session
     * has no agent terminal.
     */
    fun driveAgentTerminal(sessionId: String): Boolean = agentTerminals.driveFromOtherDevice(sessionId)

    /**
     * The agent terminal of the session [sessionId] as the engine sees it (its subscribers, its driver,
     * what was typed into it and its screen); null when that session has none.
     */
    fun agentTerminal(sessionId: String): FakeTerminal.Snapshot? = agentTerminals.snapshot(sessionId)

    /**
     * The agent of the session [sessionId] prints [text] into its terminal (raw, escapes included): every
     * subscriber gets it. False when that session has no agent terminal.
     */
    fun printAgentTerminal(sessionId: String, text: String): Boolean = agentTerminals.print(sessionId, text)

    /** The safety net of the handoff: `voice.handoff {active: true}` to every authenticated client. */
    fun announceVoiceActive() {
        logger.log("voice_active")
        stream(VoiceHandoff(active = true))
    }

    /**
     * A client's `voice.handoff`: relayed to every other authenticated connection (it is never replayed);
     * a `response` also answers the [requestVoice] waiting.
     */
    private fun onVoiceHandoff(from: Connection, handoff: VoiceHandoff) {
        synchronized(lock) {
            val frame = Frame(handoff)
            for (connection in live()) if (connection !== from) connection.send(frame)
        }
        if (handoff.handoff == VoiceHandoffHandoff.Response) voiceRequests.forEach { it.complete(Unit) }
    }

    /** One client connection, as the engine sees it. */
    inner class Connection internal constructor(
        /** The engine's id for it (`welcome.client_id`). */
        override val clientId: String,
        /** The certificate the client presented in the TLS handshake. */
        val clientCertificate: X509Certificate?,
    ) : TerminalViewer {
        @Volatile internal var socket: WebSocket? = null

        /** The paired device behind it, if any (set by a successful `pairing.claim` too). */
        @Volatile var device: PairedDevice? = null
            internal set

        @Volatile var hello: Hello? = null
            private set

        /** The device it says it is, in its `hello` (`open_on` where it opens a terminal). */
        override val terminalDevice: ClientInfo? get() = hello?.client

        /** Its device for terminals (`welcome.terminal_device`): the paired device, else this connection. */
        override val terminalDeviceId: String? get() = device?.deviceId ?: clientId

        @Volatile var welcomed: Boolean = false
            private set

        @Volatile override var isOpen: Boolean = true
            private set

        /** What this connection watches: the `watch` of its hello or resync, then its last `chat.watch`. */
        @Volatile var watch: ChatWatchParams? = null

        /** Whether this connection gets [message]: a `chat.upsert` only for a session it watches. */
        fun receives(message: Message): Boolean {
            // An addition's events only go to the clients that announced it (protocol/schema/koewire/README.md `x-capability`).
            val capability = message.messageType.info?.capability
            if (capability != null && !announced(capability)) return false
            return message !is ChatUpsert || watch.covers(message.item.sessionId)
        }

        /** Every frame the client sent, in order. */
        val received: MutableList<Frame> = CopyOnWriteArrayList()

        /** The `resync` this connection asked for, and what it got. */
        @Volatile var resync: ResyncComplete? = null
            private set

        internal val calls = ConcurrentHashMap<String, CompletableDeferred<RpcResult>>()
        private var welcomeSeq: Long = 0

        /** The PIN exchange started on this connection and not yet confirmed (guarded by the engine's lock). */
        internal var pinAttempt: PinAttempt? = null

        val authenticated: Boolean get() = device != null && welcomeAuthenticated
        @Volatile private var welcomeAuthenticated: Boolean = false

        internal fun send(frame: Frame) {
            socket?.send(frame.encode().toByteString())
        }

        /** Sends a stream frame (no `seq`) to this connection only: a terminal's output to its subscribers. */
        override fun stream(message: Message) {
            if (isOpen) send(Frame(message))
        }

        /** Whether the client announced [capability] in its `hello`. */
        fun announced(capability: Capability): Boolean = capability in hello?.capabilities.orEmpty()

        /** Sends `close {code, message}` and closes the WebSocket. */
        fun close(code: CloseCode, message: String) {
            logger.log("close", "client_id" to clientId, "code" to code.rawValue)
            send(Frame(Close(code = code, message = message)))
            socket?.close(1000, code.rawValue)
            ended()
        }

        /** Drops the TCP connection without a close. */
        fun drop() {
            logger.log("drop", "client_id" to clientId)
            ended()
            socket?.cut("dropped by the fake engine")
        }

        internal fun ended() {
            if (!isOpen) return
            isOpen = false
            // A pending exchange dies with its connection: a failed attempt (already counted).
            synchronized(lock) { pinAttempt = null }
            for (call in calls.values) call.cancel()
        }

        internal fun opened(webSocket: WebSocket) {
            socket = webSocket
            if (!reachable) {
                logger.log("unreachable_drop", "client_id" to clientId)
                return drop()
            }
            device = clientCertificate?.let { devices.find(Spki.sha256(it).toHex()) }
            val said = device != null || claimsEveryoneAuthenticated
            val status = AuthStatus(
                authenticated = said,
                reason = if (said) null else AuthStatusReason.PairingRequired,
                protocolVersion = protocolVersion,
                minProtocolVersion = KoeProtocol.MIN_VERSION.toLong(),
                appVersion = engine.engineVersion,
                // The machine's name, not the engine's, as a real engine.
                hostname = "${engine.engineName}-machine.local",
                engine = engine,
            )
            logger.log("connection", "client_id" to clientId, "authenticated" to status.authenticated, "device_id" to device?.deviceId)
            send(Frame(status))
        }

        internal fun receive(bytes: ByteArray) {
            val frame = try {
                Frame.decode(bytes)
            } catch (e: KoeWireException) {
                logger.log("unreadable", "client_id" to clientId, "error" to e.message)
                return
            }
            received += frame
            when (val message = frame.message) {
                is Hello -> onHello(message)
                is Rpc -> onRpc(message)
                is RpcResult -> calls.remove(message.id)?.complete(message)
                is Resync -> onResync(message)
                else -> {
                    logger.log("received", "client_id" to clientId, "type" to frame.type)
                    if (authenticated) {
                        if (message is VoiceHandoff) onVoiceHandoff(this, message)
                        messageListeners.forEach { it(this, message) }
                    }
                }
            }
        }

        private fun watch(chats: ChatWatch?) {
            if (chats != null) watch = ChatWatchParams(sessionIds = chats.sessionIds, all = chats.all)
        }

        private fun onHello(hello: Hello) {
            this.hello = hello
            this.watch(hello.watch)
            logger.log("hello", "client_id" to clientId, "kind" to hello.client.kind.rawValue, "protocol_version" to hello.protocolVersion)
            closeOnHello?.let { return close(it.code, it.message) }
            if (hello.protocolVersion < KoeProtocol.MIN_VERSION) return close(CloseCode.ProtocolIncompatible, "this engine speaks protocol ${KoeProtocol.VERSION} (client: ${hello.protocolVersion})")
            synchronized(lock) {
                welcomeSeq = seq
                welcomeAuthenticated = device != null
                send(
                    Frame(
                        Welcome(
                            protocolVersion = KoeProtocol.VERSION.toLong(),
                            authenticated = welcomeAuthenticated || claimsEveryoneAuthenticated,
                            engine = engine,
                            clientId = clientId,
                            deviceId = device?.deviceId,
                            terminalDevice = terminalDeviceId.takeIf { (welcomeAuthenticated || claimsEveryoneAuthenticated) },
                            capabilities = capabilities,
                            maxFrameBytes = TransportConfig.MAX_FRAME_BYTES.toLong(),
                            lastSeq = seq,
                        ),
                    ),
                )
                welcomed = true
            }
        }

        private fun onRpc(rpc: Rpc) {
            val asOfSeq = lastSeq
            val answer = try {
                when {
                    rpc.method == RpcMethods.PairingClaim.name -> claim(this, rpc.params(RpcMethods.PairingClaim))
                    rpc.method == RpcMethods.PairingPinExchange.name -> pinExchange(this, rpc.params(RpcMethods.PairingPinExchange))
                    rpc.method == RpcMethods.PairingPinConfirm.name -> pinConfirm(this, rpc.params(RpcMethods.PairingPinConfirm))
                    !authenticated -> RpcAnswer.Error(RpcErrorCode.Unauthorized, "pair first")
                    else -> handlers[rpc.method]?.answer(this, rpc) ?: RpcAnswer.Error(RpcErrorCode.UnknownMethod, "unknown method ${rpc.method}")
                }
            } catch (e: KoeWireException) {
                RpcAnswer.Error(RpcErrorCode.InvalidParams, e.message ?: "invalid params")
            } catch (e: FakeRpcError) {
                RpcAnswer.Error(e.code, e.message ?: e.code.rawValue, detail = e.detail)
            }
            logger.log("rpc", "client_id" to clientId, "method" to rpc.method, "answer" to answer::class.simpleName)
            when (answer) {
                is RpcAnswer.Result -> {
                    send(Frame(RpcResult(id = rpc.id, asOfSeq = asOfSeq, result = answer.value)))
                    answer.then?.invoke()
                }
                is RpcAnswer.Error -> send(Frame(RpcResult(id = rpc.id, error = RpcError(code = answer.code, message = answer.message, retryAfterMs = answer.retryAfterMs, detail = answer.detail))))
                RpcAnswer.NoAnswer -> Unit
            }
        }

        /** Replays the events this connection missed: those after the client's `last_seq` up to its `welcome`. */
        private fun onResync(resync: Resync) = synchronized(lock) {
            watch(resync.watch)
            val oldest = buffer.firstOrNull()?.seq ?: (seq + 1)
            val missed = resync.lastSeq < welcomeSeq
            val done = if (resync.lastSeq > seq || (missed && resync.lastSeq + 1 < oldest)) {
                ResyncComplete(lastSeq = seq, replayed = 0, gap = true)
            } else {
                val replay = buffer.filter { it.seq!! > resync.lastSeq && it.seq!! <= welcomeSeq }
                replay.filter { receives(it.message) }.forEach(::send)
                ResyncComplete(lastSeq = seq, replayed = replay.size.toLong(), gap = false)
            }
            logger.log("resync", "client_id" to clientId, "from" to resync.lastSeq, "replayed" to done.replayed, "gap" to done.gap)
            this.resync = done
            send(Frame(done))
        }
    }

    private fun newConnection(request: RecordedRequest): WebSocketListener {
        val connection = Connection("c${connectionIds.incrementAndGet()}", request.clientCertificate)
        connections += connection
        return object : WebSocketListener() {
            override fun onOpen(webSocket: WebSocket, response: Response) = connection.opened(webSocket)
            override fun onMessage(webSocket: WebSocket, bytes: ByteString) = connection.receive(bytes.toByteArray())
            override fun onMessage(webSocket: WebSocket, text: String) = connection.receive(text.encodeToByteArray())
            override fun onClosing(webSocket: WebSocket, code: Int, reason: String) {
                webSocket.close(1000, null)
                connection.ended()
            }
            override fun onClosed(webSocket: WebSocket, code: Int, reason: String) = connection.ended()
            override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) = connection.ended()
        }
    }

    // --- Pairing --------------------------------------------------------------------------------------

    /** A PIN exchange in progress on one connection: the engine's party, the window it belongs to, the device's name. */
    internal class PinAttempt(val responder: PinExchange.Responder, val window: PairingWindow, val deviceName: String)

    /** `pairing.claim`: by token only (the PIN goes by [pinExchange] and [pinConfirm]). */
    private fun claim(connection: Connection, params: PairingClaimParams): RpcAnswer = synchronized(lock) {
        val open = window ?: return RpcAnswer.Error(RpcErrorCode.PairingClosed, "no pairing window open")
        if (failedAttempts >= maxPairingAttempts) return RpcAnswer.Error(RpcErrorCode.RateLimited, "too many attempts", retryAfterMs = 30_000)
        if (params.token != open.token) {
            failedAttempts++
            logger.log("pairing_failed", "client_id" to connection.clientId, "attempts" to failedAttempts)
            return RpcAnswer.Error(RpcErrorCode.InvalidCredentials, "invalid token")
        }
        val clientCertificate = connection.clientCertificate
            ?: return RpcAnswer.Error(RpcErrorCode.Unauthorized, "no client certificate")
        val device = pair(connection, clientCertificate, params.deviceName)
        RpcAnswer.Result(
            PairingClaimResult(deviceId = device.deviceId, engineCertificate = claimedCertificate(), engine = engine),
        )
    }

    /**
     * `pairing.pin_exchange`: the engine's share for the client's, bound to the certificates of this
     * connection's TLS (the engine's own and the client's). As the engine does, the attempt counts before
     * the PIN is used, and only [pinConfirm] on this connection settles it; a second exchange while one is
     * pending abandons both.
     */
    private fun pinExchange(connection: Connection, params: PairingPinExchangeParams): RpcAnswer = synchronized(lock) {
        if (connection.pinAttempt != null) {
            connection.pinAttempt = null
            return RpcAnswer.Error(RpcErrorCode.InvalidParams, "a PIN exchange is already pending on this connection")
        }
        val open = window ?: return RpcAnswer.Error(RpcErrorCode.PairingClosed, "no pairing window open")
        if (failedAttempts >= maxPairingAttempts) return RpcAnswer.Error(RpcErrorCode.RateLimited, "too many attempts", retryAfterMs = 30_000)
        val clientCertificate = connection.clientCertificate
            ?: return RpcAnswer.Error(RpcErrorCode.InvalidCredentials, "no client certificate")
        val responder = try {
            PinExchange.Responder(open.pin, certificate.certificate.encoded, clientCertificate.encoded, params.sid, params.share, random)
        } catch (e: PinExchange.InvalidShareException) {
            return RpcAnswer.Error(RpcErrorCode.InvalidParams, e.message ?: "invalid share")
        }
        failedAttempts++
        connection.pinAttempt = PinAttempt(responder, open, params.deviceName)
        logger.log("pairing_pin_exchange", "client_id" to connection.clientId, "attempts" to failedAttempts)
        RpcAnswer.Result(PairingPinExchangeResult(share = responder.share))
    }

    /**
     * `pairing.pin_confirm`: checks the client's `Ta`; when it matches, pairs the connection's client
     * certificate and answers with the engine's `Tb`. A wrong `Ta` (a wrong PIN, or a machine in the
     * middle) is `invalid_credentials` and stays a failed attempt.
     */
    private fun pinConfirm(connection: Connection, params: PairingPinConfirmParams): RpcAnswer = synchronized(lock) {
        val attempt = connection.pinAttempt
            ?: return RpcAnswer.Error(RpcErrorCode.InvalidParams, "no PIN exchange pending on this connection")
        connection.pinAttempt = null
        val tb = attempt.responder.verify(params.confirmation)
        if (window !== attempt.window) return RpcAnswer.Error(RpcErrorCode.PairingClosed, "the pairing window closed or changed")
        if (tb == null) {
            logger.log("pairing_failed", "client_id" to connection.clientId, "attempts" to failedAttempts)
            return RpcAnswer.Error(RpcErrorCode.InvalidCredentials, "invalid PIN")
        }
        // A good PIN is not a failed attempt.
        failedAttempts--
        val device = pair(connection, connection.clientCertificate!!, attempt.deviceName)
        RpcAnswer.Result(
            PairingPinConfirmResult(deviceId = device.deviceId, engineCertificate = claimedCertificate(), engine = engine, confirmation = tb),
        )
    }

    /** Trusts [clientCertificate] as a new device on [connection] and closes the window (under [lock]). */
    private fun pair(connection: Connection, clientCertificate: X509Certificate, deviceName: String): PairedDevice {
        val device = PairedDevice(
            deviceId = UUID.randomUUID().toString(),
            name = deviceName,
            spkiSha256 = Spki.sha256(clientCertificate).toHex(),
        )
        devices.add(device)
        connection.device = device
        // One window pairs one device: the token is single-use, the PIN goes with it.
        if (!keepWindowOpen) window = null
        logger.log("paired", "client_id" to connection.clientId, "device_id" to device.deviceId, "device_name" to device.name)
        return device
    }

    private fun claimedCertificate(): ByteArray = (claimCertificate ?: certificate.certificate).encoded

    private fun itemFor(params: SessionSendParams): String = synchronized(lock) {
        sessionSends += params
        sentItems.getOrPut(params.messageId) { "i-${UUID.randomUUID()}" }
    }

    private fun newPin(): String = (0 until 6).joinToString("") { random.nextInt(10).toString() }

    private fun newToken(): String = ByteArray(16).also(random::nextBytes).toHex()

    companion object {
        /** As long as the engine waits for a device (30 s), above the app's own limit (10 s). */
        const val DEVICE_CALL_TIMEOUT_MS = 30_000L

        /** Well above the 1.5 s a device waits for the answer itself. */
        const val VOICE_RESPONSE_TIMEOUT_MS = 5_000L

        fun defaultEngineInfo(name: String = "fake-engine", engineId: String = UUID.randomUUID().toString()) = EngineInfo(
            engineId = engineId,
            engineName = name,
            kind = EngineKind.Linux,
            os = "linux",
            arch = "amd64",
            engineVersion = "0.4.0-fake",
        )
    }
}

/**
 * The error a [FakeEngine.handle] handler answers a call with: its [code], the English [message] for
 * logs and, as the real engine does, the reason a person reads as `detail` (a [Text] of the catalog:
 * `catalogText`) when the engine has one for it.
 */
class FakeRpcError(val code: RpcErrorCode, message: String, val detail: Text? = null) : Exception(message)

/**
 * A prompt as the engine got it. [voice]: it was dictated; [language] is its `voice.language`.
 * [sessionId] as the client wrote it.
 */
data class ReceivedPrompt(val sessionId: String, val text: String, val voice: Boolean, val language: String? = null) {
    /** As the control's `prompts` answers it: `{session_id, text, voice, language?}`. */
    fun toValue(): KoeValue = KoeValue.Obj(
        buildMap {
            put("session_id", KoeValue.Str(sessionId))
            put("text", KoeValue.Str(text))
            put("voice", KoeValue.Bool(voice))
            language?.let { put("language", KoeValue.Str(it)) }
        },
    )
}

/**
 * Cuts a server-side WebSocket without a close frame, as a network drop. `WebSocket.cancel()` needs
 * the client's Call, which a server socket has not: failing it closes its streams (the TCP connection).
 */
private fun WebSocket.cut(why: String) {
    (this as? RealWebSocket)?.failWebSocket(IOException(why), null, false)
}
