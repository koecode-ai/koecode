import type { EngineId, ReadonlyState } from "@koe/koewire-client";
import { type CanCall, type ClientState, type EngineView, type HeldListKind, type SessionBellReason, type SessionRef, sessionBell } from "@koe/state";
import { TextsProvider } from "@koe/texts";
import type { Session } from "@koecode/koewire";
import { createContext, type ReactNode, useCallback, useContext, useEffect, useSyncExternalStore } from "react";
import type { App } from "./app";
import type { Composition } from "./composeApp";
import type { AppContext } from "./feature";
import type { NavigationState } from "./navigation";

const AppReactContext = createContext<App | null>(null);

/** Gives the app (and its texts) to every component below. The app's entry mounts one around `<Window/>`. */
export function AppProvider({ app, children }: { app: App; children?: ReactNode }) {
  return (
    <TextsProvider texts={app.texts}>
      <AppReactContext.Provider value={app}>{children}</AppReactContext.Provider>
    </TextsProvider>
  );
}

/** The composed app. Fails outside an {@link AppProvider}. */
export function useApp(): App {
  const app = useContext(AppReactContext);
  if (app === null) throw new Error("useApp needs an AppProvider above the component");
  return app;
}

/** The composed app, or null outside an {@link AppProvider} (a component that also lives alone, as in its tests). */
export function useAppIfAny(): App | null {
  return useContext(AppReactContext);
}

/** What a feature's `start` receives, for its components: `client`, `dispatcher`, `navigate`, `store`… */
export function useAppContext(): AppContext {
  return useApp().context;
}

export function useComposition(): Composition {
  return useApp().composition;
}

/** The current value of `state`; the component paints again when it changes. */
export function useStateValue<T>(state: ReadonlyState<T>): T {
  const subscribe = useCallback((changed: () => void) => state.subscribe(changed), [state]);
  const read = useCallback(() => state.value, [state]);
  return useSyncExternalStore(subscribe, read, read);
}

/** Every engine, combined. */
export function useClientState(): ClientState {
  return useStateValue(useApp().client.state);
}

/** One engine as the screens see it; undefined while it is not in the registry. */
export function useEngine(engineId: EngineId): EngineView | undefined {
  return useClientState().engine(engineId);
}

/** The session `ref` names, on its engine. */
export function useSession(ref: SessionRef | null | undefined): Session | undefined {
  const state = useClientState();
  return ref == null ? undefined : state.session(ref);
}

/** The bell of the row that stands for `sessions` (`sessionBell`): one session, a project's, or a folded engine's. */
export function useSessionBell(sessions: readonly SessionRef[]): SessionBellReason | null {
  return sessionBell(useClientState(), useStateValue(useApp().unseenFinishes.state), sessions);
}

/** Where the window is: the selected session, what Settings has over it, layouts. */
export function useNavigation(): NavigationState {
  return useStateValue(useApp().navigation.state);
}

/**
 * `canCall(engineId, method)`, read again whenever an engine's state changes. The screens ask this
 * instead of working out roles or capabilities.
 */
export function useCanCall(): CanCall {
  useClientState();
  return useApp().context.canCall;
}

/**
 * The list of `kind` for `key` on `engineId`: loaded when the component appears, kept by the
 * engine's events, released when it goes. Undefined until it arrives.
 */
export function useHeldList<Key, Params, Result, List>(engineId: EngineId, kind: HeldListKind<Key, Params, Result, List>, key: Key): List | undefined {
  const app = useApp();
  const state = useClientState();
  const keyText = kind.keyOf(key);
  useEffect(() => {
    void app.dispatcher.loadList(engineId, kind, key);
    return () => app.client.store(engineId)?.release(kind, key);
    // `keyText` stands for `key`: two keys that read the same are the same list.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, engineId, kind, keyText]);
  return state.held(engineId, kind as unknown as HeldListKind<Key, unknown, unknown, List>, key);
}
