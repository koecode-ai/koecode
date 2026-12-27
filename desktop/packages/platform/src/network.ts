import { type PlatformIpc, tauriPlatformIpc } from "./ipc";

interface NetworkClient {
  networkChanged(affected?: (id: string) => boolean): void;
  wakeUpAll(): void;
  suspend(): void;
  resume(): void;
}

/** Install before the first dial. Only a frozen page suspends work. A tray window can still need sessions. */
export async function followNetwork(client: NetworkClient, ipc: PlatformIpc = tauriPlatformIpc): Promise<() => void> {
  let active = true;
  const changed = (payload: unknown) => {
    if (!active) return;
    const { direct, fallback } = payload as { direct: Record<string, boolean>; fallback: boolean };
    client.networkChanged(id => Object.hasOwn(direct, id) ? direct[id]! : fallback);
  };
  const online = () => client.wakeUpAll();
  const freeze = () => client.suspend();
  const resume = () => client.resume();
  const hide = (event: PageTransitionEvent) => { if (event.persisted) freeze(); };
  const show = (event: PageTransitionEvent) => { if (event.persisted) resume(); };
  const unlisten = await ipc.listen("koe-platform:network-changed", changed).catch(() => () => {});
  if (typeof window !== "undefined") {
    window.addEventListener("online", online);
    window.addEventListener("pagehide", hide);
    window.addEventListener("pageshow", show);
    document.addEventListener("freeze", freeze);
    document.addEventListener("resume", resume);
  }
  return () => {
    active = false;
    unlisten();
    if (typeof window === "undefined") return;
    window.removeEventListener("online", online);
    window.removeEventListener("pagehide", hide);
    window.removeEventListener("pageshow", show);
    document.removeEventListener("freeze", freeze);
    document.removeEventListener("resume", resume);
  };
}
