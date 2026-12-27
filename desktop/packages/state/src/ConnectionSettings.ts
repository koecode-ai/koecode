import { CallError, type ProtocolSession, type ReadonlyState, type SettingsSnapshot, StateValue, call } from "@koe/koewire-client";
import { type Relay, type RpcErrorCode, RpcMethods as M } from "@koecode/koewire";
import type { EngineStore } from "./EngineStore";

export type ConnectionEdit =
  | { kind: "direct"; enabled: boolean }
  | { kind: "address"; additionalAddress: string }
  | { kind: "remote"; enabled: boolean }
  | { kind: "relay"; relay: Relay }
  | { kind: "rotate" };

export type SettingsFailure =
  | { kind: "busy" | "lost" }
  | { kind: "rejected"; code: RpcErrorCode | undefined };

export interface ConnectionSettingsState extends SettingsSnapshot {
  readonly online: boolean;
  readonly pending: ConnectionEdit["kind"] | null;
  readonly failure: SettingsFailure | null;
  readonly can: Readonly<Record<ConnectionEdit["kind"], boolean>>;
}

const disabled = { direct: false, address: false, remote: false, relay: false, rotate: false };
const initial: ConnectionSettingsState = {
  directRead: "unavailable", remoteRead: "unavailable", online: false,
  pending: null, failure: null, can: disabled,
};

/** Only the session's wire observer publishes values. A promise completing later never reapplies its answer. */
export class ConnectionSettings {
  private readonly current = new StateValue(initial);
  readonly state: ReadonlyState<ConnectionSettingsState> = this.current;
  private session: ProtocolSession | null = null;
  private identity?: string;
  private stops: (() => void)[] = [];
  private readonly store: EngineStore;

  constructor(store: EngineStore) {
    this.store = store;
  }

  attach(session: ProtocolSession): void {
    this.detach();
    const feed = session.settings;
    if (!feed || session.state.value.kind !== "open" || session !== this.store.link.session.value) return;
    if (this.identity !== session.host.engine.engineId) this.current.set(initial);
    this.identity = session.host.engine.engineId;
    this.session = session;
    const publish = () => {
      if (session === this.session) this.publish();
    };
    let { role } = this.store.state.value;
    this.stops = [
      feed.snapshot.subscribe(publish), session.state.subscribe(publish), this.store.link.session.subscribe(publish),
      this.store.state.subscribe(engine => {
        if (engine.role !== role) {
          ({ role } = engine);
          publish();
        }
      }),
    ];
    this.publish(null, null);
  }

  private publish(pending = this.current.value.pending, failure = this.current.value.failure): void {
    const session = this.session;
    if (!session?.settings) return;
    if (session.state.value.kind !== "open" || this.store.link.session.value !== session) return this.detach();
    const snapshot = session.settings.snapshot.value;
    const editable = session.host.authenticated && pending === null;
    const direct = editable && snapshot.directRead === "ready";
    const remote = editable && snapshot.remoteRead === "ready";
    const can = {
      direct, address: direct, remote, relay: remote && !snapshot.remote?.relayFixed,
      rotate: remote,
    };
    this.current.set({ ...this.current.value, ...snapshot, online: true, pending, failure, can });
  }

  detach(): void {
    for (const stop of this.stops) stop();
    this.stops = [];
    this.session = null;
    const old = this.current.value;
    if (old.online) this.current.set({ ...old, online: false, can: disabled, pending: null });
  }

  reload(): void {
    if (!this.state.value.pending) this.session?.settings?.reload();
  }

  /** Single flight, even across the two switches. Reject concurrent drafts instead of replaying them after a change. */
  async edit(edit: ConnectionEdit): Promise<SettingsFailure | null> {
    const session = this.session;
    const old = this.state.value;
    if (old.pending) return { kind: "busy" };
    if (!session || !old.can[edit.kind]) return { kind: "lost" };
    this.publish(edit.kind, null);
    let failure: SettingsFailure | null = null;
    try {
      if (session !== this.session) return { kind: "lost" };
      switch (edit.kind) {
        case "direct": await call(session, M.LocalNetworkSet, { enabled: edit.enabled }); break;
        case "address": await call(session, M.LocalNetworkSet, { additionalAddress: edit.additionalAddress }); break;
        case "remote": await call(session, M.RemoteSet, { enabled: edit.enabled, ...(edit.enabled && old.remote?.relay?.kind === "none" ? { relay: { kind: "koecode" as const } } : {}) }); break;
        case "relay": await call(session, M.RemoteSet, { relay: edit.relay }); break;
        case "rotate": await call(session, M.RemoteRotate, {}); break;
      }
    } catch (error) {
      if (error instanceof CallError && error.kind === "remote") {
        failure = { kind: "rejected", code: error.code };
      } else {
        failure = { kind: "lost" };
        if (session === this.session) session.settings?.reload();
      }
    }
    if (session === this.session) this.publish(null, failure);
    return failure;
  }
}
