/*
 * The title's island follows the focused panel (`panelIsland`): with the focus on the
 * agent its view and clear context, on the shell «Cerrar terminal», on the page «Cerrar la página», on Files nothing of
 * its own; with two panels or more, and not in compact mode, the panel's mark (the focused tab's symbol, small and
 * grey) first and «Cerrar panel» last, never with one panel, and not with the shell or the page, whose own × closes
 * their panel already (one × only). The whole window with the sessions and the project
 * features, the engine's terminals and the core's page webviews as doubles.
 */
import { LOCALHOST_TUNNEL, OWN_ENGINE_ID } from "@koe/koewire-client";
import { panelLeaves } from "@koe/shell";
import { sessionsFeature } from "@koe/sessions";
import { type SessionRef, sessionRef } from "@koe/state";
import { createTexts } from "@koe/texts";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { type Mounted, SHARED, all, mount, one, sizedPanels, twoEngines } from "../../shell/test/support";
import { type TerminalSystem, projectFeature, setPageWebViews, setTerminalEnvironment, webPagesOf } from "../src/index";
import { FakePageWebViews, FakeTerminals, HeadlessEmulator, ManualTimers, installSessionWebViews, installTerminals } from "../src/testing/index";

const es = createTexts("es").t;
const OWN_MAIN = sessionRef(OWN_ENGINE_ID, SHARED);

class QuietResizeObserver {
  observe(): void {}
  disconnect(): void {}
  unobserve(): void {}
}

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
  vi.unstubAllGlobals();
});

const system: TerminalSystem = { copy: async () => {}, paste: async () => "", images: async () => [], open: async () => {} };

interface Rig {
  readonly m: Mounted;
  settle(): Promise<void>;
  /** The panels as `tabs`, side by side, the focus on the leaf showing `focus`. */
  lay(tabs: readonly ("agent" | "files" | "shell" | "web")[], focus: string): Promise<void>;
  /** A press inside the panel of `tab`: it takes the focus, as the user's click. */
  press(tab: string): Promise<void>;
  click(selector: string, within?: Element): Promise<void>;
}

async function setUp(quiet = true): Promise<Rig> {
  if (quiet) vi.stubGlobal("ResizeObserver", QuietResizeObserver);
  const engines = await twoEngines({ capabilities: [LOCALHOST_TUNNEL] });
  setPageWebViews(engines.client, new FakePageWebViews({ screenshot: true, tunnel: true }), { removalGraceMs: 250 });
  const m = await mount({ features: [sessionsFeature, projectFeature], engines });
  installSessionWebViews(m.engines.own.host, m.engines.own.link);
  const terminals = installTerminals(m.engines.own.host, new FakeTerminals());
  setTerminalEnvironment(m.app.client, { emulator: () => new HeadlessEmulator(), system, keyboard: "pc", timers: new ManualTimers() });
  started.push(m.app.start());
  const settle = async () => {
    for (let i = 0; i < 3; i++) await m.settle();
  };
  terminals.open(SHARED, "shell", "$ ");
  act(() => m.app.navigation.select(OWN_MAIN));
  await settle();
  await act(async () => void (await webPagesOf(m.app.context).openByUser(OWN_MAIN, "http://localhost:5173/")));
  await settle();
  const leafOf = (tab: string): number => Number(one(m.container, `.koe-panel[data-tab="${tab}"]`).dataset["leaf"]);
  const change = (ref: SessionRef, gesture: Parameters<typeof m.app.navigation.changePanels>[2]) => m.app.navigation.changePanels(ref, new Set(), gesture);
  return {
    m,
    settle,
    async lay(tabs, focus) {
      act(() => {
        change(OWN_MAIN, { kind: "show", tab: tabs[0] ?? "agent" });
        // Whatever was beside it goes first: the first tab alone, then each one on the right of the last.
        for (let i = 0; i < 8; i++) {
          const saved = m.app.navigation.layout(OWN_MAIN);
          const other = saved === undefined ? undefined : panelLeaves(saved).find((leaf) => leaf.active !== tabs[0]);
          if (other === undefined) break;
          change(OWN_MAIN, { kind: "closePanel", tab: other.active });
        }
      });
      await settle();
      for (const tab of tabs.slice(1)) {
        act(() => change(OWN_MAIN, { kind: "split", tab, edge: "right" }));
        await settle();
      }
      act(() => change(OWN_MAIN, { kind: "focus", leaf: leafOf(focus) }));
      await settle();
    },
    async press(tab) {
      fireEvent.pointerDown(one(m.container, `.koe-panel[data-tab="${tab}"]`));
      await settle();
    },
    async click(selector, within = m.container) {
      fireEvent.click(one(within as HTMLElement, selector));
      await settle();
    },
  };
}

const capsule = (r: Rig): HTMLElement | null => r.m.container.querySelector('.koe-session-header [data-island="capsule"]');
/** The capsule's buttons by `data-action`, and `|` for each line between them; null without a capsule. */
const island = (r: Rig): string[] | null => {
  const shown = capsule(r);
  if (shown === null) return null;
  return all(shown, "button, .koe-session-pair-separator").map((part) => (part.tagName === "BUTTON" ? (part.dataset["action"] ?? "") : "|"));
};
const mark = (r: Rig): string | undefined => capsule(r)?.querySelector<HTMLElement>(".koe-session-capsule-mark")?.dataset["tab"];
const panels = (r: Rig): (string | undefined)[] => all(r.m.container, ".koe-panel").map((panel) => panel.dataset["tab"]);

describe("IslandTest", () => {
  it("with one panel, the island holds the focused tab's own actions only: the agent's, the shell's, the page's, and none for Files", async () => {
    const r = await setUp();
    const cases: [tab: "agent" | "shell" | "web" | "files", actions: string[] | null][] = [
      ["agent", ["toggle-view", "|", "clear-context"]],
      ["shell", ["close-terminal"]],
      ["web", ["web-close"]],
      ["files", null],
    ];
    for (const [tab, actions] of cases) {
      await r.lay([tab], tab);
      expect(panels(r)).toEqual([tab]);
      expect(r.m.container.querySelector<HTMLElement>(".koe-session-header")?.dataset["focusTab"]).toBe(tab);
      expect(island(r)).toEqual(actions);
      expect(mark(r)).toBeUndefined();
    }
    await r.lay(["shell"], "shell");
    expect(one(capsule(r) as HTMLElement, '[data-action="close-terminal"]').getAttribute("aria-label")).toBe(es("close_terminal"));
    await r.lay(["web"], "web");
    expect(one(capsule(r) as HTMLElement, '[data-action="web-close"]').getAttribute("aria-label")).toBe(es("web_close"));
    // The page's own bar keeps back, forward, reload and its address, and no close.
    expect(all(r.m.container, ".koe-web-bar button").map((button) => button.dataset["action"])).toEqual(["web-back", "web-forward", "web-reload"]);
  });

  it("with two and three panels, the mark of the focused panel's tab starts the capsule and «Cerrar panel» ends it (one × only on the shell and the page), following the focus", async () => {
    const r = await setUp();
    await r.lay(["agent", "files"], "agent");
    expect(island(r)).toEqual(["toggle-view", "|", "clear-context", "|", "close-panel"]);
    expect(mark(r)).toBe("agent");
    const marked = one(capsule(r) as HTMLElement, ".koe-session-capsule-mark");
    expect(marked.getAttribute("aria-hidden")).toBe("true");
    expect(marked.querySelector('[data-icon="sparkles"]')).not.toBeNull();
    expect(one(capsule(r) as HTMLElement, '[data-action="close-panel"]').getAttribute("aria-label")).toBe(es("tab_context_close_panel"));
    // The focus moves with a press inside Files: the mark is Files' and only «Cerrar panel» is left.
    await r.press("files");
    expect(mark(r)).toBe("files");
    expect(one(capsule(r) as HTMLElement, ".koe-session-capsule-mark").querySelector('[data-icon="folder"]')).not.toBeNull();
    expect(island(r)).toEqual(["close-panel"]);

    await r.lay(["agent", "shell", "web"], "shell");
    expect(panels(r)).toEqual(["agent", "shell", "web"]);
    const expected: Record<string, string[]> = {
      agent: ["toggle-view", "|", "clear-context", "|", "close-panel"],
      shell: ["close-terminal"],
      web: ["web-close"],
    };
    for (const tab of ["shell", "web", "agent"]) {
      await r.press(tab);
      expect(mark(r)).toBe(tab);
      expect(island(r)).toEqual(expected[tab]);
    }
  });

  it("«Cerrar panel» closes the focused panel, its space to the neighbour, and goes with the last but one", async () => {
    const r = await setUp();
    await r.lay(["agent", "files", "shell"], "files");
    await r.click('[data-island="capsule"] [data-action="close-panel"]');
    expect(panels(r)).toEqual(["agent", "shell"]);
    expect(mark(r)).toBeDefined();
    await r.click('[data-island="capsule"] [data-action="close-panel"]');
    expect(panels(r)).toHaveLength(1);
    // One panel: no mark, no «Cerrar panel».
    expect(mark(r)).toBeUndefined();
    expect(capsule(r)?.querySelector('[data-action="close-panel"]') ?? null).toBeNull();
  });

  it("in compact mode only the focused panel is drawn: no mark and no «Cerrar panel», back when there is room again", async () => {
    // The agent and the shell side by side need 280 + 1 + 240 = 521 px across.
    const size = sizedPanels(1001, 601);
    try {
      const r = await setUp(false);
      await r.lay(["agent", "shell"], "shell");
      expect(mark(r)).toBe("shell");
      expect(island(r)).toEqual(["close-terminal"]);
      size.resize(500, 601);
      await r.settle();
      expect(r.m.container.querySelector(".koe-panels[data-compact]")).not.toBeNull();
      expect(mark(r)).toBeUndefined();
      expect(island(r)).toEqual(["close-terminal"]);
      size.resize(1001, 601);
      await r.settle();
      expect(mark(r)).toBe("shell");
      expect(island(r)).toEqual(["close-terminal"]);
    } finally {
      size.restore();
    }
  });

  it("«Cerrar la página» closes the page and its panel: the agent takes its place when it was the only one", async () => {
    const r = await setUp();
    await r.lay(["files", "web"], "web");
    await r.click('[data-island="capsule"] [data-action="web-close"]');
    expect(webPagesOf(r.m.app.context).page(OWN_MAIN)).toBeUndefined();
    expect(panels(r)).toEqual(["files"]);

    await act(async () => void (await webPagesOf(r.m.app.context).openByUser(OWN_MAIN, "http://localhost:5173/")));
    await r.settle();
    await r.lay(["web"], "web");
    await r.click('[data-island="capsule"] [data-action="web-close"]');
    expect(panels(r)).toEqual(["agent"]);
  });
});
