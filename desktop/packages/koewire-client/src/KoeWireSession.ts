import {
  type AuthStatus,
  type ChatWatchParams,
  type Close,
  type Frame,
  type Hello,
  MIN_PROTOCOL_VERSION,
  PROTOCOL_VERSION,
  type Resync,
  type ResyncComplete,
  type Rpc,
  type RpcResult,
  Unknown,
  type Welcome,
  decodeFrame,
  encodeFrame,
  frameOf,
  frameType,
} from "@koecode/koewire";
import { ConnectionError } from "./ConnectionError";
import { type ConnectionLogger, NO_LOGGER } from "./ConnectionLogger";
import { answerSafely } from "./DeviceRpc";
import type { FrameChannel } from "./FrameChannel";
import { Deferred, EventQueue, type ReadonlyState, StateValue } from "./observable";
import { type Answer, CallError, type HostInfo, type ProtocolSession, type RpcFields, SESSION_OPEN, type SessionEvent, type SessionState } from "./ProtocolSession";
import {
  type DeviceAnswer,
  NO_DEVICE_RPC,
  ProtocolTimeouts,
  type SeqPosition,
  type SessionContext,
  type SessionContinuity,
  isUnset,
  toClientInfo,
} from "./SessionContext";
import type { CloseReason } from "./transport";

/** A validated greeting. Only the owner of the winning route may take the live session. */
export interface SessionCandidate {
  readonly host: HostInfo;
  readonly state: ReadonlyState<SessionState>;
  adopt(): KoeWireSession;
  close(): void;
}

interface Pending {
  saved?: Promise<void>;
  readonly learn: ((fields: RpcFields) => Promise<void> | undefined) | undefined;
  readonly method: string;
  readonly result: Deferred<RpcResult>;
}

/**
 * A KoeWire session over a single channel. Check the version range and authentication before
 * sending hello. A trusted device can still be pairing and must complete its proof.
 *
 * Calls are `rpc`/`rpc_result` correlated by `id`. Events (frames with `seq`) move the engine's last
 * `seq` and go up in order with the stream frames and the resync results. An `rpc` from the engine
 * (device RPC) goes to the context's `deviceRpc`, off the read path: its result or error goes back as
 * `rpc_result`, and a method it does not serve as `unknown_method`.
 */
export class KoeWireSession implements ProtocolSession {
  private routes: SessionContext["routes"];
  private readonly pending = new Map<string, Pending>();
  private nextId = 0;
  private status: AuthStatus | undefined;
  private readonly ready = new Deferred<void>();
  private greeting: Welcome | undefined;
  private buffered: Frame[] | null = [];
  private bufferedBytes = 0;
  private readonly remoteCandidate: boolean;
  private finished = false;

  /** The position to resync from, set on adoption when there is one. */
  private resyncFrom: SeqPosition | null = null;

  /** What the engine said about the end of this connection (KoeWire `close`). */
  private closeError: ConnectionError | null = null;

  private hostInfo: HostInfo | null = null;
  watching: ChatWatchParams | null = null;
  private readonly mutableState = new StateValue<SessionState>(SESSION_OPEN);

  readonly events = new EventQueue<SessionEvent>();

  private readonly channel: FrameChannel;
  private readonly context: SessionContext;
  private readonly logger: ConnectionLogger;
  private readonly timeouts: ProtocolTimeouts;

  private constructor(channel: FrameChannel, context: SessionContext, remoteCandidate: boolean) {
    this.remoteCandidate = remoteCandidate;
    this.channel = channel;
    this.context = context;
    this.logger = context.logger ?? NO_LOGGER;
    this.timeouts = context.timeouts ?? ProtocolTimeouts.defaults;
  }

  /**
   * Opens a KoeWire session over `channel`, just opened, and waits until `welcome`. Rejects with a
   * {@link ConnectionError}, after closing the channel: `unpaired` when a paired engine does not know
   * this client, the error of the engine's `close`, `connection_lost` when no `auth_status` or no
   * `welcome` comes in time.
   */
  static async open(channel: FrameChannel, context: SessionContext): Promise<KoeWireSession> {
    const session = await KoeWireSession.greet(channel, context);
    return session.adopt();
  }

  /** For a remote race. Keep the candidate private until transport adoption and the final generation check. */
  static async prepare(channel: FrameChannel, context: SessionContext): Promise<SessionCandidate> {
    if (context.mode === "paired" && !context.engineId) {
      channel.close();
      throw ConnectionError.protocolViolation("Missing paired engine identity");
    }
    const session = await KoeWireSession.greet(channel, context, true);
    return {
      host: session.host,
      state: session.state,
      close: () => {
        if (session.buffered !== null) session.close();
      },
      adopt: () => session.adopt(),
    };
  }

  private static async greet(channel: FrameChannel, context: SessionContext, remoteCandidate = false): Promise<KoeWireSession> {
    const session = new KoeWireSession(channel, context, remoteCandidate);
    const timer = setTimeout(() => session.finish(new ConnectionError("connection_lost", "Greeting timed out", { code: "greeting_timeout" })), session.timeouts.handshakeMs);
    try {
      channel.listen({
        onFrame: bytes => session.onFrame(bytes),
        onClosed: reason => session.onChannelClosed(reason),
      });
      await session.ready.promise;
      if (session.finished) throw session.endError();
      return session;
    } catch (e) {
      const error = session.endError() ?? (e instanceof ConnectionError ? e : ConnectionError.connectionLost("Handshake failed", e));
      session.finish(error);
      throw error;
    } finally {
      clearTimeout(timer);
    }
  }

  private adopt(): KoeWireSession {
    if (this.finished) throw this.endError() ?? ConnectionError.connectionLost("Candidate closed");
    if (this.buffered === null || !this.greeting) throw new Error("Session already adopted");
    const frames = this.buffered;
    this.buffered = null;
    if (this.context.mode === "paired") {
      this.routes = this.context.routes;
      this.routes?.attach(this);
      this.placeSequence(this.greeting);
      for (const frame of frames) {
        if (this.finished) break;
        this.dispatch(frame);
      }
      if (!this.finished) this.resume();
      if (!this.finished) this.routes?.reload();
    }
    return this;
  }

  get settings() { return this.routes?.settings; }
  get legacyForwardKey() { return this.routes?.forwardKey; }

  get host(): HostInfo {
    if (this.hostInfo === null) throw new Error("KoeWireSession: no welcome yet");
    return this.hostInfo;
  }

  get state(): ReadonlyState<SessionState> {
    return this.mutableState;
  }

  get continuity(): SessionContinuity {
    return this.context.continuity;
  }

  async call(method: string, params?: RpcFields, timeoutMs: number = ProtocolTimeouts.DEFAULT_CALL_MS): Promise<Answer<RpcFields>> {
    const call = this.start(method, params);
    let timer: ReturnType<typeof setTimeout> | undefined;
    let result: RpcResult;
    try {
      result = await Promise.race([
        call.result.promise,
        new Promise<never>((_, reject) => {
          timer = setTimeout(() => reject(CallError.timeout(method, timeoutMs)), timeoutMs);
        }),
      ]);
    } catch (e) {
      if (e instanceof CallError && e.kind === "timeout") this.logger("p4_call_timeout", { method, timeout_ms: timeoutMs });
      throw e;
    } finally {
      clearTimeout(timer);
      this.forget(call);
    }
    if (result.error !== undefined) throw CallError.remote(method, result.error);
    // The RPC has answered. Local persistence is outside its wire timeout.
    if (call.saved) await call.saved;
    return { result: result.result ?? new Map(), asOfSeq: result.asOfSeq ?? 0 };
  }

  send(frame: Frame): Promise<void> {
    return this.write(frame, frameType(frame));
  }

  bridgeLost(): void {
    this.finish(ConnectionError.connectionLost("Forward ended"));
  }

  close(): void {
    this.finish(null);
  }

  /** Registers a call and sends its `rpc` now, so that what is sent next goes after it on the wire. */
  private start(method: string, params: RpcFields | undefined): Pending {
    this.requireOpen(method);
    const id = `a${++this.nextId}`;
    const call: Pending = { method, result: new Deferred(), learn: this.routes?.onCall(method) };
    this.pending.set(id, call);
    const rpc: Rpc = { type: "rpc", id, method, ...(params === undefined ? {} : { params }) };
    let sent: Promise<void>;
    try {
      sent = this.write(frameOf(rpc), method);
    } catch (e) {
      this.pending.delete(id);
      throw e;
    }
    sent.catch((e: unknown) => {
      this.pending.delete(id);
      call.result.reject(e);
    });
    return call;
  }

  private forget(call: Pending): void {
    for (const [id, pending] of this.pending) if (pending === call) this.pending.delete(id);
  }

  /** Why calls fail once the session ended. */
  private endError(): ConnectionError | null {
    const state = this.mutableState.value;
    return state.kind === "closed" ? state.error : this.closeError;
  }

  /** Throws `disconnected` for `what` once the session ended. */
  private requireOpen(what: string): void {
    if (this.finished) throw CallError.disconnected(what, this.endError());
  }

  /** Writes a frame for `what`; on a session or connection that ended it is `disconnected`. */
  private write(frame: Frame, what: string): Promise<void> {
    this.requireOpen(what);
    const bytes = encodeFrame(frame);
    return this.channel.send(bytes).catch(() => {
      throw CallError.disconnected(what, this.endError());
    });
  }

  // --- Reading ------------------------------------------------------------------------------------------

  private onFrame(bytes: Uint8Array): void {
    // A session closed by the app reads nothing more, also what its connection had buffered.
    if (this.finished) return;
    const decoded = decodeFrame(bytes);
    if (!decoded.ok) {
      if (!this.greeting) {
        this.finish(ConnectionError.protocolViolation("Unreadable greeting"));
        return;
      }
      this.logger("p4_frame_unreadable", { bytes: bytes.length });
      return;
    }
    const frame = decoded.frame;
    if (frame.message.type === "close") return this.onClose(frame.message);
    if (!this.greeting) {
      // Classify each frame before the next callback. A following transport close must not
      // overwrite a terminal refusal delivered in the same batch.
      try {
        if (!this.status) return this.onFirstFrame(frame);
        if (frame.message.type !== "welcome") throw ConnectionError.protocolViolation("Expected welcome after hello");
        this.acceptWelcome(this.status, frame.message);
        this.greeting = frame.message;
        this.ready.resolve();
      } catch (e) {
        this.finish(e instanceof ConnectionError ? e : ConnectionError.connectionLost("Handshake failed", e));
      }
      return;
    }
    if (this.buffered !== null) {
      // A stalled decision cannot let one remote peer grow the queue indefinitely.
      this.bufferedBytes += bytes.length;
      if (this.buffered.length >= 1024 || this.bufferedBytes > 4 * 1024 * 1024) {
        return this.finish(ConnectionError.connectionLost("Candidate buffer full"));
      }
      this.buffered.push(frame);
      return;
    }
    this.dispatch(frame);
  }

  private dispatch(frame: Frame): void {
    const message = frame.message;
    // Pairing (including an already authenticated device) has no subscriptions or device role.
    if (this.context.mode === "pairing" && message.type !== "rpc_result") return;
    if (frame.decodeError !== undefined) this.logger("p4_frame_decode_error", { seq: frame.seq });
    switch (message.type) {
      case "welcome":
        return;
      case "rpc_result":
        return this.onResult(message);
      case "rpc":
        return this.onIncomingRpc(message);
      case "resync_complete":
        return this.onResyncComplete(message);
      default:
    }
    if (frame.seq !== undefined) {
      // Replayed events still reach subscribers, but cannot replace current routes or consume migration.
      if (this.routes && !frame.decodeError && frame.seq > this.host.lastSeq) this.routes.event(frame);
      // Received only once it reaches the state: none after the session ended.
      if (this.events.push({ kind: "event", frame, seq: frame.seq })) this.continuity.recordSeq(frame.seq);
      return;
    }
    if (message.type === "auth_status" || message.type === "hello" || message.type === "resync") {
      this.logger("p4_unexpected", { type: message.type });
      return;
    }
    // Stream frames, and those of a type this version does not know (the layers above skip them).
    this.events.push({ kind: "stream", frame });
  }

  /** Older engines can announce a maximum version without a decodable current auth_status. */
  private onFirstFrame(frame: Frame): void {
    const message = frame.message;
    if (message.type === Unknown && message.rawType === "auth_status") {
      const raw = message.fields.get("protocol_version");
      const version = raw?.kind === "int" ? Number(raw.value) : raw?.kind === "double" && Number.isInteger(raw.value) ? raw.value : undefined;
      if (version !== undefined && version < MIN_PROTOCOL_VERSION) throw ConnectionError.hostTooOld(version);
    }
    if (message.type !== "auth_status") throw ConnectionError.protocolViolation("Expected auth_status");
    this.acceptAuthStatus(message);
    this.status = message;
    // The peer can answer before IPC acknowledges the send. A stuck write must not mask a close.
    void this.write(frameOf(this.hello()), "hello").catch(() => this.finish(ConnectionError.connectionLost("Hello send failed")));
  }

  private onClose(close: Close): void {
    const error = ConnectionError.fromClose(close.code, close.message);
    this.logger("p4_close", { code: close.code });
    this.closeError = error;
    // The WebSocket close follows; there is nothing left to wait for.
    this.finish(error);
  }

  private onResult(result: RpcResult): void {
    const call = this.pending.get(result.id);
    if (call === undefined) {
      this.logger("p4_result_unmatched", { id: result.id });
      return;
    }
    this.pending.delete(result.id);
    if (call.learn && !result.error && result.result) {
      try {
        const saved = call.learn(result.result);
        if (saved) call.saved = saved;
      } catch {
        // The typed caller reports a malformed result. Leave the existing routes intact.
      }
    }
    call.result.resolve(result);
  }

  private onIncomingRpc(rpc: Rpc): void {
    this.logger("p4_device_rpc", { id: rpc.id, method: rpc.method });
    const engineId = this.context.engineId;
    const responder = this.context.deviceRpc ?? NO_DEVICE_RPC;
    // Off the read path: the next frames are read while the device call is answered.
    const answer: Promise<DeviceAnswer> =
      engineId === undefined
        ? // A session without a paired engine (pairing) serves no device call.
          Promise.resolve({ kind: "unknown" })
        : answerSafely(responder, engineId, rpc.method, rpc.params, this.logger);
    void answer
      .then((a) => {
        const result: RpcResult =
          a.kind === "result"
            ? { type: "rpc_result", id: rpc.id, result: a.value }
            : a.kind === "error"
              ? { type: "rpc_result", id: rpc.id, error: { code: a.code, message: a.message } }
              : { type: "rpc_result", id: rpc.id, error: { code: "unknown_method", message: `desktop client does not implement ${rpc.method}` } };
        return this.write(frameOf(result), "device_rpc");
      })
      .catch(() => {
        // An answer the session can no longer send.
        this.logger("p4_device_rpc_unanswered", { id: rpc.id, method: rpc.method });
      });
  }

  /**
   * Commit the welcome position before any buffered events. A restart is a gap, otherwise
   * resume from the position held when the winner took ownership.
   */
  private placeSequence(message: Welcome): void {
    const continuity = this.continuity;
    const at = continuity.position;
    // Also a boot_id where there was none, or none where there was one: the engine was updated, so it
    // restarted and its seq started again from 0.
    const otherRun = at.bootId !== message.bootId;
    if (isUnset(at)) {
      continuity.resetSeq(message.lastSeq, message.bootId ?? null);
    } else if (otherRun || message.lastSeq < at.seq) {
      this.logger("p4_seq_restarted", { last_seq: at.seq, boot_id: at.bootId, engine_last_seq: message.lastSeq, engine_boot_id: message.bootId });
      continuity.resetSeq(message.lastSeq, message.bootId ?? null);
      this.events.push({ kind: "resynced", lastSeq: message.lastSeq, replayed: 0, gap: true });
    } else {
      this.resyncFrom = at;
    }
  }

  private onResyncComplete(done: ResyncComplete): void {
    this.logger("p4_resync_complete", { last_seq: done.lastSeq, replayed: done.replayed, gap: done.gap });
    if (done.gap) this.continuity.resetSeq(done.lastSeq);
    else this.continuity.recordSeq(done.lastSeq);
    this.events.push({ kind: "resynced", lastSeq: done.lastSeq, replayed: done.replayed, gap: done.gap });
  }

  // --- Handshake ----------------------------------------------------------------------------------------

  private acceptWelcome(status: AuthStatus, welcome: Welcome): void {
    const expectedEngineId = status.engine?.engineId ?? (this.remoteCandidate ? this.context.engineId : undefined);
    if (
      welcome.protocolVersion < MIN_PROTOCOL_VERSION || welcome.protocolVersion > PROTOCOL_VERSION ||
      welcome.protocolVersion < status.minProtocolVersion || welcome.protocolVersion > status.protocolVersion
    ) {
      throw ConnectionError.protocolViolation("Invalid negotiated version");
    }
    if (!welcome.engine.engineId.trim() || (expectedEngineId !== undefined && welcome.engine.engineId !== expectedEngineId)) {
      throw ConnectionError.protocolViolation("Unexpected engine identity");
    }
    if (!welcome.clientId.trim() || welcome.lastSeq < 0 || welcome.maxFrameBytes <= 0) {
      throw ConnectionError.protocolViolation("Invalid welcome");
    }
    if (!welcome.authenticated && this.context.mode === "paired") throw ConnectionError.unpaired("welcome: not authenticated");
    if (
      welcome.authenticated !== status.authenticated ||
      (!welcome.authenticated && welcome.deviceId !== undefined) ||
      (welcome.authenticated && this.remoteCandidate && !welcome.deviceId?.trim())
    ) {
      throw ConnectionError.protocolViolation("Inconsistent device authentication");
    }
    this.logger("p4_welcome", { authenticated: welcome.authenticated, last_seq: welcome.lastSeq });
    this.hostInfo = {
      protocolVersion: welcome.protocolVersion,
      authenticated: welcome.authenticated,
      engine: welcome.engine,
      appVersion: status.appVersion,
      hostName: status.hostname,
      clientId: welcome.clientId,
      deviceId: welcome.deviceId,
      terminalDevice: welcome.terminalDevice,
      capabilities: new Set(welcome.capabilities),
      maxFrameBytes: welcome.maxFrameBytes,
      lastSeq: welcome.lastSeq,
      transport: this.channel.transport,
    };
  }

  /** Logs the engine's `auth_status` and throws when the session cannot go on from it. */
  private acceptAuthStatus(status: AuthStatus): void {
    this.logger("p4_auth_status", {
      authenticated: status.authenticated,
      protocol_version: status.protocolVersion,
    });
    if (this.remoteCandidate && this.context.engineId !== undefined && status.engine && status.engine.engineId !== this.context.engineId) {
      throw ConnectionError.protocolViolation("Unexpected engine identity");
    }
    if (status.protocolVersion < MIN_PROTOCOL_VERSION) throw ConnectionError.hostTooOld(status.protocolVersion);
    if (status.minProtocolVersion > PROTOCOL_VERSION) throw ConnectionError.protocolIncompatible("Engine requires a newer client");
    if (status.minProtocolVersion > status.protocolVersion) throw ConnectionError.protocolViolation("Invalid version range");
    if (status.authenticated) return;
    switch (status.reason) {
      case "pairing_required":
        if (this.context.mode === "pairing") return;
        throw ConnectionError.unpaired("Engine requires pairing", status.reason);
      case "no_certificate":
        throw ConnectionError.unpaired("Engine received no certificate", status.reason);
      case "session_process":
        throw ConnectionError.protocolViolation("Desktop client cannot assume the session role");
      default:
        throw ConnectionError.protocolViolation("Unknown authentication status");
    }
  }

  private hello(): Hello {
    const client = this.context.client;
    this.watching = this.continuity.chatWatch;
    return {
      type: "hello",
      protocolVersion: PROTOCOL_VERSION,
      minProtocolVersion: MIN_PROTOCOL_VERSION,
      client: toClientInfo(client),
      capabilities: client.capabilities ?? [],
      deviceCapabilities: client.deviceCapabilities ?? [],
      ...(this.watching === null ? {} : { watch: this.watching }),
    };
  }

  /** Picks up where the previous session of this engine left: missed events, prompts unsent (its hello said the chats it watches). */
  private resume(): void {
    const continuity = this.continuity;
    // Where adoption left the sequence: nothing to resync on a first session or after a restart.
    const from = this.resyncFrom;
    if (from !== null) {
      this.logger("p4_resync", { last_seq: from.seq, boot_id: from.bootId });
      const resync: Resync = { type: "resync", lastSeq: from.seq, ...(from.bootId === undefined ? {} : { bootId: from.bootId }) };
      this.write(frameOf(resync), "resync").catch(() => {});
    }
    continuity.outbox.flush(this);
  }

  // --- End ----------------------------------------------------------------------------------------------

  private onChannelClosed(reason: CloseReason): void {
    this.finish(this.closeError ?? ConnectionError.fromCloseReason(reason));
  }

  /** Ends the session with `error` (null: closed by the app). Only the first call counts. */
  private finish(error: ConnectionError | null): void {
    if (this.finished) return;
    this.finished = true;
    this.buffered = null;
    this.logger("p4_session_closed", { error: error?.kind });
    this.mutableState.set({ kind: "closed", error });
    const lost = error ?? ConnectionError.connectionLost("Closed by the client");
    this.ready.reject(lost);
    for (const call of this.pending.values()) call.result.reject(CallError.disconnected(call.method, error, true));
    this.pending.clear();
    this.events.close();
    this.channel.close();
  }
}
