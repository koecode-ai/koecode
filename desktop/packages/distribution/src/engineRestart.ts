import { type ConnectionLogger, OWN_ENGINE_ID } from "@koe/koewire-client";
import type { AppContext } from "@koe/shell";
import { RpcMethods } from "@koecode/koewire";
import { isEngineOlderThan } from "./engineVersions";

/**
 * Brings the engine of this computer to the version the app carries (the Mac's `restartIfOlderThanBundle`). Each
 * time it connects, its `engine.info` version is compared with the app's engine; when the running one is older,
 * it is asked `engine.restart_when_idle` without `force` (it restarts when no turn runs, into the binary its unit
 * runs, which an update just replaced), once per pair of versions while the app runs, and only when
 * `canCall` allows it. A request that never reached the engine may be asked again on the next connection.
 *
 * What it returns stops it.
 */
export function restartOlderOwnEngine(
  app: Pick<AppContext, "client" | "dispatcher" | "canCall">,
  bundledVersion: () => Promise<{ version: string; build?: number } | null>,
  log: ConnectionLogger = () => {},
): () => void {
  const asked = new Set<string>();
  let connected = false;
  let stopped = false;

  const check = async (): Promise<void> => {
    const bundle = await bundledVersion();
    if (stopped || bundle === null) return;
    const info = await app.dispatcher.request(OWN_ENGINE_ID, RpcMethods.EngineInfo, {});
    if (stopped || info.kind !== "done") return;
    const running = info.value.engine.engineVersion;
    const build = info.value.engine.engineBuild;
    if (!isEngineOlderThan(running, bundle.version, build, bundle.build)) return;
    if (!app.canCall(OWN_ENGINE_ID, RpcMethods.EngineRestartWhenIdle.name)) return;
    const pair = JSON.stringify([running, build, bundle]);
    if (asked.has(pair)) return;
    asked.add(pair);
    log("own_engine_restart_when_idle", { engine: running, bundle: bundle.version });
    const result = await app.dispatcher.request(OWN_ENGINE_ID, RpcMethods.EngineRestartWhenIdle, {});
    if (result.kind === "done") return;
    log("own_engine_restart_when_idle_failed", { result: result.kind, ...(result.kind === "failed" ? { error: result.error.kind } : {}) });
    // Never sent: the next connection may ask again.
    if (result.kind === "not_connected" || (result.kind === "failed" && result.error.kind === "disconnected")) asked.delete(pair);
  };

  const seen = (isConnected: boolean): void => {
    if (isConnected && !connected) void check();
    connected = isConnected;
  };
  seen(app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true);
  const stop = app.client.state.subscribe((state) => seen(state.engine(OWN_ENGINE_ID)?.isConnected === true));
  return () => {
    stopped = true;
    stop();
  };
}
