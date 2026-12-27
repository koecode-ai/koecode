/*
 * What the engines' screens work on beyond the app's context: the registry of engines, their connections, and the
 * pairing of remote engines over the same dialer and client description as every other connection. The app's
 * composition hands them over once, with `bindEngines`, when it builds them.
 */
import {
  type ClientDescription,
  type ConnectionLogger,
  type EngineConnections,
  type EngineRegistry,
  NO_LOGGER,
  type ReadonlyState,
  StateValue,
  type TransportDialer,
} from "@koe/koewire-client";
import { openUrl } from "@koe/platform";
import { useStateValue } from "@koe/shell";
import { ForgottenEngines } from "./engines/EngineList";
import { type IdentityStatus, identityStatus, replaceLostIdentity } from "./identity";
import { type CertificateProbe, tauriCertificateProbe } from "./pairing/CertificateProbe";
import { EnginePairing } from "./pairing/EnginePairing";

export interface EngineServicesOptions {
  readonly registry: EngineRegistry;
  readonly connections: EngineConnections;
  readonly dialer: TransportDialer;
  /** What the app tells every engine: the machine's name as `device_name`, and `client` `desktop_app`. */
  readonly client: () => ClientDescription;
  readonly logger?: ConnectionLogger;
  /** Reads an engine's certificate on first use; the crate's unless said (the tests' double). */
  readonly probe?: CertificateProbe;
  /** Reads where the client identity is and whether it can be read; the crate's unless said (the tests' double). */
  readonly identity?: () => Promise<IdentityStatus | null>;
  /** Makes another client identity in place of a lost one; the crate's unless said (the tests' double). */
  readonly replaceLostIdentity?: () => Promise<void>;
  /** Opens a page in the system's browser (an agent's install page); the platform's unless said (the tests' double). */
  readonly openUrl?: (url: string) => Promise<void>;
}

/** The registry, the connections and the pairing of the app. */
export class EngineServices {
  readonly registry: EngineRegistry;
  readonly connections: EngineConnections;
  readonly pairing: EnginePairing;
  readonly logger: ConnectionLogger;
  /** The engines that no longer recognize this computer, until paired again or removed. */
  readonly forgotten: ForgottenEngines;
  /** The client identity's status, read again on each call. */
  readonly identity: () => Promise<IdentityStatus | null>;
  /** Makes another client identity in place of a lost one. */
  readonly replaceLostIdentity: () => Promise<void>;
  /** Opens a page in the system's browser. */
  readonly openUrl: (url: string) => Promise<void>;

  constructor(o: EngineServicesOptions) {
    this.registry = o.registry;
    this.openUrl = o.openUrl ?? ((url) => openUrl(url));
    this.connections = o.connections;
    this.logger = o.logger ?? NO_LOGGER;
    this.forgotten = new ForgottenEngines(o.registry);
    this.identity = o.identity ?? (() => identityStatus());
    this.replaceLostIdentity = o.replaceLostIdentity ?? (() => replaceLostIdentity());
    this.pairing = new EnginePairing({
      registry: o.registry,
      dialer: o.dialer,
      probe: o.probe ?? tauriCertificateProbe(),
      client: o.client,
      logger: this.logger,
      // A link with a remote access address pairs through the own engine's forward when its hosts do not answer.
      forwards: o.connections.forwards,
      paths: o.connections.paths,
    });
  }
}

const bound = new StateValue<EngineServices | null>(null);

/** The services the composition bound; null before (or outside the app). */
export const engineServices: ReadonlyState<EngineServices | null> = bound;

/** Hands the app's registry and connections to the engines' screens. The function returned takes them back. */
export function bindEngines(options: EngineServicesOptions): () => void {
  const services = new EngineServices(options);
  bound.set(services);
  return () => {
    if (bound.value === services) bound.set(null);
    services.forgotten.dispose();
  };
}

/** The bound services, for a component; null while none are bound. */
export function useEngineServices(): EngineServices | null {
  return useStateValue(bound);
}
