import type { HeldListKind } from "@koe/state";
import { type EnginePowerParams, type EnginePowerResult, RpcMethods } from "@koecode/koewire";

/** Whether an engine's machine runs on battery (`engine.power`), as the Plan tab shows it. */
export interface EnginePower {
  readonly onBattery: boolean;
}

/** The engine's one power state: its key. */
export const ENGINE_POWER = "engine";

/**
 * An engine's power as a held list of its state: `engine.power`, kept by `engine.power_changed` (which the
 * engine sends while a client is connected). Loaded only while a launched plan is on screen.
 */
export const enginePowers: HeldListKind<typeof ENGINE_POWER, EnginePowerParams, EnginePowerResult, EnginePower> = {
  id: "organization.power",
  method: RpcMethods.EnginePower,
  keyOf: () => ENGINE_POWER,
  params: () => ({}),
  fromResult: (result) => ({ onBattery: result.onBattery }),
  reduce(power, frame) {
    const message = frame.message;
    if (message.type !== "engine.power_changed") return null;
    return message.onBattery === power.onBattery ? power : { onBattery: message.onBattery };
  },
};
