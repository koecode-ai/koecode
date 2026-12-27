import { OWN_ENGINE_ID } from "@koe/koewire-client";
import type { EngineView } from "@koe/state";
import type { Translate } from "@koe/texts";
import type { SymbolName } from "./icons/symbols";

/** An engine's name as the window shows it: the registry's; the own engine without one is «Este equipo». */
export function engineName(engine: Pick<EngineView, "engineId" | "name" | "kind">, t: Translate): string {
  if (engine.name !== undefined && engine.name !== "") return engine.name;
  return isOwnEngine(engine) ? t("engines_this_computer") : engine.engineId;
}

/**
 * The symbol of the computer an engine runs on, as the Mac's `EngineMachine` draws it beside the engine's name: for
 * the own engine, a laptop or a desktop as the engine says (`EngineInfo.machine`; a desktop while it has not said);
 * a server for a remote one. It tells the own engine apart even from a remote engine with the same name (this
 * computer paired as a remote engine too).
 */
export function engineSymbol(engine: Pick<EngineView, "engineId" | "kind" | "state">): SymbolName {
  if (!isOwnEngine(engine)) return "server.rack";
  return engine.state.machine === "laptop" ? "laptopcomputer" : "desktopcomputer";
}

/** Whether `engine` is the one of this computer. */
export function isOwnEngine(engine: Pick<EngineView, "engineId" | "kind">): boolean {
  return engine.kind === "own" || engine.engineId === OWN_ENGINE_ID;
}
