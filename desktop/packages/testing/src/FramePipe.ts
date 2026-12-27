import {
  type CloseReason,
  type EngineId,
  type CandidateHandle,
  type TransportTarget,
  type EngineTransport,
  type OpenOptions,
  type PeerCertificates,
  TransportError,
  type TransportEvent,
  type TransportKind,
} from "@koe/koewire-client";

/**
 * The engine's end of one connection, whatever carries it: the in-memory {@link FramePipe}, or a real
 * WebSocket (`WsEngineServer` of `@koe/testing/bridge`). The engine sets `onFrame` and `onClosed` when it
 * accepts the socket.
 */
export interface EngineSocket {
  readonly transport: TransportKind;
  /** The headers of the WebSocket upgrade (lower-case names). */
  readonly headers: Readonly<Record<string, string>>;
  /** Sends one frame to the client. Nothing once the connection ended. */
  send(frame: Uint8Array): void;
  /** Closes the WebSocket with a code and a reason: the client sees `engine_closed`. */
  close(code: number, reason: string): void;
  /** Breaks the connection without a close: the client sees `io`. */
  drop(message?: string): void;
  /** A frame the client sent. */
  onFrame: (frame: Uint8Array) => void;
  /** The client closed, or the connection broke (not called for the engine's own `close` or `drop`). */
  onClosed: () => void;
}

/** What listens at an address: a fake engine. */
export interface EngineListener {
  /** Takes a new connection, or says why it does not open (`unreachable`, `rejected`…). */
  accept(socket: EngineSocket): void | CloseReason;
}

export interface ListenOptions {
  /** The SPKI pin the listener presents: a `tcp` target with another pin gets `spki_mismatch`. */
  readonly spkiSha256?: string;
}

interface Listening {
  readonly listener: EngineListener;
  readonly spkiSha256: string | undefined;
}

class PipeConnection {
  state: "dialing" | "open" | "closed" = "dialing";
  socket: PipeSocket | null = null;
  selected = false;

  readonly engineId: EngineId;
  readonly target: TransportTarget;
  readonly options: OpenOptions;

  constructor(engineId: EngineId, target: TransportTarget, options: OpenOptions) {
    this.engineId = engineId;
    this.target = target;
    this.options = options;
  }
}

class PipeSocket implements EngineSocket {
  onFrame: (frame: Uint8Array) => void = () => {};
  onClosed: () => void = () => {};

  readonly transport: TransportKind;
  readonly headers: Readonly<Record<string, string>>;
  private readonly pipe: FramePipe;
  private readonly connection: PipeConnection;

  constructor(pipe: FramePipe, connection: PipeConnection, transport: TransportKind, headers: Readonly<Record<string, string>>) {
    this.pipe = pipe;
    this.connection = connection;
    this.transport = transport;
    this.headers = headers;
  }

  send(frame: Uint8Array): void {
    if (this.connection.state === "closed") return;
    const data = frame.slice();
    this.pipe.schedule(() => this.connection.options.onEvent({ type: "frame", data }));
  }

  close(code: number, reason: string): void {
    this.pipe.end(this.connection, { kind: "engine_closed", code, reason }, false);
  }

  drop(message = "connection reset"): void {
    this.pipe.end(this.connection, { kind: "io", message }, false);
  }
}

type ListenerTarget = TransportTarget | { kind: "tcp"; hosts: readonly string[]; port: number; spkiSha256: string };

/**
 * A frame pipe in memory: an {@link EngineTransport} whose engines are {@link EngineListener}s of the same
 * process. It behaves as the Rust core does: frames as they are and in order, at most one
 * `opened` and exactly one `closed` per connection, one pinned destination per candidate.
 *
 * Nothing is delivered inside the call that causes it: every delivery, both ways, goes through one queue
 * drained in microtasks, so the order between the two ends is the order of the calls, and it works the
 * same with Vitest's fake timers.
 */
export class FramePipe implements EngineTransport {
  private readonly listeners = new Map<string, Listening>();
  private readonly connections = new Map<EngineId, PipeConnection>();
  private readonly queue: (() => void)[] = [];
  private draining = false;

  /** `clientIdentitySpki`'s answer. */
  clientSpki = "c1".repeat(32);

  /** `clientCertificateSha256`'s answer. */
  clientCertificate = "ce".repeat(32);

  /** `peerCertificates`' answer for a `tcp` connection. */
  certificates: PeerCertificates = { server: new Uint8Array([0x30, 0x01]), client: new Uint8Array([0x30, 0x02]) };

  /** Every frame the client sent, in order, by engine id. */
  readonly sent: { engineId: EngineId; frame: Uint8Array }[] = [];

  /** Every tunnels forward the client gave (`tunnelForward`), in order. */
  readonly tunnelForwards: { engineId: EngineId; handle?: CandidateHandle; port: number | null }[] = [];

  /** The address of a forward's local port, to {@link listen} at. */
  static forwardAddress(port: number): string {
    return `forward:127.0.0.1:${port}`;
  }

  /** The addresses of a target: `unix:<path>`, or one `tcp:<host>:<port>` per host, in order. */
  static addresses(target: ListenerTarget): string[] {
    if (target.kind === "candidate") {
      const route = target.route;
      return [route.kind === "forward" ? FramePipe.forwardAddress(route.port) : `tcp:${route.host}:${route.port}`];
    }
    return target.kind === "unix" ? [`unix:${target.path}`] : target.hosts.map((host) => `tcp:${host}:${target.port}`);
  }

  /**
   * Puts `listener` at `target` (every host of a `tcp` one) or at an address; the function returned takes
   * it away, after which the address is unreachable. Its open connections are not touched.
   */
  listen(target: ListenerTarget | string, listener: EngineListener, options: ListenOptions = {}): () => void {
    const addresses = typeof target === "string" ? [target] : FramePipe.addresses(target);
    const spkiSha256 = options.spkiSha256 ?? (typeof target !== "string" && target.kind !== "unix" ? target.spkiSha256 : undefined);
    const listening: Listening = { listener, spkiSha256 };
    for (const address of addresses) this.listeners.set(address, listening);
    return () => {
      for (const address of addresses) if (this.listeners.get(address) === listening) this.listeners.delete(address);
    };
  }

  /** Whether `engineId` has a connection open (after its `opened`, before its `closed`). */
  isOpen(engineId: EngineId): boolean {
    return this.connections.get(engineId)?.state === "open";
  }

  /** Breaks `engineId`'s connection from the middle (the network went away): both ends see it end. */
  cut(engineId: EngineId, reason: CloseReason = { kind: "io", message: "cut" }): boolean {
    const connection = this.connections.get(engineId);
    if (connection === undefined) return false;
    this.end(connection, reason, true);
    return true;
  }

  /**
   * Waits until the pipe has nothing left to deliver and the code that hears it had `turns` microtask
   * turns to react (and to send more). It uses no timer.
   */
  async settle(turns = 25): Promise<void> {
    for (let quiet = 0; quiet < turns; ) {
      await Promise.resolve();
      quiet = this.queue.length === 0 && !this.draining ? quiet + 1 : 0;
    }
  }

  // --- EngineTransport ----------------------------------------------------------------------------------

  async open(engineId: EngineId, target: TransportTarget, options: OpenOptions): Promise<void> {
    const previous = this.connections.get(engineId);
    if (target.kind === "candidate") {
      const { route } = target;
      if (previous || !target.spkiSha256 || !route.port || (route.kind === "direct" && !route.host.trim())) {
        throw new TransportError("invalid_target", "invalid candidate");
      }
    } else if (target.path === "") {
      throw new TransportError("invalid_target", "invalid transport target");
    }
    if (previous !== undefined) this.end(previous, { kind: "requested" }, true);
    const connection = new PipeConnection(engineId, target, options);
    this.connections.set(engineId, connection);
    this.schedule(() => this.dial(connection));
  }

  async send(engineId: EngineId, frame: Uint8Array): Promise<void> {
    const connection = this.connections.get(engineId);
    const socket = connection?.socket;
    if (connection === undefined || connection.state !== "open" || socket == null) {
      throw new TransportError("not_open", `no open connection for ${engineId}`);
    }
    const data = frame.slice();
    this.sent.push({ engineId, frame: data });
    this.schedule(() => {
      if (connection.state === "open") socket.onFrame(data);
    });
  }

  close(engineId: EngineId): Promise<boolean> {
    const connection = this.connections.get(engineId);
    if (connection === undefined) return Promise.resolve(false);
    this.end(connection, { kind: "requested" }, true);
    // As the core: the `closed` comes before the answer.
    return new Promise((resolve) => this.schedule(() => resolve(true)));
  }

  async peerCertificates(engineId: EngineId): Promise<PeerCertificates> {
    const connection = this.connections.get(engineId);
    if (connection === undefined || connection.state !== "open") {
      throw new TransportError("not_open", `no open connection for ${engineId}`);
    }
    if (connection.target.kind === "unix") throw new TransportError("not_tcp", `${engineId} is not a TCP connection`);
    return this.certificates;
  }

  async clientIdentitySpki(): Promise<string> {
    return this.clientSpki;
  }

  async clientCertificateSha256(): Promise<string> {
    return this.clientCertificate;
  }

  /**
   * Records the tunnels forward of `engineId` ({@link tunnelForwards}); the pipe carries no tunnels. Like the core, it
   * takes it whether or not the engine has a connection.
   */
  async tunnelForward(engineId: EngineId, port: number | null, handle?: CandidateHandle): Promise<void> {
    if (handle !== undefined) {
      const c = this.connections.get(handle);
      if (c?.state !== "open" || c.target.kind !== "candidate" || c.target.engineId !== engineId) {
        throw new TransportError("not_open", "no matching candidate");
      }
      for (const other of this.connections.values()) {
        if (other !== c && other.selected && other.target.kind === "candidate" && other.target.engineId === engineId) {
          throw new TransportError("not_open", "another candidate already selected");
        }
      }
      c.selected = true;
      this.tunnelForwards.push({ engineId, port, handle });
    } else this.tunnelForwards.push({ engineId, port });
  }

  // --- Inside -------------------------------------------------------------------------------------------

  /** Queues a delivery (for the sockets of this pipe). */
  schedule(delivery: () => void): void {
    this.queue.push(delivery);
    if (this.draining) return;
    this.draining = true;
    queueMicrotask(this.drain);
  }

  private readonly drain = (): void => {
    try {
      for (let next = this.queue.shift(); next !== undefined; next = this.queue.shift()) next();
    } finally {
      this.draining = false;
      if (this.queue.length > 0) {
        this.draining = true;
        queueMicrotask(this.drain);
      }
    }
  };

  /** Ends a connection: the client hears `closed`, and the engine too when it was not its doing. */
  end(connection: PipeConnection, reason: CloseReason, tellEngine: boolean): void {
    if (connection.state === "closed") return;
    const socket = connection.state === "open" ? connection.socket : null;
    connection.state = "closed";
    if (this.connections.get(connection.engineId) === connection) this.connections.delete(connection.engineId);
    this.schedule(() => connection.options.onEvent({ type: "closed", reason }));
    if (tellEngine && socket !== null) this.schedule(() => socket.onClosed());
  }

  private dial(connection: PipeConnection): void {
    if (connection.state !== "dialing") return;
    const { target } = connection;
    let mismatch: string | undefined;
    for (const address of FramePipe.addresses(target)) {
      const listening = this.listeners.get(address);
      if (listening === undefined) continue;
      if (target.kind !== "unix" && listening.spkiSha256 !== undefined && !samePin(listening.spkiSha256, target.spkiSha256)) {
        mismatch = listening.spkiSha256;
        continue;
      }
      // `opened` is queued before anything the engine sends while it accepts.
      if (target.kind === "candidate" && target.route.kind === "forward") {
        return this.accept(connection, listening, { type: "opened", transport: "forward" });
      }
      const opened =
        target.kind !== "unix"
          ? ({ type: "opened", transport: "tcp", host: address.slice("tcp:".length, address.lastIndexOf(":")) } as const)
          : ({ type: "opened", transport: "unix" } as const);
      return this.accept(connection, listening, opened);
    }
    if (target.kind === "candidate" && target.route.kind === "forward" && mismatch === undefined) {
      connection.options.onEvent({ type: "forward_refused" });
      return this.end(connection, { kind: "unreachable", message: "forward refused" }, false);
    }
    this.end(
      connection,
      mismatch !== undefined
        ? { kind: "spki_mismatch", presented: mismatch }
        : { kind: "unreachable", message: `nothing listens at ${FramePipe.addresses(target).join(", ")}` },
      false,
    );
  }
  /** `listening` takes `connection`, which opens with `opened` unless it refuses. */
  private accept(connection: PipeConnection, listening: Listening, opened: TransportEvent & { type: "opened" }): void {
    const socket = new PipeSocket(this, connection, opened.transport, lowerCaseNames(connection.options.headers ?? {}));
    connection.socket = socket;
    connection.state = "open";
    const mark = this.queue.length;
    this.schedule(() => connection.options.onEvent(opened));
    const refused = listening.listener.accept(socket);
    if (refused === undefined) return;
    // Refused: it never opened, so the client hears only the `closed`.
    this.queue.splice(mark);
    connection.state = "dialing";
    connection.socket = null;
    this.end(connection, refused, false);
  }
}

function samePin(a: string, b: string): boolean {
  return a.toLowerCase() === b.toLowerCase();
}

function lowerCaseNames(headers: Readonly<Record<string, string>>): Record<string, string> {
  return Object.fromEntries(Object.entries(headers).map(([name, value]) => [name.toLowerCase(), value]));
}
