import { execFile } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { hostname, tmpdir } from "node:os";
import { join } from "node:path";
import { connect } from "node:tls";
import {
  CORE_PROTOCOL,
  ConnectionError,
  type EngineId,
  type TransportTarget, type CandidateHandle,
  type EngineTransport,
  type OpenOptions,
  type PeerCertificates,
  ProtocolRegistry,
} from "@koe/koewire-client";
import { decodeFrame, frameType } from "@koecode/koewire";
import type { CertificateProbe } from "../src/index";

/*
 * What the real-engine tests of this package share: the client description the app sends, the certificate probe in
 * Node, a transport that keeps every frame, and `koecode client pair` as a phone with its own configuration.
 */

export const protocol = new ProtocolRegistry([CORE_PROTOCOL]);

/** The app's `device_name` is the machine's name (app/src/boot.ts); the tests say so with a mark of their own. */
export function describeClient(deviceName: string) {
  return () => protocol.describe({ deviceName, appVersion: "0.0.0" });
}

/** This machine's name: what the app sends as `device_name`. */
export const MACHINE_NAME = hostname();

/**
 * The crate's `probe_certificate` in Node: a TLS 1.3 handshake that accepts any certificate, sends none and carries no
 * data; it gives the DER the engine presents. Only the test's seam (the probe is a Tauri command); the pairing that
 * follows runs on the core's connection, pinned to this certificate's key, as in the app.
 */
export function nodeCertificateProbe(): CertificateProbe {
  return {
    probe(host, port) {
      return new Promise((resolve, reject) => {
        const socket = connect({ host, port, rejectUnauthorized: false, minVersion: "TLSv1.3", servername: undefined }, () => {
          const der = socket.getPeerCertificate(false).raw;
          socket.destroy();
          if (der === undefined || der.length === 0) reject(ConnectionError.handshakeFailed("probe: no certificate"));
          else resolve(new Uint8Array(der));
        });
        socket.setTimeout(10_000, () => {
          socket.destroy();
          reject(ConnectionError.unreachable("probe: no answer in 10 s"));
        });
        socket.on("error", (e) => reject(ConnectionError.unreachable(e.message)));
      });
    },
  };
}

/** One frame through the transport: sent (`out`) or received (`in`) on one connection. */
export interface CapturedFrame {
  readonly engineId: EngineId;
  readonly direction: "out" | "in";
  readonly data: Uint8Array;
  readonly at: number;
}

/**
 * The core's transport, keeping every frame of every connection, both ways: the frames the PIN must never be in, and
 * the `pairing.close` the window must send once.
 */
export class CapturingTransport implements EngineTransport {
  readonly frames: CapturedFrame[] = [];
  private readonly inner: EngineTransport;

  constructor(inner: EngineTransport) {
    this.inner = inner;
  }

  /** What each frame sent on connections whose id passes `which` is, in order: its `type`, or the method of an `rpc`. */
  sentTypes(which: (engineId: EngineId) => boolean = () => true): string[] {
    return this.frames
      .filter((f) => f.direction === "out" && which(f.engineId))
      .map((f) => {
        const decoded = decodeFrame(f.data);
        if (!decoded.ok) return "?";
        const message = decoded.frame.message;
        return message.type === "rpc" ? message.method : frameType(decoded.frame);
      });
  }

  /** When the first frame sent on a connection whose id passes `which`, at or after `since`, was `type` (as {@link sentTypes}). */
  firstSentAt(type: string, which: (engineId: EngineId) => boolean, since: number): number | undefined {
    const types = this.sentTypes(() => true);
    const sent = this.frames.filter((f) => f.direction === "out");
    const index = sent.findIndex((f, i) => f.at >= since && which(f.engineId) && types[i] === type);
    return index < 0 ? undefined : sent[index]!.at;
  }

  private readonly logical = new Map<string,string>();

  open(engineId: EngineId, target: TransportTarget, options: OpenOptions): Promise<void> {
    const id = target.kind === "candidate" ? target.engineId : engineId;
    this.logical.set(engineId, id);
    return this.inner.open(engineId, target, {
      ...options,
      onEvent: (event) => {
        if (event.type === "closed") this.logical.delete(engineId);
        if (event.type === "frame") this.frames.push({ engineId: id, direction: "in", data: event.data.slice(), at: Date.now() });
        options.onEvent(event);
      },
    });
  }

  send(engineId: EngineId, frame: Uint8Array): Promise<void> {
    this.frames.push({ engineId: this.logical.get(engineId) ?? engineId, direction: "out", data: frame.slice(), at: Date.now() });
    return this.inner.send(engineId, frame);
  }

  close(engineId: EngineId): Promise<boolean> {
    return this.inner.close(engineId);
  }

  peerCertificates(engineId: EngineId): Promise<PeerCertificates> {
    return this.inner.peerCertificates(engineId);
  }

  clientIdentitySpki(): Promise<string> {
    return this.inner.clientIdentitySpki();
  }

  clientCertificateSha256(): Promise<string> {
    return this.inner.clientCertificateSha256();
  }

  tunnelForward(engineId: EngineId, port: number | null, handle?: CandidateHandle): Promise<void> {
    return this.inner.tunnelForward(engineId, port, handle);
  }
}

/** Whether `needle` occurs in `haystack`. */
export function containsBytes(haystack: Uint8Array, needle: Uint8Array): boolean {
  outer: for (let i = 0; i + needle.length <= haystack.length; i += 1) {
    for (let j = 0; j < needle.length; j += 1) if (haystack[i + j] !== needle[j]) continue outer;
    return true;
  }
  return false;
}

/**
 * Where a PIN could be in a frame: its digits as text, as MessagePack and JSON strings carry them (a PIN is a string in
 * KoeWire, never a number), and the same digits as UTF-16, as a careless copy of a JS string would.
 */
export function pinEncodings(pin: string): Uint8Array[] {
  const text = new TextEncoder().encode(pin);
  const utf16 = new Uint8Array(pin.length * 2);
  for (let i = 0; i < pin.length; i += 1) utf16[i * 2] = pin.charCodeAt(i);
  return [text, utf16];
}

/** The result of one `koecode client …` run as a phone. */
export interface CliResult {
  readonly code: number;
  readonly stdout: string;
  readonly stderr: string;
}

/**
 * A phone made of `koecode client`: its own configuration folder (its identity and paired engines) and HOME, both
 * temporary, so it is a client of its own and never the user's.
 */
export class CliPhone {
  readonly dir: string;
  private readonly koecode: string;
  private readonly deviceName: string;

  constructor(bin: string, deviceName: string) {
    this.koecode = join(bin, "koecode");
    this.deviceName = deviceName;
    this.dir = mkdtempSync(join(tmpdir(), "koe-e5-phone-"));
  }

  /** `koecode client pair <link>`. */
  pairLink(link: string): Promise<CliResult> {
    return this.run("pair", link, "--json");
  }

  /** `koecode client pair --host <host:port> --pin <pin>`. */
  pairPin(host: string, port: number, pin: string): Promise<CliResult> {
    return this.run("pair", "--host", `${host}:${port}`, "--pin", pin, "--json");
  }

  run(...args: string[]): Promise<CliResult> {
    const env = { ...process.env, HOME: this.dir, KOECODE_CLIENT_DIR: join(this.dir, "client") };
    const full = ["client", ...args, "--config-dir", join(this.dir, "client"), "--device-name", this.deviceName];
    return new Promise((resolve) => {
      execFile(this.koecode, full, { env, timeout: 60_000 }, (error, stdout, stderr) => {
        const code = error === null ? 0 : typeof error.code === "number" ? error.code : 1;
        resolve({ code, stdout, stderr });
      });
    });
  }

  cleanup(): void {
    rmSync(this.dir, { recursive: true, force: true });
  }
}

/** Waits until `check` passes, up to `ms`; then fails with its last error. */
export async function eventually(check: () => void | Promise<void>, ms: number, stepMs = 50): Promise<void> {
  const deadline = Date.now() + ms;
  for (;;) {
    try {
      await check();
      return;
    } catch (e) {
      if (Date.now() > deadline) throw e;
    }
    await new Promise((r) => setTimeout(r, stepMs));
  }
}
