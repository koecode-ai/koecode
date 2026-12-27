import { type Frame, KoeValue, type LocalNetworkStatus, type RemoteStatus, RpcMethods as M } from "@koecode/koewire";
import { call, isOpen, type ProtocolSession, type RpcFields } from "../ProtocolSession";
import type { ForwardSource } from "./RemoteForwards";
import type { ConnectionLogger } from "../ConnectionLogger";
import type { EngineRegistry, EngineEntry } from "./EngineRegistry";
import { StateValue, type ReadonlyState } from "../observable";
import { engineRows } from "./EngineRoutes";

export type RemoteSettings = Pick<RemoteStatus, "enabled" | "state" | "reason" | "relay" | "relayFixed">;
export type SettingRead = "unavailable" | "loading" | "failed" | "ready";

export interface SettingsSnapshot {
  readonly direct?: LocalNetworkStatus;
  readonly remote?: RemoteSettings;
  readonly directRead: SettingRead;
  readonly remoteRead: SettingRead;
}

export interface SessionSettings {
  readonly snapshot: ReadonlyState<SettingsSnapshot>;
  reload(): void;
}

/** A single round. Only the adopted session attaches, before dispatching its buffered frames. */
export class RouteLearning {
  private readonly snapshot = new StateValue<SettingsSnapshot>({ directRead: "unavailable", remoteRead: "unavailable" });
  readonly settings: SessionSettings = { snapshot: this.snapshot, reload: () => this.reload() };
  private session?: ProtocolSession;
  private remote: ProtocolSession | null = null;
  private running = false;
  private remoteRevision = 0;
  private registration = 0;
  private readonly forwards: ForwardSource | undefined;
  private readonly logger: ConnectionLogger;
  private directRevision = 0;

  private readonly registry: EngineRegistry;
  private readonly engine: EngineEntry;
  private readonly persist: (write: Promise<unknown>) => Promise<void>;

  constructor(
    registry: EngineRegistry, engine: EngineEntry, persist: (write: Promise<unknown>) => Promise<void>,
    forwards: ForwardSource | undefined, logger: ConnectionLogger,
  ) {
    this.forwards = engine.kind === "remote" ? forwards : undefined;
    this.logger = logger;
    this.registry = registry;
    this.engine = engine;
    this.persist = persist;
  }

  attach(session: ProtocolSession): void {
    this.session = session;
    if (!isOpen(session)) return;
    this.remote = session;
    const stop = this.forwards?.onOwnChanged(() => this.refresh());
    const unsubscribe = session.state.subscribe(state => {
      if (state.kind !== "closed") return;
      this.remote = null;
      stop?.();
      unsubscribe();
    });
  }

  reload(): void {
    const session = this.session;
    if (!session || !isOpen(session)) return;
    if (this.snapshot.value.remoteRead !== "loading") {
      this.snapshot.set({ ...this.snapshot.value, remoteRead: "loading" });
      const read = call(session, M.RemoteStatus, {});
      const revision = this.remoteRevision;
      void read.catch(() => {
        if (revision === this.remoteRevision) this.snapshot.set({ ...this.snapshot.value, remoteRead: "failed" });
      });
      if (this.engine.kind === "own") this.forwardKey = read.then(r => r.status.forwardNodeKey, () => null);
    }
    if (this.snapshot.value.directRead !== "loading") {
      this.snapshot.set({ ...this.snapshot.value, directRead: "loading" });
      const read = call(session, M.LocalNetworkStatus, {});
      const revision = this.directRevision;
      void read.catch(() => {
        if (revision === this.directRevision) this.snapshot.set({ ...this.snapshot.value, directRead: "failed" });
      });
    }
  }

  // The legacy forward identity belongs to this local engine session.
  forwardKey?: Promise<string | null>;

  event(frame: Frame): void {
    const message = frame.message;
    if (this.remote && message.type === "remote.changed") void this.changed(message);
    if (this.session && message.type === "local_network.changed") void this.replace(message.status);
  }

  /** Capture the revision on send. Decode at receipt, before a following event or close can overtake the result. */
  onCall(method: string): ((fields: RpcFields) => Promise<void> | undefined) | undefined {
    if (this.remote && (method === M.RemoteStatus.name || method === M.RemoteSet.name || method === M.RemoteRotate.name)) {
      const read = method === M.RemoteStatus.name;
      const revision = ++this.remoteRevision;
      if (!read) ++this.registration;
      return fields => {
        if (read && revision !== this.remoteRevision) return;
        const descriptor = read ? M.RemoteStatus : method === M.RemoteSet.name ? M.RemoteSet : M.RemoteRotate;
        const { status } = descriptor.result.fromValue(KoeValue.obj(fields));
        return this.changed(status, read ? undefined : status.address);
      };
    }
    if (!this.session || (method !== M.LocalNetworkStatus.name && method !== M.LocalNetworkSet.name)) return;
    const read = method === M.LocalNetworkStatus.name;
    const revision = ++this.directRevision;
    return fields => {
      if (read && revision !== this.directRevision) return;
      const descriptor = read ? M.LocalNetworkStatus : M.LocalNetworkSet;
      return this.replace(descriptor.result.fromValue(KoeValue.obj(fields)).status);
    };
  }

  private changed(status: RemoteSettings, address?: string): Promise<void> | undefined {
    ++this.remoteRevision;
    const { state, enabled, relay, reason, relayFixed } = status;
    const remote = { state, enabled, ...(reason && { reason }), ...(relay && { relay }), ...(relayFixed !== undefined && { relayFixed }) };
    this.snapshot.set({ ...this.snapshot.value, remoteRead: "ready", remote });
    if (this.engine.kind === "own") return;
    // A clean shutdown also reports off while the relay remains configured.
    const removed = !enabled || relay?.kind === "none";
    this.running = !removed && state === "running";
    this.refresh();
    if (removed) return this.storeTunnel(null);
    if (address && (state === "starting" || this.running)) return this.storeTunnel(address);
    return;
  }

  private refresh(): void {
    const registration = ++this.registration;
    const remote = this.remote;
    if (!this.running || !this.forwards || !remote) return;
    const current = () => this.remote === remote && registration === this.registration;
    void this.forwards.forwardKey().then(async nodeKey => {
      if (!nodeKey || !current()) return;
      const { address } = await call(remote, M.RemoteTailcat, { nodeKey });
      if (current() && address) await this.storeTunnel(address);
    }).catch(() => {
      // Neither the address nor an engine error that might contain it belongs in the log.
      if (current()) this.logger("tailcat_address_failed", { engine_id: this.engine.id });
    });
  }

  private storeTunnel(address: string | null): Promise<void> {
    if (this.engine.kind === "own") return Promise.resolve();
    return this.persist(this.registry.setTailcat(this.engine.id, this.engine.spkiPin, address));
  }

  private replace(status: LocalNetworkStatus): Promise<void> | undefined {
    const previous = this.snapshot.value;
    let addresses = previous.direct?.addresses;
    if (status.addresses) {
      try {
        addresses = engineRows(status.addresses);
      } catch {
        if (previous.directRead === "loading") this.snapshot.set({ ...previous, directRead: "failed" });
        return;
      }
    }
    this.directRevision++;
    this.snapshot.set({ ...previous, directRead: "ready", direct: addresses ? { ...status, addresses } : status });
    if (this.engine.kind === "own") return;
    return this.persist(this.registry.replaceAddresses(this.engine.id, this.engine.spkiPin, status.addresses));
  }
}
