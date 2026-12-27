import type { Capability, DeviceCapability } from "@koecode/koewire";
import { DeviceRpcDispatcher, type DeviceMethodHandler } from "./DeviceRpc";
import type { ClientDescription } from "./SessionContext";
import { LOCALHOST_TUNNEL } from "./tunnels";

/**
 * What a feature brings to the protocol (the protocol part of `Feature`, as plain data: no React here).
 * `capabilities` and `deviceCapabilities` go to every `hello`; `deviceMethods` are the engine's calls it
 * answers.
 */
export interface ProtocolContribution {
  /** The feature's id (`core`, `sessions`, `project`…). */
  readonly id: string;
  readonly capabilities?: readonly Capability[];
  readonly deviceCapabilities?: readonly DeviceCapability[];
  readonly deviceMethods?: readonly DeviceMethodHandler[];
}

/**
 * What the app announces by itself (`core`), whatever its features: the loopback tunnels of the core's connections
 * (`localhost_tunnel`).
 */
export const CORE_PROTOCOL: ProtocolContribution = Object.freeze({ id: "core", capabilities: Object.freeze([LOCALHOST_TUNNEL, "deflate"] as const) });

function distinct<T>(values: Iterable<T>): T[] {
  return [...new Set(values)];
}

/**
 * The capability registry: what every feature contributes, joined for the `hello` without
 * repeats and in the order the features come, plus `device_rpc` only when some feature answers a device
 * method.
 *
 * A device method registered twice, or two contributions with the same id, is an error that names it.
 */
export class ProtocolRegistry {
  /** `hello.capabilities`. */
  readonly capabilities: readonly Capability[];
  /** `hello.device_capabilities`. */
  readonly deviceCapabilities: readonly DeviceCapability[];
  /** Who answers the engines' calls: `deviceRpc.answer` is every connection's responder. */
  readonly deviceRpc: DeviceRpcDispatcher;

  constructor(contributions: Iterable<ProtocolContribution>) {
    const all = [...contributions];
    const ids = new Set<string>();
    for (const contribution of all) {
      if (ids.has(contribution.id)) throw new Error(`feature registered twice: ${contribution.id}`);
      ids.add(contribution.id);
    }
    this.deviceRpc = new DeviceRpcDispatcher(all.flatMap((c) => c.deviceMethods ?? []));
    const announced = all.flatMap((c) => c.capabilities ?? []).filter((capability) => capability !== "device_rpc");
    this.capabilities = Object.freeze(distinct(this.deviceRpc.isEmpty ? announced : [...announced, "device_rpc" as const]));
    this.deviceCapabilities = Object.freeze(distinct(all.flatMap((c) => c.deviceCapabilities ?? [])));
  }

  /** `client` with what the features announce: the description every connection's `hello` is made from. */
  describe(client: ClientDescription): ClientDescription {
    return { ...client, capabilities: this.capabilities, deviceCapabilities: this.deviceCapabilities };
  }
}
