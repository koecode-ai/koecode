// The app as main.tsx composes it: the core's services are doubles, the engine of this
// computer is the TS double behind the frame pipe, on the socket its supervisor gives.
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { FakeNotificationSystem } from "@koe/platform";
import { AppProvider, type EngineSupervisor, type MenuGroup, type OwnEngineStatus, Window, mainMenuModel, notificationPreferencesOf } from "@koe/shell";
import { FakeEngine, FramePipe, KoeWireFixtures } from "@koe/testing";
import { act, cleanup, fireEvent, render, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { FakeCore, proofFor } from "../../packages/account/test/fakeCore";
import { FakePlatformIpc } from "../../packages/platform/test/fakeIpc";
import { type Booted, bootApp } from "../src/boot";
import { features } from "../src/features";

const SOCKET = "/tmp/koe-test/koecode.sock";
const P1 = "11111111-1111-4111-8111-111111111111";
const S1 = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa";

class StartingSupervisor implements EngineSupervisor {
  ensured = 0;
  status(): Promise<OwnEngineStatus> {
    return Promise.resolve({ state: "started", pid: 7, socket: SOCKET });
  }
  ensure(): Promise<OwnEngineStatus> {
    this.ensured++;
    return this.status();
  }
  emit = (_next: OwnEngineStatus): void => {};
  onChange(listener: (next: OwnEngineStatus) => void): () => void {
    this.emit = listener;
    return () => { this.emit = () => {}; };
  }
}

let booted: Booted | null = null;
afterEach(() => {
  cleanup();
  booted?.stop();
  booted = null;
});

function profile(shell: string): FakePlatformIpc {
  const platform = new FakePlatformIpc();
  platform.roots.data.set("store/shell.json", new TextEncoder().encode(shell));
  return platform;
}

async function boot(platform = new FakePlatformIpc(), account = new FakeCore()) {
  const pipe = new FramePipe();
  const engine = new FakeEngine({
    name: "este-equipo",
    projects: [{ ...KoeWireFixtures.project(P1, { name: "koecode app" }), icon: "folder.fill" }],
    sessions: [KoeWireFixtures.session(S1, { name: "app main", projectId: P1 })],
  });
  const stopListening = pipe.listen({ kind: "unix", path: SOCKET }, engine);
  const supervisor = new StartingSupervisor();
  const notifications = new FakeNotificationSystem();
  const menus: MenuGroup[][] = [];
  const exits = { count: 0 };
  booted = await bootApp(features({ screenshot: true }), {
    transport: pipe,
    supervisor,
    platform,
    account,
    notifications,
    menu: { setAppMenu: async (groups) => void menus.push([...groups]) },
    exit: () => void exits.count++,
    appVersion: "0.0.0-test",
    logger: () => {},
  });
  const app = booted;
  const view = render(
    <AppProvider app={app.app}>
      <Window />
    </AppProvider>,
  );
  const settle = () =>
    act(async () => {
      for (let i = 0; i < 5; i++) await pipe.settle();
    });
  await settle();
  return { pipe, engine, stopListening, supervisor, notifications, menus, exits, platform, view, settle, booted: app };
}

describe("the app's composition", () => {
  it("keeps local startup failure through another start until authenticated", async () => {
    const r = await boot();
    const snapshot = () => r.booted.app.client.state.value.engine(OWN_ENGINE_ID)!.snapshot;
    expect(snapshot().history?.path).toEqual({ transport: "unix" });
    act(() => r.supervisor.emit({ state: "error", reason: { kind: "exited", message: "opaque" } }));
    const failed = snapshot().presentation;
    expect(failed).toEqual({ state: "failed", key: "local_start_failed", autoRetry: false });
    r.stopListening();
    const changes = new Set([failed]);
    const stop = r.booted.app.client.state.subscribe((state) => {
      const own = state.engine(OWN_ENGINE_ID);
      if (own) changes.add(own.snapshot.presentation);
    });
    act(() => r.supervisor.emit({ state: "starting", socket: SOCKET }));
    await r.settle();
    expect(snapshot().presentation).toBe(failed);
    r.pipe.listen({ kind: "unix", path: SOCKET }, r.engine);
    act(() => r.supervisor.emit({ state: "started", socket: SOCKET }));
    await r.settle();
    stop();
    expect(snapshot().presentation.state).toBe("connected");
    expect([...changes]).toEqual([failed, { state: "connected" }]);
  });

  it("opens on the welcome with an empty profile, in the system's language, and then on the window with the own engine", async () => {
    const r = await boot();
    // The language came from the core (es), and the welcome from the empty profile.
    const dialog = within(r.view.getByRole("dialog", { name: "Te damos la bienvenida a KoeCode" }));
    fireEvent.click(dialog.getByRole("button", { name: "Empezar" }));
    // The empty profile has no voice models. Skip the trial and finish setup.
    for (const name of ["Siguiente", "Saltar", "Siguiente", "Empezar"]) {
      fireEvent.click(dialog.getByRole("button", { name }));
    }
    await r.settle();

    // The supervisor was asked once and its socket dialled: the own engine's projects are in the sidebar.
    expect(r.supervisor.ensured).toBe(1);
    expect(r.view.getByText("koecode app")).toBeTruthy();
    expect(r.booted.app.client.state.value.engine(OWN_ENGINE_ID)?.status).toBe("connected");
    // The project's badge: the monogram of «koecode app».
    expect(r.view.container.querySelector(".koe-badge-monogram")?.textContent).toBe("KA");

    // The hello carries the device's name, the app's version and the shell's capabilities: the one hello, so the loopback
    // tunnels' too, also to the own engine.
    const hello = r.engine.connection.received[0]?.message as unknown as {
      type: string;
      client: { kind: string; deviceName: string; appVersion: string };
      capabilities: string[];
    };
    expect(hello.type).toBe("hello");
    expect(hello.client).toMatchObject({ kind: "desktop_app", deviceName: "dev-laptop", appVersion: "0.0.0-test" });
    expect(hello.capabilities).toContain("localhost_tunnel");
    // The pages reach the connections' loopback tunnels through the client (a page of a remote engine wants them).
    expect(r.booted.app.client.tunnels).toBe(r.booted.connections.tunnels);

    // Linux has no menu bar: the window's main menu has Settings, the shortcuts, the features' Help items and Quit.
    expect(r.menus).toEqual([]);
    expect(mainMenuModel(r.booted.app).map((entry) => entry.id)).toEqual([
      "settings",
      "keyboard_shortcuts",
      "help.distribution.guide",
      "help.distribution.whats-new",
      "help.distribution.check-updates",
      "help.distribution.about",
      "quit",
    ]);

    // The welcome is kept as completed in store/shell.json of the app's data.
    await r.booted.stores.flush();
    expect(JSON.parse(r.platform.text("data", "store/shell.json") ?? "{}")).toMatchObject({ welcomeCompleted: true });
  });

  it("the next launch over the same profile skips the welcome; the own engine's page in Settings › Engines shows it", async () => {
    const r = await boot(profile('{"welcomeCompleted": true}'));
    expect(r.view.container.querySelector(".koe-welcome")).toBeNull();
    act(() => void r.booted.app.navigate({ kind: "settings", category: "engines", engineId: OWN_ENGINE_ID }));
    await r.settle();
    const page = within(r.view.container.querySelector<HTMLElement>(".koe-engine-page")!);
    const engine = within(page.getByRole("group", { name: "Motor" }));
    expect(engine.getByText("0.4.0-fake")).toBeTruthy();
    expect(engine.getByRole("button", { name: "Reiniciar el motor…" })).toBeTruthy();
  });

  it("a click on a notification of a session brings the window to the front and selects it", async () => {
    const r = await boot(profile('{"welcomeCompleted": true}'));
    const ref = { engineId: OWN_ENGINE_ID, sessionId: S1 };
    r.booted.app.context.notifications.show({ id: "n1", title: "app main", body: "b", target: { kind: "session", ref } });
    act(() => r.notifications.click("n1"));
    expect(r.notifications.focused).toBe(1);
    expect(r.booted.app.navigation.state.value.selected).toEqual(ref);
  });

  it("the notifications play the sound chosen in Settings › Notifications", async () => {
    const r = await boot(profile('{"welcomeCompleted": true}'));
    const target = { kind: "needs_you" } as const;
    r.booted.app.context.notifications.show({ id: "n1", title: "t", body: "b", target });
    notificationPreferencesOf(r.booted.app.context).update({ sound: "message" });
    r.booted.app.context.notifications.show({ id: "n2", title: "t", body: "b", target });
    r.booted.app.context.notifications.show({ id: "n3", title: "t", body: "b", target, informational: true });
    expect(r.notifications.history.map((n) => n.sound)).toEqual(["bell", "message", "complete"]);
  });

  it("the network coming back (the system's online event) wakes every connection waiting to retry, until the app stops", async () => {
    const r = await boot(profile('{"welcomeCompleted": true}'));
    const wakeUpAll = vi.spyOn(r.booted.connections, "wakeUpAll");
    window.dispatchEvent(new Event("online"));
    expect(wakeUpAll).toHaveBeenCalledTimes(1);
    window.dispatchEvent(new Event("offline"));
    expect(wakeUpAll, "losing the network wakes nothing").toHaveBeenCalledTimes(1);

    r.booted.stop();
    booted = null;
    window.dispatchEvent(new Event("online"));
    expect(wakeUpAll, "a stopped app hears nothing").toHaveBeenCalledTimes(1);
  });

  it("on Linux «Salir» asks (the own socket is desktop_app), and «Salir» then quits through the core's exit", async () => {
    const r = await boot(profile('{"welcomeCompleted": true}'));
    await act(async () => void (await r.booted.app.requestQuit()));
    expect(r.booted.app.quitPrompt.value).toEqual(["quit", "quit_and_stop_sessions"]);
    expect(r.exits.count).toBe(0);
    await act(async () => void (await r.booted.app.answerQuit("quit")));
    expect(r.exits.count).toBe(1);
  });

  it("shows the own engine alone without Pro, and every paired engine once the stored account has Pro", async () => {
    const STUDIO = { id: "engine-studio", name: "studio", hosts: ["10.0.0.7"], port: 8767, spkiPin: "40".repeat(32), addedAt: 1 };
    const withStudio = () => {
      const platform = profile('{"welcomeCompleted": true}');
      platform.roots.data.set("engines.json", new TextEncoder().encode(JSON.stringify({ version: 1, engines: [STUDIO] })));
      return platform;
    };
    const signedOut = await boot(withStudio());
    await act(async () => void (await signedOut.booted.account.view.first((v) => !v.busy)));
    expect(signedOut.booted.account.state.value).toBe("signed_out");
    expect(signedOut.booted.registry.engines.map((e) => e.id), "kept").toEqual([STUDIO.id]);
    expect(signedOut.booted.registry.shown.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID]);
    signedOut.platform.emit("koe-platform:network-changed", { fallback: true, direct: {} });
    expect(signedOut.booted.connections.get(STUDIO.id)).toBeUndefined();
    expect(signedOut.booted.app.client.state.value.engine(STUDIO.id)).toBeUndefined();
    expect(signedOut.booted.app.client.store(OWN_ENGINE_ID)?.status.value).toBe("connected");
    booted?.stop();
    booted = null;
    cleanup();

    const core = new FakeCore();
    const now = Math.floor(Date.now() / 1000);
    core.record = JSON.stringify({ version: 1, email: "ana@example.com", renews_at: null, ends_at: null, proof: JSON.stringify(proofFor(now, now + 3600)), reached: true, server_time: now, had_pro: true, pro_ended: false });
    core.reply = () => "unreachable";
    const pro = await boot(withStudio(), core);
    await act(async () => void (await pro.booted.account.state.first((state) => state === "pro")));
    await pro.settle();
    expect(pro.booted.registry.shown.value.map((e) => e.id)).toEqual([OWN_ENGINE_ID, STUDIO.id]);
    expect(pro.booted.connections.get(STUDIO.id), "the paired engine is dialled").toBeDefined();
    const client = pro.booted.app.client;
    const remote = () => client.state.value.engine(STUDIO.id)?.snapshot.presentation;
    expect(remote()).toMatchObject({ state: "failed", key: "unreachable" });
    expect(client.state.value.engine(OWN_ENGINE_ID)?.snapshot.presentation.state).toBe("connected");
    const connections = pro.booted.connections;
    const own = connections.get(OWN_ENGINE_ID)!.session.value;
    const open = vi.spyOn(pro.pipe, "open");
    await act(async () => pro.platform.emit("koe-platform:network-changed", {
      fallback: true, direct: { [STUDIO.id]: false },
    }));
    expect(open).not.toHaveBeenCalled();
    await act(async () => pro.platform.emit("koe-platform:network-changed", {
      fallback: false, direct: { [STUDIO.id]: true },
    }));
    expect(open).toHaveBeenCalledTimes(1);
    expect(connections.get(OWN_ENGINE_ID)!.session.value).toBe(own);
    await act(async () => { document.dispatchEvent(new Event("freeze")); });
    pro.platform.emit("koe-platform:network-changed", { fallback: true, direct: {} });
    expect(open).toHaveBeenCalledTimes(1);
    await act(async () => { document.dispatchEvent(new Event("resume")); });
    expect(open).toHaveBeenCalledTimes(2);
    expect(remote()).toMatchObject({ state: "failed", key: "unreachable" });
    act(() => pro.booted.registry.allowSeveral(false));
    expect(remote()).toBeUndefined();
    act(() => pro.booted.registry.allowSeveral(true));
    expect(remote()).toMatchObject({ state: "failed", key: "unreachable" });
    expect(pro.booted.app.client.store(OWN_ENGINE_ID)?.status.value).toBe("connected");
    pro.booted.stop();
    expect(pro.platform.listeners.get("koe-platform:network-changed")?.size).toBe(0);
  });
});
