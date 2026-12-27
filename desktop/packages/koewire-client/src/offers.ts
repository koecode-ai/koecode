/*
 * Whether an engine has a method: every one, but the few that need a capability. The capability a method needs is its descriptor's
 * (`x-capability`, generated in koewire); no capability is written by hand.
 */
import { type AnyRpcMethod, type Capability, rpcMethodByName } from "@koecode/koewire";

/** A method by its descriptor or its wire name. */
export type MethodRef = string | AnyRpcMethod;

/** What an engine said about itself that decides which methods it has. */
export interface OfferedMethods {
  /** What it announced (`welcome.capabilities`). */
  readonly capabilities: ReadonlySet<Capability>;
}

/** Whether the engine has `method`: it announced the capability the method needs. */
export function offers(engine: OfferedMethods, method: MethodRef): boolean {
  // A name the schema does not have needs no capability.
  const { capability } = (typeof method === "string" ? rpcMethodByName(method) : method) ?? {};
  return capability === undefined || engine.capabilities.has(capability);
}
