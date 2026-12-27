import { type EngineSocket, FramePipe } from "@koe/testing";
import {
  type AuthStatus,
  type Capability,
  type EngineInfo,
  type Frame,
  type Hello,
  type Message,
  type Rpc,
  type RpcMethod,
  type Welcome,
  base64Decode,
  decodeFrame,
  encodeFrame,
  frameOf,
  rpcParams,
} from "@koecode/koewire";
import { expect } from "vitest";
import {
  type ClientDescription,
  type EngineTarget,
  type FrameChannel,
  type PairedEngineInput,
  KoeWireSession,
  type SessionContext,
  SessionContinuity,
  type SessionMode,
  TransportDialer,
} from "../src/index";

function base64Bytes(text: string): Uint8Array {
  const bytes = base64Decode(text);
  if (bytes === undefined) throw new Error("not base64");
  return bytes;
}

/** The app as the tests describe it to every engine (Android's `CLIENT`). */
export const CLIENT: ClientDescription = {
  deviceName: "dev-laptop",
  appVersion: "0.1.0",
  osVersion: "Ubuntu 24.04",
  deviceModel: "ThinkPad X1",
};

export const ENGINE: EngineInfo = {
  engineId: "5d1c9a2e-7b3f-8c4d-9e5f-0a1b2c3d4e5f",
  engineName: "dev-box",
  kind: "linux",
  os: "linux",
  arch: "amd64",
  engineVersion: "0.4.0",
};

/** The largest frame either side may send, as the engine's `welcome.max_frame_bytes`. */
export const MAX_FRAME_BYTES = 1 << 20;

export function authStatus(authenticated = true, version = 5): AuthStatus {
  return {
    type: "auth_status",
    authenticated,
    ...(authenticated ? {} : { reason: "pairing_required" as const }),
    protocolVersion: version,
    minProtocolVersion: 5,
    appVersion: "0.4.0",
    hostname: "dev-box",
    engine: ENGINE,
  };
}

export function welcome(o: { authenticated?: boolean; lastSeq?: number; capabilities?: readonly Capability[]; bootId?: string } = {}): Welcome {
  const authenticated = o.authenticated ?? true;
  return {
    type: "welcome",
    protocolVersion: 5,
    authenticated,
    engine: ENGINE,
    clientId: "c-1",
    ...(authenticated ? { deviceId: "9f8e7d6c-5b4a-4321-9876-0fedcba98765" } : {}),
    capabilities: o.capabilities ?? [],
    maxFrameBytes: MAX_FRAME_BYTES,
    lastSeq: o.lastSeq ?? 0,
    ...(o.bootId === undefined ? {} : { bootId: o.bootId }),
  };
}

/** A continuity whose clock follows the test's (fake) time. */
export function continuityOnTestClock(): SessionContinuity {
  return new SessionContinuity({ clock: () => Date.now() });
}

/** A {@link SessionContext} for a session of the tests. */
export function sessionContext(
  o: { mode?: SessionMode; continuity?: SessionContinuity; client?: ClientDescription; engineId?: string; deviceRpc?: SessionContext["deviceRpc"] } = {},
): SessionContext {
  return {
    client: o.client ?? CLIENT,
    mode: o.mode ?? "paired",
    continuity: o.continuity ?? continuityOnTestClock(),
    ...(o.engineId === undefined ? {} : { engineId: o.engineId }),
    ...(o.deviceRpc === undefined ? {} : { deviceRpc: o.deviceRpc }),
  };
}

const SOCKET: EngineTarget = { kind: "unix", path: "/tmp/koe-test.sock" };

/**
 * One connection in memory, as Android's `FramePipe` of the protocol tests: {@link client} is the app's
 * {@link FrameChannel} (over the in-memory transport of `@koe/testing` and a {@link TransportDialer}),
 * the rest is the engine's end, driven by the test frame by frame.
 */
export class TestPipe {
  readonly transport = new FramePipe();
  readonly dialer = new TransportDialer(this.transport);
  private socket: EngineSocket | null = null;
  private readonly fromClient: Uint8Array[] = [];
  private waiting: (() => void) | null = null;
  private closedFlag = false;

  /** `first`: the frame the engine sends as soon as the connection opens (`auth_status`, unless null). */
  constructor(first: Message | null = authStatus()) {
    this.transport.listen(SOCKET, {
      accept: (socket) => {
        this.socket = socket;
        socket.onFrame = (frame) => {
          this.fromClient.push(frame);
          this.wake();
        };
        socket.onClosed = () => {
          this.closedFlag = true;
          this.wake();
        };
        if (first !== null) socket.send(encodeFrame(frameOf(first)));
      },
    });
  }

  /** Whether either end closed. */
  get isClosed(): boolean {
    return this.closedFlag;
  }

  /** The app's end: dials the connection (once per pipe). */
  client(): Promise<FrameChannel> {
    return this.dialer.dial("e1", SOCKET);
  }

  /** The engine sends raw bytes. */
  sendBytes(bytes: Uint8Array): void {
    if (this.socket === null) throw new Error("TestPipe: not connected");
    this.socket.send(bytes);
  }

  /** The engine sends a KoeWire message, with `seq` when it is an event. */
  send(message: Message, seq?: number): void {
    this.sendBytes(encodeFrame(frameOf(message, seq)));
  }

  /** The next KoeWire frame the app sent. */
  async receive(): Promise<Frame> {
    while (this.fromClient.length === 0) {
      if (this.closedFlag) throw new Error("TestPipe: closed");
      await new Promise<void>((resolve) => {
        this.waiting = resolve;
      });
    }
    return decoded(this.fromClient.shift()!);
  }

  /** The next message the app sent, which must be of `type`. */
  async receiveMessage<T extends Message["type"]>(type: T): Promise<Extract<Message, { type: T }>> {
    const message = (await this.receive()).message;
    expect(message.type).toBe(type);
    return message as Extract<Message, { type: T }>;
  }

  /** The next frame the app sent, if one is already there (after what is on its way arrived). */
  async poll(): Promise<Frame | null> {
    await this.transport.settle();
    const next = this.fromClient.shift();
    return next === undefined ? null : decoded(next);
  }

  /** The engine's end drops the connection. */
  close(): void {
    if (this.closedFlag) return;
    this.closedFlag = true;
    this.socket?.drop("closed");
    this.wake();
  }

  /** The engine's side of the handshake: reads `hello`, answers `welcome`; returns the hello. */
  async acceptHello(answer: Welcome = welcome()): Promise<Hello> {
    const hello = await this.receiveMessage("hello");
    this.send(answer);
    return hello;
  }

  /** What is on its way arrives, and who hears it reacts (Android's `runCurrent`). */
  settle(): Promise<void> {
    return this.transport.settle();
  }

  private wake(): void {
    const waiting = this.waiting;
    this.waiting = null;
    waiting?.();
  }
}

function decoded(bytes: Uint8Array): Frame {
  const result = decodeFrame(bytes);
  if (!result.ok) throw result.error;
  return result.frame;
}

/** Opens a session over `pipe`, whose engine sends `auth_status` and answers the `hello` with `welcome`. */
export async function open(pipe: TestPipe, context: SessionContext = sessionContext(), answer: Welcome = welcome()): Promise<KoeWireSession> {
  const engine = pipe.acceptHello(answer);
  const session = await KoeWireSession.open(await pipe.client(), context);
  await engine;
  return session;
}

/** The typed params of a call the app sent. */
export function paramsOf<P>(rpc: Rpc, method: RpcMethod<P, unknown>): P {
  const read = rpcParams(rpc, method);
  if (!read.ok) throw read.error;
  return read.value;
}

/** The value a promise rejects with (fails when it resolves). */
export async function failure(promise: Promise<unknown>): Promise<unknown> {
  try {
    await promise;
  } catch (e) {
    return e;
  }
  throw new Error("expected a rejection");
}

/** A paired engine for the tests (Android's `pairedEngine`). */
export function pairedEngineInput(o: Partial<PairedEngineInput> & { pin?: string } = {}): PairedEngineInput {
  const { pin, ...rest } = o;
  return {
    id: "engine-1",
    name: "dev-box",
    hosts: ["192.168.1.10"],
    port: 8765,
    spkiPin: pin ?? "ab".repeat(32),
    deviceId: "device-1",
    addedAt: 1_000,
    ...rest,
  };
}

/** A self-signed P-256 certificate, in DER, and the SHA-256 of its SPKI (by openssl). */
export const ENGINE_CERTIFICATE = base64Bytes(
  "MIIBaDCCAQ6gAwIBAgIUKlPshuwunNvWBDpbbGa11m01f1UwCgYIKoZIzj0EAwIwGTEXMBUGA1UEAwwOS29lQ29kZS1lbmdpbmUwIBcNMjYxMTE2MTE0NTMyWhgPMjEyNjEwMjMxMTQ1MzJaMBkxFzAVBgNVBAMMDktvZUNvZGUtZW5naW5lMFkwEwYHKoZIzj0CAQYIKoZIzj0DAQcDQgAEuucDwcP+VkRskRiVGmufsG2qNw4IAsM/wyWic3QGEdwFfiJF02aEaVeBg5MtJqVrA9EU/Zep35GmWHCWbvF7C6MyMDAwHQYDVR0OBBYEFLqmtG25Ax5rwQ+qCP1ZgeTTJaV5MA8GA1UdEwEB/wQFMAMBAf8wCgYIKoZIzj0EAwIDSAAwRQIhANi9burK4bBgWQxGPn7ZBTZ5bQajaaC3PcyLd5xLDNkgAiBFBAytpsHtFjsD3f+1axcu1g19XKccbUUK4KuOmOJ2Eg==",
);
export const ENGINE_SPKI = "dc7032d77d4e5f3d739a08f0251a69660f11843c77e445ac86bf28a38b56ca15";

/** Another certificate (CN=KoeCode-other): a machine in the middle's. */
export const OTHER_CERTIFICATE = base64Bytes(
  "MIIBZjCCAQygAwIBAgIUDbUvk/GHX71s+B2HsNP918uzFUYwCgYIKoZIzj0EAwIwGDEWMBQGA1UEAwwNS29lQ29kZS1vdGhlcjAgFw0yNjExMTYxMTQ1MzJaGA8yMTI2MTAyMzExNDUzMlowGDEWMBQGA1UEAwwNS29lQ29kZS1vdGhlcjBZMBMGByqGSM49AgEGCCqGSM49AwEHA0IABFrXW2u1CxUZ65xF7a43i14O2FOVg4e49i40yy9pALKJmkKmzeIEHuDmMNQaEQR31aCRW3gCFFwoWnU6z5LstLyjMjAwMB0GA1UdDgQWBBSE9TSW6+ocRjLxveDxD4kf1sPPDzAPBgNVHRMBAf8EBTADAQH/MAoGCCqGSM49BAMCA0gAMEUCIQDZARSE238cYjDCpSkzDTidlNgRzJW+TcQwWn+dNDO7cwIgFQe7w4Aiy6JXWydvDL4EyM3mF7YiBhuqA9Q+SnggA7A=",
);
export const OTHER_SPKI = "2ea4ebc0fcbdd7e8fa673975c5a170e4a8765e8f389c5e90b0bd2d166b157303";

/** A seeded generator of numbers in [0, 1) (mulberry32), as Kotlin's `Random(seed)` in the original. */
export function seeded(seed: number): () => number {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}
