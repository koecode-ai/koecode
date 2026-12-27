import { Channel, invoke } from "@tauri-apps/api/core";
import {
  type EngineId,
  type CandidateHandle,
  type TransportTarget,
  type EngineTransport,
  type OpenOptions,
  type PeerCertificates,
  TransportError,
  noticeEvent,
  peerCertificatesFromJson,
} from "./transport";

/** The plugin of the Rust core that carries the connections. */
export const CONNECTIONS_PLUGIN = "koe-connections";

/** The header of `send` with the engine's id. */
export const ENGINE_ID_HEADER = "koe-engine-id";

/** What a connection's `Channel` carries: a frame as a raw body, or a notice as JSON. */
export type ChannelMessage = ArrayBuffer | Uint8Array | Readonly<Record<string, unknown>>;

/** The part of Tauri's IPC the transport uses (the tests give their own). */
export interface TauriIpc {
  invoke<T>(
    command: string,
    args?: Record<string, unknown> | Uint8Array,
    options?: { headers: Record<string, string> },
  ): Promise<T>;
  /** A channel whose messages go to `onMessage`, to pass as a command's argument. */
  channel(onMessage: (message: ChannelMessage) => void): unknown;
}

const tauriIpc: TauriIpc = {
  invoke: (command, args, options) => invoke(command, args, options),
  channel: (onMessage) => new Channel<ChannelMessage>(onMessage),
};

/**
 * The transport of the app: the plugin `koe-connections` (crates/koe-connections/src/plugin.rs). Each
 * connection has its own `Channel`, which carries its frames as binary bodies and its `opened`/`closed`
 * notices as JSON, so the last frame and the close keep their order.
 */
export class TauriTransport implements EngineTransport {
  private readonly ipc: TauriIpc;

  constructor(ipc: TauriIpc = tauriIpc) {
    this.ipc = ipc;
  }

  async open(engineId: EngineId, target: TransportTarget, options: OpenOptions): Promise<void> {
    let closed = false;
    const onEvent = this.ipc.channel((message) => {
      // Nothing after `closed`, whatever the channel still holds.
      if (closed) return;
      if (message instanceof ArrayBuffer) return options.onEvent({ type: "frame", data: new Uint8Array(message) });
      if (message instanceof Uint8Array) return options.onEvent({ type: "frame", data: message });
      const event = noticeEvent(message);
      if (event === null) return;
      closed = event.type === "closed";
      options.onEvent(event);
    });
    await this.command<void>("open", {
      engineId,
      target,
      ...(options.headers === undefined ? {} : { headers: options.headers }),
      onEvent,
    });
  }

  async send(engineId: EngineId, frame: Uint8Array): Promise<void> {
    try {
      await this.ipc.invoke<void>(`plugin:${CONNECTIONS_PLUGIN}|send`, frame, {
        headers: { [ENGINE_ID_HEADER]: engineId },
      });
    } catch (e) {
      throw TransportError.from(e);
    }
  }

  close(engineId: EngineId): Promise<boolean> {
    return this.command<boolean>("close", { engineId });
  }

  directNetwork(engineId: EngineId): Promise<string | null> {
    return this.command("direct_network", { engineId });
  }

  async peerCertificates(engineId: EngineId): Promise<PeerCertificates> {
    return peerCertificatesFromJson(await this.command<unknown>("peer_certificates", { engineId }));
  }

  clientIdentitySpki(): Promise<string> {
    return this.command<string>("client_identity_spki");
  }

  clientCertificateSha256(): Promise<string> {
    return this.command<string>("client_certificate_sha256");
  }

  tunnelForward(engineId: EngineId, port: number | null, handle?: CandidateHandle): Promise<void> {
    return this.command<void>("tunnel_forward", { engineId, port, ...(handle === undefined ? {} : { handle }) });
  }

  private async command<T>(name: string, args?: Record<string, unknown>): Promise<T> {
    try {
      return await this.ipc.invoke<T>(`plugin:${CONNECTIONS_PLUGIN}|${name}`, args);
    } catch (e) {
      throw TransportError.from(e);
    }
  }
}
