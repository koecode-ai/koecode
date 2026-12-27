import type { ClientStore, EngineState, EngineStore } from "@koe/state";

/**
 * Tells `gone` which sessions will not come back, for what is kept of each: those their engine no longer lists (once
 * its list is loaded) and those of an engine unpaired. An engine hidden or without connection keeps its own.
 */
export function onSessionsGone(client: ClientStore, gone: (isGone: (engineId: string, sessionId: string) => boolean) => void): void {
  const followed = new Map<EngineStore, () => void>();
  const listed = (state: EngineState) => {
    if (state.sessionsLoaded) gone((engineId, sessionId) => engineId === state.engineId && !state.sessions.has(sessionId));
  };
  const follow = (stores: readonly EngineStore[]) => {
    for (const [store, stop] of [...followed]) if (!stores.includes(store)) {
      stop();
      followed.delete(store);
    }
    for (const store of stores) if (!followed.has(store)) {
      followed.set(store, store.state.subscribe(listed));
      listed(store.state.value);
    }
  };
  follow(client.engineStores.value);
  client.engineStores.subscribe(follow);
  client.forgotten.subscribe((unpaired) => gone((engineId) => engineId === unpaired));
}
