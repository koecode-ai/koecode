/** Work through a cut in the real window. Only the two endpoints and the retry clock are doubles. */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { KoeWire } from "@koe/testing";
import { minutesAgo } from "./clock";
import type { ScreenContext } from "./harness";
import { KOE_ID, ORBIT_MAIN, REMOTE_ENGINE_ID, type SampleWorld, remoteWorld } from "./sample";
import { sidebarList } from "./sidebar";
import type { ScreenEntry } from "./screens";

export type Step = "cut" | "retry" | "recover" | "change" | "cutOther" | "retryOther" | "recoverOther" | "repairOther";

declare global {
  interface Window {
    koeConnection?: ReturnType<typeof controls>;
  }
}

function controls(ctx: ScreenContext) {
  const emissions: { engine: string; label: string }[] = [];
  const observer = new MutationObserver(records => {
    for (const record of records) {
      const engine = (record.target as HTMLElement).dataset.announceEngine;
      if (engine) for (const node of record.addedNodes) emissions.push({ engine, label: node.textContent ?? "" });
    }
  });
  for (const region of document.querySelectorAll("[data-announce-engine]")) observer.observe(region, { childList: true });
  window.addEventListener("pagehide", () => observer.disconnect(), { once: true });

  async function step(action: Step) {
    const other = action.endsWith("Other");
    const engine = other ? ctx.remote! : ctx.engine;
    const link = ctx.booted.connections.get(other ? REMOTE_ENGINE_ID : OWN_ENGINE_ID)!;
    const before = link.state.value;
    if (action === "repairOther") {
      const { hosts, port, spkiPin } = ctx.world.remote!;
      ctx.pipe.listen({ kind: "tcp", hosts, port, spkiSha256: spkiPin }, engine, { spkiSha256: "ee".repeat(32) });
    }
    if (action === "cut" || action === "cutOther") {
      engine.stop();
    } else {
      if (action !== "retry" && action !== "retryOther") {
        engine.closeOnHello = action === "change" ? { code: "protocol_incompatible", message: "test" } : null;
        engine.start();
      }
      link.connect();
    }
    await ctx.waitUntil(() => link.state.value !== before && link.state.value.kind !== "connecting", action);
    await ctx.settle();
    return emissions.slice();
  }

  return { emissions, step };
}

const scenes = ["live", "koe-live", "panels-live", "connecting", "reconnecting", "failed", "open", "list", "recovered", "koe", "panels", "narrow", "changed", "queued", "startup"] as const;

export function connectionScreens(split: (world: SampleWorld) => void): ScreenEntry[] {
  return scenes.map(scene => ({
    name: "connection-" + scene,
    ...(scene === "narrow" && { window: { width: 800, height: 500 } }),
    sample(world) {
      world.manualRetries = true;
      sidebarList(world, "active");
      world.remote = remoteWorld();
      world.engineName = "Studio";
      if (scene === "connecting") world.ownEngine = "starting";
      if (scene === "startup") world.ownEngine = "failed";
      if (scene.startsWith("panels")) split(world);
      world.sessions = world.sessions.map(session => session.id === ORBIT_MAIN
        ? { ...session, name: "Reconexión del iPad al volver de segundo plano y sincronización de los cambios pendientes" }
        : session);
      world.chat.push(KoeWire.assistantItem("koe-check", minutesAgo(1), "Quedan dos pruebas de sincronización.", { sessionId: KOE_ID }));
    },
    async open(ctx) {
      const sessionId = scene.startsWith("koe") ? KOE_ID : ORBIT_MAIN;
      const initial = scene === "connecting" || scene === "startup";
      if (initial) {
        // A first dial has no live session list. Seed only the retained work, never a presentation.
        ctx.app.client.store(OWN_ENGINE_ID)!.update(state => {
          for (const project of ctx.world.projects) state = state.reduce(KoeWire.event({ type: "project.upsert", project }));
          for (const session of ctx.world.sessions) state = state.reduce(KoeWire.upsert(session));
          for (const item of ctx.world.chat) state = state.reduce(KoeWire.chat(item));
          return state;
        });
      }
      ctx.app.dispatcher.chooseAgentTerminal({ engineId: OWN_ENGINE_ID, sessionId }, false);
      await ctx.openSession(sessionId, "agent");
      await ctx.waitFor(".koe-chat-entry");
      await ctx.waitFor('[data-announce-engine="' + REMOTE_ENGINE_ID + '"]');
      await ctx.waitUntil(() => ctx.app.client.state.value.engine(REMOTE_ENGINE_ID)?.isConnected === true, "second connection");
      if (scene.startsWith("panels")) await ctx.waitFor('.koe-terminal[data-phase="live"] .xterm-screen');
      await ctx.settle();
      const controller = controls(ctx);
      window.koeConnection = controller;
      if (scene.endsWith("live") || scene === "connecting") return;
      if (!initial) {
        await controller.step("cutOther");
        await controller.step("cut");
        if (scene === "reconnecting") return;
        await controller.step("retryOther");
        await controller.step("retry");
      }
      if (scene === "list") await ctx.click('[data-engine-id="own"] [data-action="explain-engine"]');
      if (scene === "queued") {
        const input = await ctx.waitFor(".koe-chat-input");
        Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")!.set!.call(input, "Repite las pruebas de sincronización.");
        input.dispatchEvent(new Event("input", { bubbles: true }));
        await ctx.click('.koe-chat-bar [data-action="send"]:enabled');
        await ctx.waitFor('.koe-chat-delivery[data-mark="queued"]');
      }
      if (["open", "changed", "startup", "recovered"].includes(scene)) {
        await ctx.click("button.koe-avatar-target");
        await ctx.waitFor(".koe-connection-flyout");
        if (scene === "changed") await controller.step("change");
        if (scene === "recovered") {
          await controller.step("recover");
          await controller.step("recoverOther");
          await ctx.waitFor('.koe-session-avatar[data-phase="connected"]');
        }
      }
    },
  }));
}
