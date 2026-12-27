import { type ChildProcessWithoutNullStreams, spawn } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import {
  type EngineId,
  type CandidateHandle,
  type TransportTarget,
  type EngineTransport,
  type OpenOptions,
  type PeerCertificates,
  TransportError,
  type TransportEvent,
  noticeEvent,
  peerCertificatesFromJson,
} from "@koe/koewire-client";
import { bridgeBinary } from "./bridgeBinary";

const KIND_FRAME = 0;
const KIND_CONTROL = 1;

export interface BridgeOptions {
  /** The bridge's binary ({@link bridgeBinary} otherwise: built with cargo). */
  binary?: string;
  /** The client identity's file, created on first use (a temporary one otherwise, removed by `stop`). */
  identityFile?: string;
  /** The device name of the client certificate. */
  deviceName?: string;
  /** The core's times, in milliseconds (its own otherwise). */
  connectTimeoutMs?: number;
  pingIntervalMs?: number;
  idleTimeoutMs?: number;
}

/** What a page's proxy dialled ({@link BridgeTunnelProxy.dials}). */
export interface ProxyDials {
  /** Tunnels asked of an engine (`CONNECT localhost:<port>`), in order. */
  readonly tunnels: readonly { readonly engineId: EngineId; readonly port: number }[];
  /** Direct connections from this computer, in order. */
  readonly direct: readonly { readonly host: string; readonly port: number }[];
}

/**
 * The proxy of a page of a remote engine, run in the bridge's core (crates/koe-tunnel-proxy/src/bridge.rs): the same
 * proxy and tunnel dialer as a page's web view. The test plays the web view: it sends its requests to `127.0.0.1:port`
 * with the credentials.
 */
export interface BridgeTunnelProxy {
  readonly port: number;
  readonly username: string;
  readonly password: string;
  /** The value of `Proxy-Authorization` for these credentials. */
  readonly authorization: string;
  /** What the proxy dialled so far. */
  dials(): Promise<ProxyDials>;
  /** Why the page's last loopback target on `port` was refused, or null. */
  refusal(port: number): Promise<"port_not_served" | "too_many_connections" | "engine_offline" | null>;
  /** Drops the proxy: its connections close. */
  stop(): Promise<void>;
}

interface Connection {
  readonly onEvent: (event: TransportEvent) => void;
  state: "opening" | "open";
}

interface Pending {
  resolve(result: unknown): void;
  reject(error: TransportError): void;
}

/**
 * The transport of the tests in Node that go through the real Rust core: it
 * starts `koe-conn-bridge`, which exposes the same `Connections` API as the Tauri plugin over stdio. The
 * protocol is in crates/koe-connections/src/bridge.rs: every message is a `u32` big-endian length, one
 * byte of kind, and a frame (`u16` length of the engine id, the id, the frame) or a JSON control.
 *
 * One bridge carries every connection of a test, as the app's core does. `stop` it when the test ends.
 */
export class BridgeTransport implements EngineTransport {
  /** Starts a bridge. */
  static start(options: BridgeOptions = {}): BridgeTransport {
    const binary = options.binary ?? bridgeBinary();
    const ownDir = options.identityFile === undefined ? mkdtempSync(join(tmpdir(), "koe-bridge-")) : undefined;
    const args = ["--identity", options.identityFile ?? join(ownDir!, "identity.json")];
    const flag = (name: string, value: string | number | undefined): void => {
      if (value !== undefined) args.push(name, String(value));
    };
    flag("--device-name", options.deviceName);
    flag("--connect-timeout-ms", options.connectTimeoutMs);
    flag("--ping-interval-ms", options.pingIntervalMs);
    flag("--idle-timeout-ms", options.idleTimeoutMs);
    return new BridgeTransport(spawn(binary, args, { stdio: ["pipe", "pipe", "pipe"] }), ownDir);
  }

  /** What the bridge wrote to stderr. */
  stderr = "";

  /** The frames the core could not send (`send_failed`): the connection closed under them. */
  readonly sendFailures: { engineId: EngineId; error: TransportError }[] = [];

  private readonly child: ChildProcessWithoutNullStreams;
  private readonly ownDir: string | undefined;
  private readonly connections = new Map<EngineId, Connection>();
  private readonly pending = new Map<number, Pending>();
  private readonly exited: Promise<void>;
  private buffered: Buffer = Buffer.alloc(0);
  private requestIds = 0;
  private ended: string | null = null;

  private constructor(child: ChildProcessWithoutNullStreams, ownDir: string | undefined) {
    this.child = child;
    this.ownDir = ownDir;
    child.stdout.on("data", (chunk: Buffer) => this.read(chunk));
    child.stderr.on("data", (chunk: Buffer) => {
      this.stderr += chunk.toString("utf8");
    });
    child.stdin.on("error", () => {});
    this.exited = new Promise((resolve) => {
      child.on("error", (e) => {
        this.fail(`the bridge did not start: ${e.message}`);
        resolve();
      });
      child.on("close", (code, signal) => {
        this.fail(`the bridge exited (${signal ?? code})${this.stderr === "" ? "" : `: ${this.stderr.trim()}`}`);
        resolve();
      });
    });
  }

  /** Ends the bridge (its connections close) and waits for it; removes the identity it made. */
  async stop(): Promise<void> {
    if (this.ended === null) this.ended = "the bridge was stopped";
    this.child.stdin.end();
    const killer = setTimeout(() => this.child.kill("SIGKILL"), 5_000);
    await this.exited;
    clearTimeout(killer);
    if (this.ownDir !== undefined) rmSync(this.ownDir, { recursive: true, force: true });
  }

  // --- EngineTransport ----------------------------------------------------------------------------------

  async open(engineId: EngineId, target: TransportTarget, options: OpenOptions): Promise<void> {
    // The previous connection's `closed` comes before `close`'s answer, so it reaches its own handler.
    if (this.connections.has(engineId)) {
      if (target.kind === "candidate") throw new TransportError("invalid_target", "candidate handle already open");
      await this.close(engineId);
    }
    const connection: Connection = { onEvent: options.onEvent, state: "opening" };
    // `opened` may come before the answer to `open`.
    this.connections.set(engineId, connection);
    try {
      await this.request({ op: "open", engineId, target, ...(options.headers === undefined ? {} : { headers: options.headers }) });
    } catch (e) {
      if (this.connections.get(engineId) === connection) this.connections.delete(engineId);
      throw e;
    }
  }

  async send(engineId: EngineId, frame: Uint8Array): Promise<void> {
    if (this.connections.get(engineId)?.state !== "open") {
      throw new TransportError("not_open", `no open connection for ${engineId}`);
    }
    const id = Buffer.from(engineId, "utf8");
    const header = Buffer.alloc(2);
    header.writeUInt16BE(id.length);
    this.write(KIND_FRAME, Buffer.concat([header, id, frame]));
  }

  async close(engineId: EngineId): Promise<boolean> {
    return (await this.request({ op: "close", engineId })) === true;
  }

  async peerCertificates(engineId: EngineId): Promise<PeerCertificates> {
    return peerCertificatesFromJson(await this.request({ op: "peer_certificates", engineId }));
  }

  async clientIdentitySpki(): Promise<string> {
    return String(await this.request({ op: "client_identity_spki" }));
  }

  async clientCertificateSha256(): Promise<string> {
    return String(await this.request({ op: "client_certificate_sha256" }));
  }

  async tunnelForward(engineId: EngineId, port: number | null, handle?: CandidateHandle): Promise<void> {
    await this.request({ op: "tunnel_forward", engineId, port, handle });
  }

  // --- The pages' proxies -------------------------------------------------------------------------------

  /** Starts the proxy of a page of `engineId` in the core. */
  async tunnelProxy(engineId: EngineId): Promise<BridgeTunnelProxy> {
    const started = (await this.request({ op: "tunnel_proxy_start", engineId })) as { proxyId: number; port: number; username: string; password: string };
    const proxyId = started.proxyId;
    return {
      port: started.port,
      username: started.username,
      password: started.password,
      authorization: `Basic ${Buffer.from(`${started.username}:${started.password}`, "utf8").toString("base64")}`,
      dials: async () => (await this.request({ op: "tunnel_proxy_dials", proxyId })) as ProxyDials,
      refusal: async (port) => (await this.request({ op: "tunnel_proxy_refusal", proxyId, port })) as Awaited<ReturnType<BridgeTunnelProxy["refusal"]>>,
      stop: async () => {
        await this.request({ op: "tunnel_proxy_stop", proxyId });
      },
    };
  }

  // --- Inside -------------------------------------------------------------------------------------------

  private request(request: Record<string, unknown>): Promise<unknown> {
    if (this.ended !== null) return Promise.reject(new TransportError("transport", this.ended));
    const id = ++this.requestIds;
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.write(KIND_CONTROL, Buffer.from(JSON.stringify({ id, ...request }), "utf8"));
    });
  }

  private write(kind: number, payload: Buffer): void {
    if (this.ended !== null) throw new TransportError("transport", this.ended);
    const head = Buffer.alloc(5);
    head.writeUInt32BE(payload.length + 1);
    head.writeUInt8(kind, 4);
    this.child.stdin.write(Buffer.concat([head, payload]));
  }

  private read(chunk: Buffer): void {
    this.buffered = this.buffered.length === 0 ? chunk : Buffer.concat([this.buffered, chunk]);
    for (;;) {
      if (this.buffered.length < 4) return;
      const length = this.buffered.readUInt32BE(0);
      if (this.buffered.length < 4 + length) return;
      const kind = this.buffered.readUInt8(4);
      const payload = this.buffered.subarray(5, 4 + length);
      this.buffered = this.buffered.subarray(4 + length);
      if (kind === KIND_FRAME) this.onFrame(payload);
      else if (kind === KIND_CONTROL) this.onControl(JSON.parse(payload.toString("utf8")) as Record<string, unknown>);
    }
  }

  private onFrame(payload: Buffer): void {
    const idLength = payload.readUInt16BE(0);
    const engineId = payload.toString("utf8", 2, 2 + idLength);
    // A copy: the buffer of the read is reused.
    const data = new Uint8Array(payload.subarray(2 + idLength));
    this.connections.get(engineId)?.onEvent({ type: "frame", data });
  }

  private onControl(message: Record<string, unknown>): void {
    if (typeof message["event"] === "string") return this.onNotice(message["event"], message);
    const waiting = typeof message["id"] === "number" ? this.pending.get(message["id"]) : undefined;
    if (waiting === undefined) return;
    this.pending.delete(message["id"] as number);
    if (message["ok"] === true) waiting.resolve(message["result"]);
    else waiting.reject(TransportError.from(message["error"]));
  }

  private onNotice(event: string, message: Record<string, unknown>): void {
    const engineId = String(message["engineId"]);
    if (event === "send_failed") {
      this.sendFailures.push({ engineId, error: TransportError.from(message["error"]) });
      return;
    }
    const connection = this.connections.get(engineId);
    const notice = noticeEvent({ ...message, type: event });
    if (connection === undefined || notice === null) return;
    if (notice.type === "opened") connection.state = "open";
    if (notice.type === "closed") this.connections.delete(engineId);
    connection.onEvent(notice);
  }

  /** The bridge is gone: every call fails and every connection ends. */
  private fail(why: string): void {
    if (this.ended === null) this.ended = why;
    const error = new TransportError("transport", this.ended);
    for (const waiting of [...this.pending.values()]) waiting.reject(error);
    this.pending.clear();
    for (const connection of [...this.connections.values()]) {
      connection.onEvent({ type: "closed", reason: { kind: "io", message: this.ended } });
    }
    this.connections.clear();
  }
}
