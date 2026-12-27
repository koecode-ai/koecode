import type { CandidateHandle, EngineId, TransportTarget, EngineTransport, OpenOptions, PeerCertificates } from "@koe/koewire-client";
import { TransportError } from "@koe/koewire-client";

/**
 * A transport whose network a test can cut, one engine at a time, around a real one (the bridge to the
 * Rust core): {@link cut} asks the core to close the engine's connection, as a network that drops it, and
 * every `open` of that engine then fails as an unreachable host until {@link restore}. The engine keeps
 * running meanwhile, so another client can change it while the app is away.
 *
 * Only the test's seam: the app's code above it (`TransportDialer`, `HostConnection`, the stores) is the
 * one the app runs.
 */
export class CuttableTransport implements EngineTransport {
  private readonly inner: EngineTransport;
  private readonly candidates = new Map<EngineId, EngineId>();
  private readonly cuts = new Set<EngineId>();

  constructor(inner: EngineTransport) {
    this.inner = inner;
  }

  /** Cuts engine `engineId` off: its connection is closed by the core and it cannot be opened again until {@link restore}. */
  async cut(engineId: EngineId): Promise<void> {
    this.cuts.add(engineId);
    const closing = [this.inner.close(engineId)];
    for (const [handle, id] of this.candidates) {
      if (id === engineId) closing.push(this.inner.close(handle));
    }
    await Promise.all(closing);
  }

  /** Only keeps engine `engineId` from opening (its connection, if any, stays). */
  block(engineId: EngineId): void {
    this.cuts.add(engineId);
  }

  /** The network is back for engine `engineId`. */
  restore(engineId: EngineId): void {
    this.cuts.delete(engineId);
  }

  open(engineId: EngineId, target: TransportTarget, options: OpenOptions): Promise<void> {
    if (this.cuts.has(target.kind === "candidate" ? target.engineId : engineId)) {
      return Promise.reject(new TransportError("transport", `the test cut ${engineId} off the network`));
    }
    if (target.kind !== "candidate") return this.inner.open(engineId, target, options);
    this.candidates.set(engineId, target.engineId);
    return this.inner.open(engineId, target, {
      ...options,
      onEvent: (event) => {
        if (event.type === "closed") this.candidates.delete(engineId);
        options.onEvent(event);
      },
    }).catch((error: unknown) => {
      this.candidates.delete(engineId);
      throw error;
    });
  }

  send(engineId: EngineId, frame: Uint8Array): Promise<void> {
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
