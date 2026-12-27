import { ConnectionError } from "./ConnectionError";
import {
  type CandidateHandle,
  type CandidateRoute,
  type TransportTarget,
  type CloseReason,
  type EngineId,
  type EngineTarget,
  type EngineTransport,
  type PeerCertificates,
  TransportError,
  type TransportEvent,
  type TransportKind,
} from "./transport";

/** Who hears a {@link FrameChannel}. */
export interface FrameChannelHandler {
  /** One frame of the engine, in order. */
  onFrame(frame: Uint8Array): void;
  /** The connection ended (once, after its last frame): how the core says it did. */
  onClosed(reason: CloseReason): void;
}

/**
 * The raw frames of one open connection to an engine (Android's `FrameChannel`): what a
 * {@link TransportDialer} gives once the core says `opened`.
 */
export interface FrameChannel {
  /** How it is carried: the local socket, TCP to a host, or TCP through the own engine's forward. */
  readonly transport: TransportKind;
  /** The host that answered, of a TCP target's (none through a forward). */
  readonly host: string | undefined;
  /**
   * Starts handing what arrives to `handler`: first what arrived since the connection opened, in order
   * (also its end, if it ended meanwhile). Once.
   */
  listen(handler: FrameChannelHandler): void;
  /** Sends one frame; rejects when the connection is closed. */
  send(frame: Uint8Array): Promise<void>;
  /** Closes the connection. Nothing when it ended already, or when its engine id was dialled again. */
  close(): void;
  directNetwork?(): Promise<string | null>;
  /** The certificates of the connection's TLS (TCP only; the PIN pairing binds to them). */
  peerCertificates(): Promise<PeerCertificates>;
}

export interface DialOptions {
  /** Extra headers of the WebSocket upgrade (`Koe-Client: desktop_app` on the local socket). */
  readonly headers?: Readonly<Record<string, string>>;
  readonly forwardRefused?: (port: number) => void;
}

export interface CandidateAttempt {
  readonly handle: CandidateHandle;
  readonly opened: Promise<FrameChannel>;
  /** Call after selecting the authenticated winner, before publishing it to tunnel users. */
  adopt(): Promise<void>;
  cancel(): void;
}

class TransportChannel implements FrameChannel {
  transport: TransportKind = "unix";
  host: string | undefined;
  /** Whether the core said how it ended. */
  ended = false;
  closing = false;
  /** IPC close must not overtake an open which the core hasn't accepted yet. */
  accepting: Promise<void> | undefined;
  /** Whether its engine id was dialled again: the connection of that id is no longer this one. */
  superseded = false;
  /** The port of the forward the core was given for this connection, once given. */
  forwardPort: number | null = null;

  private handler: FrameChannelHandler | null = null;
  private buffered: TransportEvent[] = [];

  private readonly owner: EngineTransport;
  readonly engineId: EngineId;

  constructor(owner: EngineTransport, engineId: EngineId) {
    this.owner = owner;
    this.engineId = engineId;
  }

  deliver(event: TransportEvent): void {
    if (event.type === "closed") this.ended = true;
    if (this.handler === null) this.buffered.push(event);
    else this.hand(this.handler, event);
  }

  listen(handler: FrameChannelHandler): void {
    if (this.handler !== null) throw new Error("FrameChannel: already listened to");
    this.handler = handler;
    const buffered = this.buffered;
    this.buffered = [];
    for (const event of buffered) this.hand(handler, event);
  }

  send(frame: Uint8Array): Promise<void> {
    if (this.ended || this.superseded || this.closing) return Promise.reject(new TransportError("not_open", `the connection of ${this.engineId} is closed`));
    return this.owner.send(this.engineId, frame);
  }

  close(): void {
    if (this.ended || this.superseded || this.closing) return;
    this.closing = true;
    const close = () => this.owner.close(this.engineId);
    (this.accepting === undefined ? close() : this.accepting.then(close)).catch(() => {});
  }

  async directNetwork(): Promise<string | null> {
    if (this.transport !== "tcp" || this.ended || this.superseded || this.closing) return null;
    return this.owner.directNetwork?.(this.engineId) ?? null;
  }

  peerCertificates(): Promise<PeerCertificates> {
    if (this.ended || this.superseded || this.closing) return Promise.reject(new TransportError("not_open", `the connection of ${this.engineId} is closed`));
    return this.owner.peerCertificates(this.engineId);
  }

  private hand(handler: FrameChannelHandler, event: TransportEvent): void {
    if (event.type === "frame") handler.onFrame(event.data);
    else if (event.type === "closed") handler.onClosed(event.reason);
  }
}

/**
 * Opens connections through the core and gives each as a {@link FrameChannel} (Android's `EngineDialer`).
 * Each dialCandidate has its own command key from the start, even for the same engine.
 *
 * For local dial calls the core keeps one connection per engine id, and dialling an id again closes the one it had: a channel
 * whose id was dialled again closes nothing any more, so an old session cannot end the new connection.
 */
export class TransportDialer {
  private readonly selected = new Map<EngineId, CandidateHandle>();
  private readonly channels = new Map<EngineId, TransportChannel>();
  private readonly transport: EngineTransport;

  constructor(transport: EngineTransport) {
    this.transport = transport;
  }

  /**
   * Connects `engineId` to `target` and waits until the connection is open. Rejects with a
   * {@link ConnectionError} when it does not open (`unreachable`, `pin_rejected`, `handshake_failed`…).
   * {@link cancel} abandons the attempt.
   */
  dial(engineId: EngineId, target: EngineTarget, options: DialOptions = {}): Promise<FrameChannel> {
    return this.open(engineId, target, options);
  }

  dialCandidate(engineId: EngineId, route: CandidateRoute, spkiSha256: string, forwardRefused?: (port: number) => void): CandidateAttempt {
    const handle: CandidateHandle = `candidate-${crypto.randomUUID()}`;
    const opened = this.open(handle, { kind: "candidate", engineId, route, spkiSha256 }, forwardRefused ? { forwardRefused } : {});
    const ensureLive = () => {
      const channel = this.channels.get(handle);
      if (!channel || channel.closing || channel.ended) throw new TransportError("not_open", "candidate closed");
    };
    return {
      handle,
      opened,
      cancel: () => this.cancel(handle),
      adopt: async () => {
        await opened;
        ensureLive();
        if (this.selected.get(engineId) === handle) return;
        await this.transport.tunnelForward(engineId, null, handle);
        ensureLive();
        this.selected.set(engineId, handle);
      },
    };
  }

  private open(engineId: EngineId, target: TransportTarget, options: DialOptions): Promise<FrameChannel> {
    const previous = this.channels.get(engineId);
    if (previous !== undefined) previous.superseded = true;
    const channel = new TransportChannel(this.transport, engineId);
    if (target.kind === "candidate" && target.route.kind === "forward") channel.forwardPort = target.route.port;
    this.channels.set(engineId, channel);
    return new Promise<FrameChannel>((resolve, reject) => {
      let opened = false;
      const onEvent = (event: TransportEvent): void => {
        if (channel.closing && event.type !== "closed") return;
        if (event.type === "forward_refused") {
          if (channel.forwardPort !== null) options.forwardRefused?.(channel.forwardPort);
          return;
        }
        if (event.type === "opened") {
          opened = true;
          channel.transport = event.transport;
          channel.host = event.host;
          resolve(channel);
          return;
        }
        if (event.type === "closed") {
          if (target.kind === "candidate" && this.selected.get(target.engineId) === engineId) this.selected.delete(target.engineId);
          if (this.channels.get(engineId) === channel) this.channels.delete(engineId);
          if (!opened) {
            channel.ended = true;
            reject(ConnectionError.fromCloseReason(event.reason));
            return;
          }
        }
        channel.deliver(event);
      };
      const accepting = this.transport.open(engineId, target, { ...(options.headers === undefined ? {} : { headers: options.headers }), onEvent });
      if (target.kind === "candidate") channel.accepting = accepting;
      accepting.catch((e: unknown) => {
        channel.ended = true;
        if (this.channels.get(engineId) === channel) this.channels.delete(engineId);
        const error = TransportError.from(e);
        reject(ConnectionError.unreachable(error.message));
      });
    });
  }


  /** Abandons the attempt, or closes the connection, of `engineId`: its dial rejects, its channel ends. */
  cancel(engineId: EngineId): void {
    const channel = this.channels.get(engineId);
    if (channel === undefined || channel.ended || channel.superseded) return;
    channel.close();
  }

  /** Tells the core the local port of `engineId`'s tunnels forward, or null for none ({@link EngineTransport.tunnelForward}). */
  tunnelForward(engineId: EngineId, port: number | null): Promise<void> {
    return this.transport.tunnelForward(engineId, port, this.selected.get(engineId));
  }

  /** The SPKI pin (SHA-256, hex) of this client's certificate: one identity for every remote engine. */
  clientIdentitySpki(): Promise<string> {
    return this.transport.clientIdentitySpki();
  }

  /** The SHA-256 (hex) of this client's whole certificate: the identity its forwards dial with (`remote.forward`). */
  clientCertificateSha256(): Promise<string> {
    return this.transport.clientCertificateSha256();
  }
}
