/*
 * The screens of the harness, in capture order. Adding a screen takes one entry: its name (also the file stem,
 * `<name>-light.png` / `<name>-dark.png`), how to reach it in the booted app (`open`) or what to draw instead of the
 * app (`render`), the changes it needs to the shared sample world (`sample`), what to focus before the shot (`focus`) and
 * what the pointer rests on (`hover`). The page lists the names as `window.koeScreens` when it is opened without `?screen=`.
 */
import { PANEL_ROOT_EDGE_WIDTH, type SessionTabId, type SettingsCategory, focusedTab, textOf } from "@koe/shell";
import { type ReactNode, createElement } from "react";
import { ControlsGallery, FOCUSED_CONTROL } from "./controls";
import { ACCOUNT_SCREENS } from "./accountScreens";
import { AGENTS_SCREENS, parityWorld, codexUsageWorld, usageWorld } from "./agents";
import { connectionScreens } from "./connection";
import { CHAT_BAR_SCREENS, imageScreen } from "./chatBar";
import { CHAT_THREAD_SCREENS } from "./chatThread";
import { ENGINES_VOICE_SCREENS, devicesWorld, welcomeWorld } from "./enginesVoice";
import { HOME_SCREENS } from "./home";
import { KOE_SESSIONS_SCREENS } from "./koeSessions";
import { NEW_SESSION_SCREENS } from "./newSession";
import { harnessVoice, showVoice } from "./voice";
import { SIDEBAR_SCREENS, rightClick, rowMenu, sessionRow, sidebarList } from "./sidebar";
import { galleryScreen } from "./gallery/gallery";
import { DEVICES_ART_SECTIONS } from "./gallery/devicesArt";
import { KOE_FOX_SECTIONS } from "./gallery/koeFox";
import { BUTTON_SECTIONS, FOCUS_SECTIONS, FOCUSED_BUTTON, INPUT_SECTIONS, STATUS_SECTIONS } from "./gallery/primitives";
import {
  DIALOG_SECTIONS,
  FOCUSED_RAIL_TAB,
  FOCUSED_ROW,
  HOVERED_RAIL_TAB,
  HOVERED_ROW,
  MENU_SECTIONS,
  POPOVER_SECTIONS,
  STRUCTURE_SECTIONS,
  TAB_SECTIONS,
} from "./gallery/structure";
import type { ScreenContext } from "./harness";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { VoiceState } from "@koe/voice";
import { refKey } from "@koe/state";
import { autonomyItem, decision } from "../../packages/sessions/src/testing/index";
import { FakeRpcError, KoeWire, KoeWireFixtures, NO_ANSWER } from "@koe/testing";
import { type Capability, KoeValue, RpcMethods, type Session } from "@koecode/koewire";
import { SAMPLE_NOW, minutesAgo } from "./clock";
import { sampleDocx, sampleReport, sampleVideo } from "./previews";
import { setTerminalEnvironment } from "@koe/project";
import { FakeFiles, FakeTerminals, OtherDevice, fakeProcess, terminalDomain } from "@koe/project/testing";
import {
  AGENT_OUTPUT,
  ATLAS_MAIN,
  ATLAS_ROOT,
  KOE_ID,
  LIGHTHOUSE,
  LIGHTHOUSE_API,
  ORBIT,
  LIGHTHOUSE_WEB,
  ORBIT_DOCS,
  ORBIT_MAIN,
  ORBIT_PLAN_ID,
  ORBIT_ROOT,
  PIXEL_GARDEN_MAIN,
  REMOTE_ENGINE_ID,
  SAMS_PHONE,
  SAMS_TABLET,
  TASK_IN_PROGRESS,
  type RemoteWorld,
  type SampleWorld,
  stepsPlan,
  remoteWorld,
  richChat,
  sampleQuestion,
  studioWorld,
} from "./sample";

/** The escalation of Koe in «Lo que te espera»: the provider of plan 3, blocking the plan. */
const ESCALATION = "d0000000-0000-4000-8000-000000000002";
/** Koe's escalation without a topic, and its action (something only the user can do), in the same list. */
const ESCALATION_NO_TOPIC = "d0000000-0000-4000-8000-000000000003";
const ESCALATION_ACTION = "d0000000-0000-4000-8000-000000000004";

/** `session` blocked by its agent's usage limit until 40 minutes from now, as the engine says. */
function blockedByUsage(session: Session): Session {
  const since = minutesAgo(8);
  return {
    ...session,
    activity: "idle",
    state: "waiting_for_user",
    waitingFor: { kind: "blocked", signal: "protocol", reason: "usage_limit", retryAt: SAMPLE_NOW + 40 * 60_000, since },
    waitingSince: since,
  };
}

function manyProcesses(world: SampleWorld): void {
  const names = ["landing", "worker", "engine checks", "emulator", "docs", "watcher", "billing", "push relay", "mail", "tunnel"];
  world.processes.seed(
    names.map((name, index) => fakeProcess(`9c0c0000-0000-4000-8000-0000000001${String(index).padStart(2, "0")}`, ORBIT, name, "npm start", name === "tunnel" ? { state: "failed", exitCode: 1 } : {})),
  );
}

/**
 * «Lo que te espera» with every reason, newest first as the engine lists it: Koe's escalation about plan 3 (with its
 * decision; its topic as the title), Koe's escalation without a topic and its action, «orbit main» blocked by its usage
 * limit, the plan through its owner session, a question of «lighthouse web», then the sample's permission of «orbit
 * docs».
 */
function waitingWorld(world: SampleWorld): void {
  sidebarList(world, "inbox");
  world.koe.decisions = [
    decision(ESCALATION, {
      title: "Plan 3 «Payments»: Stripe or Paddle?",
      context: "Step #2 «Checkout» needs the provider before it goes on.",
      options: [{ label: "Stripe", detail: "Already used by the web shop." }, { label: "Paddle" }],
      recommendation: 0,
      urgency: "blocking",
      projectId: ORBIT,
      cause: { planId: ORBIT_PLAN_ID },
      createdAt: minutesAgo(1),
    }),
    decision(ESCALATION_NO_TOPIC, { title: "Shall I turn on the cloud backup on the tablet too?", projectId: LIGHTHOUSE, createdAt: minutesAgo(1.2) }),
    decision(ESCALATION_ACTION, { kind: "action", title: "Email: renew the provider's key", options: [], projectId: ORBIT, createdAt: minutesAgo(1.4) }),
  ];
  world.sessions = world.sessions.map((s) =>
    s.id === ORBIT_MAIN
      ? blockedByUsage(s)
      : s.id === LIGHTHOUSE_WEB
        ? { ...s, activity: "waiting_permission", pendingPermission: sampleQuestion()!, state: "waiting_for_user", waitingFor: { kind: "question", signal: "protocol" }, waitingSince: minutesAgo(2) }
        : s,
  );
  const text = (code: string, en: string, args: Record<string, string | number> = {}) => ({
    code,
    args: new Map(Object.entries(args).map(([key, value]) => [key, typeof value === "number" ? KoeValue.int(value) : KoeValue.str(value)])),
    text: en,
  });
  world.waiting = [
    KoeWireFixtures.alert("w-escalation", { reason: "escalation", title: "Plan 3 «Payments»", body: text("alert_decision", "Decide: Stripe or Paddle?", { title: "Stripe or Paddle?" }), decisionId: ESCALATION, planId: ORBIT_PLAN_ID, projectId: ORBIT, since: minutesAgo(1) }),
    KoeWireFixtures.alert("w-blocked", { reason: "blocked", blockReason: "usage_limit", title: "orbit main", body: text("alert_blocked_usage_limit", "Blocked by the agent's usage limit."), sessionId: ORBIT_MAIN, projectId: ORBIT, since: minutesAgo(1.5) }),
    KoeWireFixtures.alert("w-plan", {
      reason: "plan_needs_you",
      title: "Offline sync",
      body: textOf("alert_plan_step_stopped", { number: 1, title: "Sync offline edits", why: { code: "plan_stop_question", args: { question: "Which changes should be kept?" }, text: "Which changes should be kept?" } }, "Step #1 stopped."),
      sessionId: ORBIT_MAIN,
      planId: ORBIT_PLAN_ID,
      projectId: ORBIT,
      since: minutesAgo(1.8),
    }),
    KoeWireFixtures.alert("w-question", { reason: "question", title: "lighthouse web", body: text("alert_question", "Asks: Which docs should I rebuild?", { question: "Which docs should I rebuild?" }), sessionId: LIGHTHOUSE_WEB, projectId: LIGHTHOUSE, since: minutesAgo(2) }),
    KoeWireFixtures.alert("w-escalation-no-topic", { reason: "escalation", title: "Koe", body: text("alert_decision", "Decide: Shall I turn on the cloud backup on the tablet too?", { title: "Shall I turn on the cloud backup on the tablet too?" }), decisionId: ESCALATION_NO_TOPIC, projectId: LIGHTHOUSE, since: minutesAgo(1.2) }),
    KoeWireFixtures.alert("w-escalation-action", { reason: "escalation", title: "Email", body: text("alert_action", "Your turn: renew the provider's key", { title: "renew the provider's key" }), decisionId: ESCALATION_ACTION, projectId: ORBIT, since: minutesAgo(1.4) }),
    ...world.waiting,
  ];
}

/** «lighthouse web» looked after by Koe, the sidebar on the running sessions: its footprint, and Koe's message in its chat after a short exchange. */
function footprintWorld(world: SampleWorld): void {
  world.linuxRole = true;
  sidebarList(world, "active");
  world.sessions = world.sessions.map((s) => (s.id === LIGHTHOUSE_WEB ? { ...s, koeFootprint: "koe", koeFootprintAt: minutesAgo(20) } : s));
  world.chat.push(
    KoeWire.userItem("f-01", minutesAgo(25), "Make the status page load under a second.", { sessionId: LIGHTHOUSE_WEB }),
    KoeWire.assistantItem("f-02", minutesAgo(21), "Done: the page now loads in 0.6 s. The incidents feed is cached for a minute.", { sessionId: LIGHTHOUSE_WEB }),
    {
      ...KoeWire.item("f-03", 1, minutesAgo(20), "peer", { sessionId: LIGHTHOUSE_WEB }),
      peer: { messageId: "koe-1", text: "Good. Now check it on a slow 3G profile and tell me the number.", outgoing: false, peerKind: "koe" },
    },
    KoeWire.assistantItem("f-04", minutesAgo(18), "On slow 3G it loads in 2.4 s; the web font is most of it.", { sessionId: LIGHTHOUSE_WEB }),
  );
}

export interface ScreenEntry {
  /** kebab-case; the file stem of its captures. */
  readonly name: string;
  /** Moves the booted app to the screen: selects a session or a tab, opens a dialog, waits for what it shows. */
  readonly open?: (ctx: ScreenContext) => void | Promise<void>;
  /** A gallery: drawn instead of the window, inside the booted app's provider; it may be taller than the window. */
  readonly render?: (ctx: ScreenContext) => ReactNode;
  /** Changes to the shared sample world, before the engine is built. */
  readonly sample?: (world: SampleWorld) => void;
  /** A selector focused before the shot (a focus ring capture). */
  readonly focus?: string;
  /** A selector the runner hovers with the pointer before the shot (a hover capture). */
  readonly hover?: string;
  /** A selector whose `title` the page draws as the system's tooltip, under it (main.tsx: the browser draws none). */
  readonly tooltip?: string;
  /**
   * The window's size in CSS pixels when it is not the harness's (1280×800): a small window, say; and its `scale`
   * (screen pixels per CSS pixel) when it is not the harness's 2: a fractional one, say 1.5 for Windows at 150 %.
   */
  readonly window?: ScreenWindow;
  /** Taken against appsim (accountScreens.ts), which the runner starts only with `--account`. */
  readonly billing?: boolean;
}

/** A screen's own window: its size in CSS pixels and, if not 2, its scale. */
export interface ScreenWindow {
  readonly width: number;
  readonly height: number;
  readonly scale?: number;
}

/** The harness's window, 1280×800 (scripts/screenshots.ts). */
const HARNESS_WINDOW = { width: 1280, height: 800 } as const;

/** The smallest window the bars are checked at: the runner fails when two of its controls overlap. */
const SMALL_WINDOW = { width: 800, height: 500 } as const;

/** A window whose session panel is under the tasks board's narrow width (640), at the harness's height. */
const NARROW_TASKS_WINDOW = { width: 860, height: 800 } as const;

/** The island's back button. */
const SETTINGS_BACK = '.koe-window-strip [data-action="back"]';

/** The steps of the walk through Settings: what is pressed, and what it shows. */
const SETTINGS_WALK: readonly { readonly name: string; readonly press?: string; readonly shows: string }[] = [
  { name: "session", shows: ".koe-session .koe-agent-tab" },
  { name: "settings", press: '.koe-sidebar-footer [data-action="settings"]', shows: 'main[data-category="general"] section[data-section]' },
  { name: "engines", press: '[data-settings-sidebar] [data-category="engines"]', shows: '[data-engines="list"]' },
  { name: "engine", press: `[data-navigates][data-engine-id="${REMOTE_ENGINE_ID}"]`, shows: '.koe-engine-page [data-group="facts"]' },
  { name: "back", press: SETTINGS_BACK, shows: '[data-engines="list"]' },
  { name: "back-again", press: SETTINGS_BACK, shows: ".koe-session .koe-agent-tab" },
];

/** Takes the first `steps` steps of {@link SETTINGS_WALK}, pressing the window's own rows and buttons. */
async function settingsWalk(ctx: ScreenContext, steps: number): Promise<void> {
  await ctx.openSession(ORBIT_MAIN, "agent");
  for (const { press, shows } of SETTINGS_WALK.slice(0, steps)) {
    if (press !== undefined) await ctx.click(press);
    await ctx.waitFor(shows);
    await ctx.settle();
  }
}

/** The engine's page of the walk, with the sidebar collapsed by its button. */
async function engineWithoutSidebar(ctx: ScreenContext): Promise<void> {
  await settingsWalk(ctx, 4);
  await ctx.click(".koe-window-collapse");
  await ctx.waitUntil(() => document.querySelector(".koe-window-sidebar") === null, "the sidebar collapsed");
}

/** The sidebar of several engines, once every one of `engines` groups and `koes` bands is there. */
function machines(name: string, change: (world: SampleWorld) => void, engines: number, koes: number, more: { window?: ScreenWindow; then?: (ctx: ScreenContext) => Promise<void> } = {}): ScreenEntry {
  return {
    name: `sidebar-machines-${name}`,
    ...(more.window === undefined ? {} : { window: more.window }),
    sample: (world) => {
      world.remote = { ...remoteWorld(), engineColor: "purple" };
      change(world);
    },
    open: async (ctx) => {
      await ctx.waitUntil(
        () => document.querySelectorAll(".koe-engine-header[data-card]").length === engines && document.querySelectorAll(".koe-sidebar-pinned .koe-band").length === koes,
        `${engines} machines' cards and ${koes} Koes`,
      );
      await more.then?.(ctx);
    },
  };
}

const foldMachines = (world: SampleWorld, ...engines: string[]) => {
  world.stores["shell"] = { ...world.stores["shell"], foldedEngines: engines };
};

/** «lighthouse web» finishes while the window has no session open: with the sample's permission, both bells. */
const finishUnseen = async (ctx: ScreenContext) => {
  for (const activity of ["working", "idle"] as const) {
    const session = ctx.engine.state.sessions.find((each) => each.id === LIGHTHOUSE_WEB)!;
    ctx.engine.upsertSession({ ...session, rev: session.rev + 1, activity });
    await ctx.settle();
  }
  await ctx.waitFor(".koe-session-bell");
};

/** Only Koe's question, which names «orbit docs»: no bell. */
const koeAsks = (world: SampleWorld) => {
  world.waiting = [KoeWireFixtures.alert("w-koe", { reason: "escalation", title: "Koe", decisionId: ESCALATION, sessionId: ORBIT_DOCS, projectId: ORBIT, since: minutesAgo(1) })];
};

const MACHINES_SCREENS: readonly ScreenEntry[] = [
  machines("two", () => {}, 2, 2),
  machines("two-active", (world) => sidebarList(world, "active"), 2, 2),
  machines("two-folded", (world) => foldMachines(world, OWN_ENGINE_ID), 2, 2),
  machines("two-bells", () => {}, 2, 2, { then: finishUnseen }),
  machines("two-bells-folded", (world) => foldMachines(world, OWN_ENGINE_ID), 2, 2, { then: finishUnseen }),
  machines("two-bells-in-project", () => {}, 2, 2, {
    then: async (ctx) => {
      await finishUnseen(ctx);
      ctx.app.navigation.enterProject(OWN_ENGINE_ID, LIGHTHOUSE);
      await ctx.waitFor(`${sessionRow(LIGHTHOUSE_WEB)} .koe-session-bell`);
    },
  }),
  machines("two-koe-asks", koeAsks, 2, 2),
  machines("two-koe-asks-folded", (world) => {
    koeAsks(world);
    foldMachines(world, OWN_ENGINE_ID);
  }, 2, 2),
  machines("two-offline", (world) => {
    world.manualRetries = true;
  }, 2, 2, {
    then: async (ctx) => {
      ctx.remote!.stop();
      ctx.booted.connections.get(REMOTE_ENGINE_ID)!.connect();
      await ctx.waitFor('.koe-engine-header[data-card][data-status="failed"]');
      await ctx.settle();
    },
  }),
  machines("three", (world) => world.moreRemotes.push(studioWorld()), 3, 3),
  machines("three-folded", (world) => {
    world.moreRemotes.push(studioWorld());
    foldMachines(world, OWN_ENGINE_ID, REMOTE_ENGINE_ID);
  }, 3, 3),
  machines("three-without-koe", (world) => {
    const studio = studioWorld();
    world.moreRemotes.push({ ...studio, sessions: studio.sessions.filter((session) => session.role !== "orchestrator") });
  }, 3, 3),
  machines("three-low", (world) => world.moreRemotes.push(studioWorld()), 3, 3, { window: SMALL_WINDOW }),
];

export const SCREENS: readonly ScreenEntry[] = [
  // The window as it opens: the sidebar of one engine with both projects and their sessions (running, stopped, one
  // that needs the user), Koe's band pinned at its foot, and the empty centre.
  { name: "window-empty" },
  ...connectionScreens(world => savePanels(world, hsplit([0.54, 0.46], leaf(1, "agent"), leaf(2, "shell")), 1)),
  // The sidebar collapsed with the collapse button: the session takes the whole width, and the button waits at
  // the left of the strip over it, after the room kept for the traffic lights (or with the own buttons elsewhere).
  {
    name: "sidebar-collapsed",
    open: collapsedSidebar,
  },
  // The same two at the small window: the window's buttons of each system (`--os`), the collapse button and
  // the traffic lights all in their place, none over another.
  { name: "window-small", window: SMALL_WINDOW },
  {
    name: "sidebar-collapsed-small",
    window: SMALL_WINDOW,
    open: collapsedSidebar,
  },
  // A right click on a stopped session row: the app's context menu, at the pointer as the system's,
  // with the entries of the row's «…» menu.
  {
    name: "context-menu",
    open: async (ctx) => {
      ctx.app.navigation.enterProject(OWN_ENGINE_ID, LIGHTHOUSE);
      await ctx.waitFor('[data-list="project"] .koe-project-main .koe-session-row');
      await ctx.settle();
      await rightClick(ctx, `.koe-session-row[data-ref="${refKey({ engineId: OWN_ENGINE_ID, sessionId: LIGHTHOUSE_API })}"]`);
      await ctx.waitUntil(() => document.querySelector('.koe-ui-menu[role="menu"]') !== null, "the context menu, still open");
    },
  },
  // The sidebar of two engines, as the Mac's: each group under its engine's machine's card (the computer's
  // symbol, the name, the dot, the arrow that folds it), no engine filter; every Koe pinned at the foot, this computer's
  // first, with its engine's symbol and name under «Koe».
  {
    name: "sidebar-two-engines",
    sample: (world) => {
      world.remote = remoteWorld();
    },
    open: async (ctx) => {
      await ctx.waitUntil(
        () =>
          document.querySelectorAll(".koe-engine-group").length >= 2 &&
          document.querySelectorAll(".koe-sidebar-pinned .koe-band .koe-band-engine").length === 2,
        "two engine groups and both Koes at the foot",
      );
    },
  },
  // The same sidebar in its other states: a machine folded (this computer's hides a session that needs the user, so its
  // card has the bell), the running sessions, a third machine, one without connection, one without Koe yet, and a low
  // window, where the Koes scroll.
  ...MACHINES_SCREENS,
  // This computer's symbol as its engine says it runs on (`EngineInfo.machine`), a laptop or a desktop: under «Koe»
  // with its engine alone, and also in its header with a remote engine, which stays a server though it says laptop.
  ...(["laptop", "desktop"] as const).flatMap((machine): ScreenEntry[] => [
    {
      name: `sidebar-own-${machine}`,
      sample: (world) => {
        world.machine = machine;
      },
      open: async (ctx) => {
        await ctx.waitUntil(() => document.querySelector(`.koe-sidebar-pinned .koe-band-engine svg[data-icon="${machine}computer"]`) !== null, `this computer's Koe under a ${machine}`);
      },
    },
    {
      name: `sidebar-two-engines-${machine}`,
      sample: (world) => {
        world.machine = machine;
        world.remote = { ...remoteWorld(), machine: "laptop" };
      },
      open: async (ctx) => {
        await ctx.waitUntil(
          () =>
            document.querySelector(`.koe-engine-header .koe-engine-icon svg[data-icon="${machine}computer"]`) !== null &&
            document.querySelector('.koe-engine-header .koe-engine-icon svg[data-icon="server.rack"]') !== null,
          `this computer's header under a ${machine} and the remote one's under a server`,
        );
      },
    },
  ]),
  // The same two engines with nothing to list: both headers and one «Sin sesiones» under them, not one per engine.
  {
    name: "sidebar-two-engines-empty",
    sample: (world) => {
      world.projects = [];
      world.sessions = world.sessions.filter((session) => session.role === "orchestrator");
      world.chat = [];
      world.stores["shell"] = { ...world.stores["shell"], selected: undefined };
      const remote = remoteWorld();
      world.remote = { ...remote, projects: [], sessions: [] };
    },
    open: async (ctx) => {
      await ctx.waitUntil(() => document.querySelectorAll(".koe-engine-header").length === 2 && document.querySelectorAll(".koe-sidebar-groups > .koe-empty").length === 1, "two engine headers and one empty text");
    },
  },
  // A session split in three: Agent on the left, Files on its right and Tasks below Files, made with «Dividir…» from the
  // focused panel. No panel has a header of its own (no ⇆, as the Mac): the rail tells the focused panel's tab (accent
  // 15 %) from the other ones (accent 8 %).
  {
    name: "session-split",
    open: async (ctx) => {
      const ref = { engineId: OWN_ENGINE_ID, sessionId: ORBIT_MAIN };
      await ctx.openSession(ORBIT_MAIN, "agent");
      ctx.app.navigation.changePanels(ref, new Set(), { kind: "split", tab: "files", edge: "right" });
      ctx.app.navigation.changePanels(ref, new Set(), { kind: "split", tab: "tasks", edge: "bottom" });
      await ctx.settle();
      await ctx.waitFor(".koe-files-tree");
      await ctx.waitFor(".koe-task-card");
    },
  },
  // «orbit main» in four panels on three levels, a layout the three-panel model of before could not draw: Agent on the
  // left, Files over a row of Tasks and Git on the right. Saved as the app saves it (version 1 of
  // assets/panel-layout/schema.json), so it is the layout read at launch that is drawn.
  {
    name: "session-tree",
    sample: (world) => savePanels(world, fourPanels(), 1),
    open: async (ctx) => {
      await ctx.openSession(ORBIT_MAIN, "agent");
      await ctx.settle();
      await ctx.waitFor(".koe-files-tree");
      await ctx.waitFor(".koe-task-card");
      await ctx.waitUntil(() => document.querySelectorAll(".koe-panel").length === 4, "four panels");
    },
  },
  // Git dragged from the rail over Files, in «orbit main» split in two (Agent | Files), the pointer held a sixth of the
  // way in from each edge of Files and at its middle: the preview of the drop (the half of Files the new panel takes on
  // an edge, the whole panel in the center) and the chip with Git's icon and name at the pointer.
  ...(["left", "right", "top", "bottom", "center"] as const).map(
    (zone): ScreenEntry => ({
      name: `panels-drop-${zone}`,
      sample: (world) => savePanels(world, hsplit([0.5, 0.5], leaf(1, "agent"), leaf(2, "files")), 1),
      open: async (ctx) => {
        await openPanels(ctx, "agent", 2, ".koe-files-tree");
        await dragTabOver(ctx, "git", '.koe-panel[data-tab="files"]', zone);
      },
    }),
  ),
  // Git dragged from the rail to the outer edge of two panels, the right one over Agent stacked on Files and the bottom
  // one under Agent | Files: the preview of the whole side it takes, with the pointer held in the strip along that edge,
  // and the three panels once dropped, Git's with the focus.
  ...(["right", "bottom"] as const).flatMap((side): ScreenEntry[] => {
    const sample = (world: SampleWorld): void => {
      const split = side === "right" ? vsplit : hsplit;
      savePanels(world, split([0.5, 0.5], leaf(1, "agent"), leaf(2, "files")), 1);
    };
    const hold = async (ctx: ScreenContext): Promise<DragPointer> => {
      await openPanels(ctx, "agent", 2, ".koe-files-tree");
      return dragTabToEdge(ctx, "git", side);
    };
    return [
      { name: `panels-edge-${side}`, sample, open: async (ctx) => void (await hold(ctx)) },
      {
        name: `panels-edge-${side}-dropped`,
        sample,
        open: async (ctx) => {
          const held = await hold(ctx);
          document.dispatchEvent(new PointerEvent("pointerup", { ...DRAG_POINTER, button: 0, buttons: 0, clientX: held.x, clientY: held.y }));
          await ctx.waitFor('.koe-panel[data-tab="git"]');
          await ctx.waitUntil(() => document.querySelectorAll(".koe-panel").length === 3 && document.querySelector(".koe-tab-drag-chip") === null, "three panels and no drag");
          await ctx.settle();
        },
      },
    ];
  }),
  // Three panels side by side with the focus on the second (Tasks): its frame, inside its rectangle beside the
  // dividers; the rail marks Tasks as selected and Agent and the shell with the accent. (Files and Git, which keep their
  // side list at its width, squeeze what is beside it in a third of the window.)
  {
    name: "panels-three",
    sample: (world) => savePanels(world, hsplit([0.34, 0.33, 0.33], leaf(1, "agent"), leaf(2, "tasks"), leaf(3, "shell")), 2),
    open: async (ctx) => {
      await openPanels(ctx, "tasks", 3, ".koe-task-card");
      await ctx.waitFor('.koe-terminal-tab[data-terminal="shell"] .xterm-screen');
    },
  },
  // Four panels on three levels with the focus on Tasks, the third: Agent on the left, Files over a row of Tasks and the
  // shell (narrow views that draw well there; Files and Git keep their side list at its width and squeeze the rest).
  {
    name: "panels-four",
    sample: (world) => savePanels(world, hsplit([0.34, 0.66], leaf(1, "agent"), vsplit([0.55, 0.45], leaf(2, "files"), hsplit([0.5, 0.5], leaf(3, "tasks"), leaf(4, "shell")))), 3),
    open: async (ctx) => {
      await openPanels(ctx, "tasks", 4, ".koe-files-tree");
      await ctx.waitFor(".koe-task-card");
    },
  },
  // Three panels stacked: Agent over Files over Git, the focus on Files.
  {
    name: "panels-stacked",
    sample: (world) => savePanels(world, vsplit([0.4, 0.3, 0.3], leaf(1, "agent"), leaf(2, "files"), leaf(3, "git")), 2),
    open: (ctx) => openPanels(ctx, "files", 3, ".koe-files-tree"),
  },
  // session-tree's four panels in the small window, where their minimums do not fit: compact mode, only the focused
  // panel (Agent) whole, with no divider nor frame; the rail still marks the other panels' tabs, and the island has the
  // agent's own buttons but neither the panel's mark nor «Cerrar panel».
  {
    name: "panels-compact",
    window: SMALL_WINDOW,
    sample: (world) => savePanels(world, fourPanels(), 1),
    open: async (ctx) => {
      await openPanels(ctx, "agent", 4, ".koe-files-tree");
      await ctx.waitUntil(() => document.querySelector(".koe-panels[data-compact]") !== null, "compact mode");
    },
  },
  // The island of the focused panel, with two panels or more: the focused tab's icon, small and grey, at the start of
  // the capsule, then the tab's own actions. On the shell (Agent | Shell): one × only, «Cerrar terminal», which also
  // closes its panel, so there is no «Cerrar panel» (assets/panel-layout/island.json).
  {
    name: "island-terminal",
    sample: (world) => savePanels(world, hsplit([0.5, 0.5], leaf(1, "agent"), leaf(2, "shell")), 2),
    open: async (ctx) => {
      await openPanels(ctx, "shell", 2, '.koe-terminal-tab[data-terminal="shell"] .xterm-screen');
      await ctx.waitFor('.koe-session-capsule-mark[data-tab="shell"]');
      await ctx.waitFor('[data-action="close-terminal"]');
    },
  },
  // An image pasted in the agent's terminal of the session of another computer: on its way, and refused by an engine
  // from before the call.
  ...(["pasting", "refused"] as const).map((state): ScreenEntry => {
    const terminals = new FakeTerminals();
    terminals.open(ATLAS_MAIN, "agent", AGENT_OUTPUT);
    return {
      name: `terminal-image-${state}`,
      sample: (world) => {
        world.remote = { ...remoteWorld(), extraDomains: [terminalDomain(terminals)] };
      },
      open: async (ctx) => {
        ctx.remote!.handle(RpcMethods.TerminalPasteImages, () => (state === "pasting" ? NO_ANSWER : new FakeRpcError("unknown_method")));
        const canvas = Object.assign(document.createElement("canvas"), { width: 40, height: 40 });
        const picture = await new Promise<Blob>((done) => canvas.toBlob((blob) => done(blob!), "image/png"));
        setTerminalEnvironment(ctx.app.client, {
          system: { copy: async () => {}, paste: async () => "", images: async () => [new File([picture], "clipboard", { type: "image/png" })], open: async () => {} },
        });
        ctx.app.dispatcher.chooseAgentTerminal({ engineId: REMOTE_ENGINE_ID, sessionId: ATLAS_MAIN }, true);
        await ctx.openSession(ATLAS_MAIN, "agent", REMOTE_ENGINE_ID);
        const terminal = await ctx.waitFor('.koe-terminal[data-phase="live"] .xterm-helper-textarea');
        terminal.dispatchEvent(new KeyboardEvent("keydown", { key: "v", code: "KeyV", ctrlKey: true, bubbles: true, cancelable: true }));
        await ctx.waitFor(state === "pasting" ? ".koe-terminal-pasting" : ".koe-notice");
        await ctx.settle();
      },
    };
  }),
  // On the agent (Agent | Files): its view button and «Vaciar contexto», then «Cerrar panel».
  {
    name: "island-agent",
    sample: (world) => savePanels(world, hsplit([0.5, 0.5], leaf(1, "agent"), leaf(2, "files")), 1),
    open: async (ctx) => {
      await openPanels(ctx, "agent", 2, ".koe-files-tree");
      await ctx.waitFor('.koe-session-capsule-mark[data-tab="agent"]');
      await ctx.waitFor('[data-action="close-panel"]');
    },
  },
  // On the page an agent opened (Agent | Web): one × only, «Cerrar la página», which closes its panel too.
  {
    name: "island-web",
    sample: (world) => {
      withOrbitPage(world);
      savePanels(world, hsplit([0.5, 0.5], leaf(1, "agent"), leaf(2, "web")), 2);
    },
    open: async (ctx) => {
      await openPanels(ctx, "web", 2, ".koe-web-bar");
      await ctx.waitFor('.koe-session-capsule-mark[data-tab="web"]');
    },
  },
  // On Files (Agent | Files): it has no actions of its own, so the mark and «Cerrar panel».
  {
    name: "island-files",
    sample: (world) => savePanels(world, hsplit([0.5, 0.5], leaf(1, "agent"), leaf(2, "files")), 2),
    open: async (ctx) => {
      await openPanels(ctx, "files", 2, ".koe-files-tree");
      await ctx.waitFor('.koe-session-capsule-mark[data-tab="files"]');
      await ctx.waitFor('[data-action="close-panel"]');
    },
  },
  // Every kind of chat entry: bubbles, markdown, tools that succeeded, failed and run, short and long diffs, a
  // subagent and an error.
  {
    name: "chat-full",
    sample: (world) => {
      world.chat = [...world.chat.filter((item) => item.sessionId !== ORBIT_MAIN), ...richChat()];
    },
    open: (ctx) => chatTab(ctx, ORBIT_MAIN, '.koe-chat-entry[data-kind="error"]'),
  },
  // The start of the same chat: the bubbles, the markdown (list, table, code) and the short diff, open.
  {
    name: "chat-markdown",
    sample: (world) => {
      world.chat = [...world.chat.filter((item) => item.sessionId !== ORBIT_MAIN), ...richChat()];
    },
    open: async (ctx) => {
      await chatTab(ctx, ORBIT_MAIN, '.koe-chat-entry[data-kind="error"]');
      const list = await ctx.waitFor(".koe-chat-list");
      list.scrollTop = 0;
      await ctx.settle();
    },
  },
  // The chat's work thread (chatThread.ts): an ACP session and a Claude Code one in chat mode, each working, waiting
  // on a permission and done.
  ...CHAT_THREAD_SCREENS,
  // The chat of «orbit main»: messages both ways, tools, a finished Edit.
  { name: "session-chat", open: (ctx) => chatTab(ctx, ORBIT_MAIN, ".koe-chat-entry") },
  // The same chat on an engine that reports usage, as the Mac's bar: Claude Code's logo with «64 % 3 d 20 h» (the
  // week the engine marks as limiting, and the time to its reset) and the context gauge at 44 %, in one button; no
  // permission mode and no tokens in the bar.
  {
    name: "session-usage",
    sample: usageWorld,
    open: (ctx) => usageBar(ctx),
  },
  // The same bar with voice on in the session: «Modo voz» in green after the usage, as on the Mac.
  {
    name: "session-usage-voice",
    sample: usageWorld,
    open: async (ctx) => {
      await usageBar(ctx);
      showVoice({ engineId: OWN_ENGINE_ID, sessionId: ORBIT_MAIN }, { state: VoiceState.ListeningReady });
      await ctx.waitFor(".koe-agent-tab .koe-voice-indicator");
    },
  },
  // The usage button pressed: the Mac's panel with the account, each week with its reset, when the engine checked,
  // the tokens with the model and the auto-compact window, and «Ver el uso completo».
  {
    name: "session-usage-panel",
    sample: usageWorld,
    open: async (ctx) => {
      await usageBar(ctx);
      await ctx.click('.koe-agent-tab [data-field="usage"]');
      await ctx.waitFor('.koe-usage-panel [data-section="tokens"]');
    },
  },
  // The title's session part pressed: its popover (a flyout on Windows) under it, the part marked, with the session's
  // actions, «Cerrar sesión»'s shortcut and «Limpiar contexto» after a separator.
  {
    name: "session-title-menu",
    sample: usageWorld,
    open: async (ctx) => {
      await usageBar(ctx);
      await ctx.click('.koe-session-header [data-action="session-title"]');
      await ctx.waitFor('.koe-session-actions [data-action="close"]');
    },
  },
  // The main menu of Linux and Windows (`--os gnome` or `windows`; macOS has none): its button over the sidebar
  // pressed, its menu under it with Settings, the shortcuts, the guide, What's new, updates, «Acerca de» and Quit.
  {
    name: "main-menu",
    sample: usageWorld,
    open: async (ctx) => {
      await usageBar(ctx);
      if (ctx.app.windowChrome.os === "macos") return;
      await ctx.click('.koe-window-card-top [data-action="main-menu"]');
      await ctx.waitFor('.koe-main-menu [data-entry="quit"]');
    },
  },
  // The same with the sidebar hidden: the button at the start of the strip, after the one that shows the sidebar.
  {
    name: "main-menu-collapsed",
    sample: usageWorld,
    open: async (ctx) => {
      await usageBar(ctx);
      ctx.app.navigation.setSidebarCollapsed(true);
      await ctx.waitUntil(() => document.querySelector(".koe-window-sidebar") === null, "the sidebar collapsed");
      if (ctx.app.windowChrome.os === "macos") return;
      await ctx.click('.koe-window-strip [data-action="main-menu"]');
      await ctx.waitFor('.koe-main-menu [data-entry="quit"]');
    },
  },
  // The keyboard shortcuts window (the main menu's «Atajos de teclado», Ctrl+?).
  {
    name: "keyboard-shortcuts",
    open: async (ctx) => {
      ctx.app.showKeyboardShortcuts();
      await ctx.waitFor('[data-dialog="keyboard-shortcuts"] [data-group="edit"]');
    },
  },
  // The title's project part pressed: its popover under it, the part marked, «Nueva sesión» and the project's row menu
  // with «Agente del proyecto».
  {
    name: "session-project-menu",
    sample: (world) => {
      usageWorld(world);
    },
    open: async (ctx) => {
      await usageBar(ctx);
      await ctx.click('.koe-session-header [data-action="session-project"]');
      await ctx.waitFor('.koe-project-actions [data-action="new-session"]');
    },
  },
  // The same header with the sidebar hidden: its button at the start of the strip, the title and the view after it.
  {
    name: "session-title-sidebar-collapsed",
    sample: usageWorld,
    open: async (ctx) => {
      await usageBar(ctx);
      ctx.app.navigation.setSidebarCollapsed(true);
      await ctx.waitUntil(() => document.querySelector(".koe-window-sidebar") === null, "the sidebar collapsed");
    },
  },
  // A Codex session that reports tokens only: no gauge and no subscription, only the chart symbol that opens them.
  {
    name: "session-usage-tokens",
    sample: codexUsageWorld,
    open: async (ctx) => {
      await chatTab(ctx, ORBIT_MAIN, ".koe-chat-entry");
      await ctx.waitFor('[data-field="usage"] [data-field="token-usage"]');
      if (document.querySelector('[data-field="context-gauge"]') !== null) throw new Error("a gauge without the agent's percent");
    },
  },
  // The same session on its agent's terminal: the terminal from edge to edge of its panel, the agent's last rows
  // (folder and version) whole at its foot, the project's bar under it. Opened on its chat, the header's view button
  // (which then points at the terminal) takes it there.
  {
    name: "session-terminal",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "agent", ".koe-agent-tab");
      if (document.querySelector('.koe-agent-tab[data-shows="terminal"]') === null) await ctx.click('.koe-session-header [data-action="toggle-view"][data-view="terminal"]');
      await ctx.waitFor('.koe-terminal[data-slot="agent"] .xterm-screen');
      await ctx.settle();
    },
  },
  // The same session's terminal taken by another device (an iPad): the session back on its chat, with no notice, and
  // the header's Terminal to take it back.
  {
    name: "session-terminal-to-another-device",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "agent", ".koe-agent-tab");
      if (document.querySelector('.koe-agent-tab[data-shows="terminal"]') === null) await ctx.click('.koe-session-header [data-action="toggle-view"][data-view="terminal"]');
      await ctx.waitFor('.koe-terminal[data-slot="agent"] .xterm-screen');
      ctx.world.terminals.terminal(ORBIT_MAIN, "agent")?.subscribeNow(new OtherDevice("c-ipad"), 90, 40, true);
      await ctx.waitFor('.koe-agent-tab[data-shows="chat"]');
      await ctx.settle();
    },
  },
  // Koe's rail, as the Mac's hiddenTabs leave it: agent, files and terminal, then knowledge after the divider; neither
  // git (its folder is no repository) nor tasks (it has no project).
  { name: "rail-koe", open: (ctx) => sessionTab(ctx, KOE_ID, "agent", '.koe-session-rail [data-tab="knowledge"]') },
  // The rail of «orbit main» with its badges: Tasks with its pending count, orange as its highest priority is medium,
  // and Git with its changed files in orange; none on the main tab.
  {
    name: "rail-badges",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "agent", '.koe-session-rail [data-tab="tasks"] .koe-ui-badge');
      await ctx.waitFor('.koe-session-rail [data-tab="git"] .koe-ui-badge');
    },
  },
  // «orbit docs» asks for a permission: its card in the chat's work thread.
  { name: "session-prompt", open: (ctx) => chatTab(ctx, ORBIT_DOCS, ".koe-panel-body .koe-thread-permission") },
  // «orbit docs» asks a question with options instead.
  {
    name: "session-question",
    sample: (world) => {
      world.sessions = world.sessions.map((s) => (s.id === ORBIT_DOCS ? { ...s, activity: "waiting_permission", pendingPermission: sampleQuestion()! } : s));
    },
    open: (ctx) => chatTab(ctx, ORBIT_DOCS, ".koe-panel-body .koe-prompt-option"),
  },
  // Koe and the sessions: the messages waiting, a blocked call, a question's route.
  ...KOE_SESSIONS_SCREENS,
  // «Lo que te espera» in the sidebar, as the engine lists it, newest first: an escalation of Koe about a plan, a session
  // blocked by its agent's usage limit, a plan that needs the user through its owner session, a question, a permission
  // and a finished turn; the count on the selector.
  {
    name: "waiting",
    sample: waitingWorld,
    open: async (ctx) => {
      await ctx.waitFor(`.koe-waiting .koe-inbox-item[data-decision-id="${ESCALATION}"]`);
      await ctx.waitFor('.koe-waiting .koe-inbox-item[data-block="usage_limit"]');
    },
  },
  // The escalation of the same list opened to answer it: its options with the recommended one marked, a text, «Hecho».
  {
    name: "waiting-escalation",
    sample: waitingWorld,
    open: async (ctx) => {
      await ctx.click(`.koe-waiting .koe-inbox-item[data-decision-id="${ESCALATION}"] .koe-inbox-row`);
      await ctx.waitFor(`.koe-decision[data-decision-id="${ESCALATION}"] .koe-decision-option[data-recommended="true"]`);
    },
  },
  // «orbit main» blocked by its agent's usage limit: the reason and when it is available again in its status bar.
  {
    name: "session-blocked",
    sample: (world) => {
      world.sessions = world.sessions.map((s) => (s.id === ORBIT_MAIN ? blockedByUsage(s) : s));
    },
    open: (ctx) => chatTab(ctx, ORBIT_MAIN, '.koe-panel-body [data-block="usage_limit"]'),
  },
  // Koe's footprint: «lighthouse web», which Koe looks after, with 🦊 after its name in the sidebar and the header, and a
  // message of Koe with 🦊 in its chat.
  {
    name: "koe-footprint",
    sample: footprintWorld,
    open: async (ctx) => {
      await chatTab(ctx, LIGHTHOUSE_WEB, ".koe-chat-peer-fox");
      await ctx.waitFor(`${sessionRow(LIGHTHOUSE_WEB)} [data-field="koe-footprint"]`);
    },
  },
  // The menu of the row of a session Koe looks after: «La llevo yo» first (on another session, «Llévala tú, Koe»: session-menu).
  {
    name: "koe-footprint-menu",
    sample: footprintWorld,
    open: async (ctx) => {
      await rowMenu(ctx, sessionRow(LIGHTHOUSE_WEB));
      await ctx.waitFor('[role="menu"] [data-action="koe-take"]');
    },
  },
  { name: "settings-notifications", sample: parityWorld, open: (ctx) => notificationsPage(ctx) },
  {
    name: "settings-notifications-disabled",
    sample: (world) => {
      parityWorld(world);
      world.notificationsDisabled = true;
    },
    open: (ctx) => notificationsPage(ctx),
  },
  // Koe's band's «⋯» open: «What Koe did», «About Koe» and the session's actions; no mode.
  {
    name: "koe-menu",
    open: async (ctx) => {
      await ctx.click(".koe-band-menu-button");
      await ctx.waitFor(".koe-band-actions");
    },
  },
  // «About Koe», from that menu: the fox with its paws over who Koe is and the folder of its memory.
  {
    name: "about-koe",
    open: async (ctx) => {
      await ctx.click(".koe-band-menu-button");
      await ctx.click('.koe-band-actions [data-action="about"]');
      await ctx.waitFor(".koe-about-koe .koe-about-koe-fox");
    },
  },
  // «What Koe did», from Koe's band's menu: a message Koe sent with its reason, an answer and an escalation closed.
  {
    name: "koe-log",
    sample: (world) => {
      sidebarList(world, "inbox");
      const at = (minutes: number) => minutesAgo(minutes);
      world.koe.log = [
        autonomyItem("l1", at(5), { kind: "delegation", outcome: "verified", sessionId: ORBIT_MAIN, sessionName: "orbit main", text: "Go on with the sync tests", reason: "It finished its turn with no open question" }),
        autonomyItem("l2", at(30), { kind: "decision", decisionStatus: "answered", text: "Ship the offline sync this week?", answer: "Wait for the docs" }),
        autonomyItem("l3", at(70), { kind: "decision", decisionStatus: "resolved", text: "Plan 3 «Payments»: step #2 is stopped" }),
      ];
    },
    open: async (ctx) => {
      await openKoeLog(ctx);
    },
  },
  // «What Koe did» with a project's context changed by its main session, opened: the lines removed and added.
  {
    name: "koe-log-context",
    sample: (world) => {
      sidebarList(world, "inbox");
      const at = (minutes: number) => minutesAgo(minutes);
      const before = ["# Orbit", "", "A sync engine for field teams.", "Stack: Go and SQLite on the device.", "Tests: table-driven, no mocks of the store.", "Release: every Friday."].join("\n");
      const after = ["# Orbit", "", "A sync engine for field teams.", "Stack: Go and SQLite on the device.", "Tests: table-driven, no mocks of the store.", "Release: when the offline sync is verified.", "Docs: every public change updates docs/sync.md."].join("\n");
      world.koe.log = [
        autonomyItem("c1", at(8), { kind: "project_context", projectId: ORBIT, projectName: "Orbit", sessionId: ORBIT_MAIN, sessionName: "orbit main", contextBefore: before, contextAfter: after }),
        autonomyItem("c2", at(40), { kind: "delegation", outcome: "verified", sessionId: ORBIT_MAIN, sessionName: "orbit main", text: "Go on with the sync tests", reason: "It finished its turn with no open question" }),
      ];
    },
    open: async (ctx) => {
      await openKoeLog(ctx);
      await ctx.click('.koe-log-item[data-item-id="c1"] .koe-log-item-head');
      await ctx.waitFor(".koe-log-context-lines");
    },
  },
  // Koe's chat: a grouped notice of KoeCode about two plans, apart from the user's words.
  {
    name: "chat-koe-notice",
    sample: (world) => {
      world.chat.push(
        KoeWire.userItem("k-01", minutesAgo(12), "What is left on the payments plan?", { sessionId: KOE_ID }),
        KoeWire.assistantItem("k-02", minutesAgo(11), "Step #2 waits for the provider; the rest is going.", { sessionId: KOE_ID }),
        {
          ...KoeWire.item("k-03", 1, minutesAgo(4), "peer", { sessionId: KOE_ID }),
          peer: {
            messageId: "notice-1",
            text: "Plan 3 «Payments»\n· Step #2 «Checkout» is stopped: it needs the provider.\n\nPlan 4 «Offline sync»\n· Finished: 6 of 6 steps done.",
            outgoing: false,
            peerKind: "app",
          },
        },
      );
    },
    open: (ctx) => chatTab(ctx, KOE_ID, '.koe-chat-entry[data-peer-kind="app"]'),
  },
  // The tree with a folder open and a file in the editor.
  {
    name: "files",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "files", ".koe-files-tree");
      for (const path of ["server", "server/main.go"]) await ctx.click(`[data-path="${ORBIT_ROOT}/${path}"] > [role="treeitem"]`);
      await ctx.monacoDrawn(".koe-files-editor");
    },
  },
  // The questions of a file with unsaved changes: saving it once another program changed it, and closing its tab.
  {
    name: "files-overwrite",
    sample: (world) => void (world.files.fresh = true),
    open: async (ctx) => {
      await typeInFile(ctx);
      ctx.world.git.edit(ORBIT_ROOT, "server/main.go", "package main\n");
      await ctx.click('.koe-files [data-action="save"]');
      await ctx.waitFor('[role="alertdialog"]');
    },
  },
  {
    name: "files-close",
    open: async (ctx) => {
      await typeInFile(ctx);
      await ctx.click(".koe-files-tabs .koe-ui-tab-strip-close");
      await ctx.waitFor('[role="alertdialog"]');
    },
  },
  {
    name: "quit-unsaved",
    open: async (ctx) => {
      await typeInFile(ctx);
      void ctx.app.requestQuit();
      await ctx.waitFor(".koe-quit-unsaved");
    },
  },
  // A file outside the project's folder that the agent opened (`editor.open_file`), beside the project's tree.
  {
    name: "files-outside",
    sample: (world) => {
      world.files.seed({ [OUTSIDE_FILE]: "# Launch plan\n\n- Review the website's texts\n- Write the release note\n- Tell the beta testers\n" });
      world.files.opened.add(OUTSIDE_FILE);
    },
    open: async (ctx) => {
      await ctx.openSession(ORBIT_MAIN);
      const params = new Map(Object.entries({ session_id: ORBIT_MAIN, path: OUTSIDE_FILE }).map(([key, value]) => [key, KoeValue.of(value)]));
      await ctx.app.composition.protocol.deviceRpc.answer(OWN_ENGINE_ID, "editor.open_file", params, new AbortController().signal);
      await ctx.waitFor(".koe-files-tree");
      await ctx.monacoDrawn(".koe-files-editor");
    },
  },
  // A PDF of the remote engine «build-box», brought by chunks to a copy and shown by the PDF viewer: its first page.
  {
    name: "files-pdf",
    sample: remoteFiles,
    open: async (ctx) => {
      await remoteFile(ctx, "docs/sync-report.pdf");
      await ctx.waitFor('.koe-files-pdf-page[data-page="1"] canvas');
      await ctx.waitUntil(() => pdfPagePainted() > 0, "the PDF's first page painted", 15_000);
      // pdf.js paints the text after the shapes: wait until the page stays the same for half a second.
      let last = -1;
      let since = performance.now();
      await ctx.waitUntil(() => {
        const now = pdfPagePainted();
        if (now !== last) {
          last = now;
          since = performance.now();
        }
        return performance.now() - since >= 500;
      }, "a settled PDF page");
    },
  },
  // A 38 MB video of the remote engine half way through its download: the bar with «x of y» and «Cancel».
  {
    name: "files-download",
    sample: remoteFiles,
    open: async (ctx) => {
      ctx.previews.holdFrom = 9 * 512 * 1024;
      await remoteFile(ctx, "media/demo.mp4");
      const held = () => document.querySelector('[data-note="downloading"] [role="progressbar"]')?.getAttribute("aria-valuenow") === String(9 * 512 * 1024);
      await ctx.waitUntil(held, "the download held at 9 chunks");
      await ctx.waitFor('[data-action="preview-cancel"]');
    },
  },
  // A Word document of the remote engine: no viewer inside, so its notice offers «Open with default app».
  {
    name: "files-docx",
    sample: remoteFiles,
    open: async (ctx) => {
      await remoteFile(ctx, "docs/proposal.docx");
      await ctx.waitFor('[data-action="open-with-default-app"]');
    },
  },
  // The repository with changes, the first one's diff open.
  {
    name: "git",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "git", ".koe-git-row");
      await ctx.click('.koe-git-row[data-path$="sync/queue.ts"]');
      await ctx.waitFor('.koe-git-diff[data-hidden="false"]');
      await ctx.monacoDrawn(".koe-git-diff");
    },
  },
  // The shell of «orbit main», with output.
  { name: "terminal", open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "shell", ".xterm-rows", "passed") },
  // The processes dock open on the running dev server.
  {
    name: "processes",
    open: async (ctx) => {
      await chatTab(ctx, ORBIT_MAIN, ".koe-chat-entry");
      await ctx.click(".koe-process-chip-open");
      await ctx.waitFor(".koe-process-dock");
    },
  },
  // The project bar with more processes than fit, beside the project's open plan: the failed and the running first.
  {
    name: "project-bar-many",
    window: SMALL_WINDOW,
    sample: manyProcesses,
    open: (ctx) => chatTab(ctx, ORBIT_MAIN, ".koe-chat-entry"),
  },
  // The Web tab of «orbit main» on the dev server's page: the toolbar, and the surface the page webview would cover.
  {
    name: "web",
    sample: withOrbitPage,
    open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "web", ".koe-web-bar"),
  },
  // The Web tab of «atlas main», a session of the remote engine «build-box», whose agent opened its dev server's page:
  // the engine's tunnel refused the main frame because nothing listens on that port.
  refusedPage("web-port-not-served", "port_not_served"),
  // The same page when the engine's tunnels are at their limit (its 429 or 503).
  refusedPage("web-too-many-connections", "too_many_connections"),
  // The same page when the engine's connection is gone.
  refusedPage("web-engine-offline", "engine_offline"),
  // The same page on a remote engine that opens no loopback tunnels (an older version): «update the engine».
  {
    name: "web-update-engine",
    sample: (world) => {
      world.remote = remoteWithPage([]);
    },
    open: (ctx) => sessionTab(ctx, ATLAS_MAIN, "web", '[data-refusal="update_engine"]', undefined, REMOTE_ENGINE_ID),
  },
  {
    name: "plan",
    open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-step-row"),
  },
  // The Plan tab of a project without plans.
  {
    name: "plan-empty",
    sample: (world) => world.plans.remove(ORBIT_PLAN_ID),
    open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "plan", '.koe-plan[data-state="empty"]'),
  },
  // The table of a plan made of steps: its blocks folded, a contract that waits for the person in one of
  // those that run at once.
  {
    name: "plan-steps",
    sample: (world) => stepsPlan(world, "running"),
    open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-step-row"),
  },
  // A block of it unfolded: its contract, a construction its agent split in pieces, a review that did not pass, its
  // correction and the review of that.
  {
    name: "plan-steps-block",
    sample: (world) => stepsPlan(world, "running"),
    open: openStepsBlock,
  },
  // The same plan when it is done: all reviewed, and its card to integrate it; the rest of its data unfolded.
  {
    name: "plan-steps-done",
    sample: (world) => stepsPlan(world, "completed"),
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-step-row");
      await ctx.click('[data-action="more-data"]');
      await ctx.waitFor("[data-datum]");
    },
  },
  // The detail of a step beside the table: the contract that waits, opened from its card.
  {
    name: "plan-step-contract",
    sample: (world) => stepsPlan(world, "running"),
    open: openStepContract,
  },
  // That of a review that did not pass, with what followed it and its verdict.
  {
    name: "plan-step-review",
    sample: (world) => stepsPlan(world, "running"),
    open: async (ctx) => {
      await openStepsBlock(ctx);
      await ctx.click('.koe-plan-step-row[data-step="13"]');
      await ctx.waitFor('[data-reads="verdict"]');
    },
  },
  // The same in the smallest window, where the table lays itself out by the width it has left.
  {
    name: "plan-steps-small",
    window: SMALL_WINDOW,
    sample: (world) => stepsPlan(world, "running"),
    open: openStepsBlock,
  },
  // The header there, with a title of several lines: its state, that it has changes no review covers and its action are
  // read whole, on their own line.
  {
    name: "plan-steps-small-header",
    window: SMALL_WINDOW,
    sample: (world) => stepsPlan(world, "running", { title: "La biblioteca de recetas en todos los dispositivos, también sin conexión", unreviewed: true }),
    open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-state-row"),
  },
  // A step's detail there: it covers the tab, with no room for both.
  {
    name: "plan-step-small",
    window: SMALL_WINDOW,
    sample: (world) => stepsPlan(world, "running"),
    open: openStepContract,
  },
  { name: "tasks", open: (ctx) => sessionTab(ctx, ORBIT_MAIN, "tasks", ".koe-task-card") },
  // The detail of the task in progress: a popover beside its card, as tall as its content (the Mac's popover).
  {
    name: "tasks-detail",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "tasks", '.koe-tasks[data-layout="wide"] .koe-task-card');
      await ctx.click(`.koe-task-card[data-task-id="${TASK_IN_PROGRESS}"] .koe-task-title`);
      await ctx.waitFor(`.koe-ui-popover.koe-task-detail[data-presentation="popover"][data-task-id="${TASK_IN_PROGRESS}"]`);
    },
  },
  // The same detail in the narrow board (a window that leaves the tasks panel under 640): a sheet over the window, as
  // tall as its content (the Mac's compact-width sheet).
  {
    name: "tasks-detail-narrow",
    window: NARROW_TASKS_WINDOW,
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "tasks", '.koe-tasks[data-layout="narrow"] .koe-task-columns-picker');
      await ctx.click('.koe-task-columns-picker [data-column="in_progress"]');
      await ctx.click(`.koe-task-card[data-task-id="${TASK_IN_PROGRESS}"] .koe-task-title`);
      await ctx.waitFor(`.koe-ui-dialog .koe-task-detail[data-presentation="sheet"][data-task-id="${TASK_IN_PROGRESS}"]`);
    },
  },
  // The Context tab: the context pinned and the project's knowledge, one procedure selected and a note written by a
  // session waiting for review; the pointer rests on another row.
  {
    name: "context",
    hover: '.koe-knowledge-entry[data-entry="k-0003"] .koe-knowledge-row-button',
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "context", ".koe-knowledge-entry");
      await ctx.click('.koe-knowledge-entry[data-entry="k-0001"] .koe-knowledge-row-button');
      await ctx.waitFor(".koe-knowledge-document");
    },
  },
  // The Context tab of a project with neither context nor knowledge: «Escribir el contexto», «Sin entradas» and «Añadir».
  {
    name: "context-empty",
    open: (ctx) => sessionTab(ctx, PIXEL_GARDEN_MAIN, "context", ".koe-knowledge-list-empty"),
  },
  // The Knowledge tab is only on Koe's session: Koe's knowledge, a procedure written by Koe selected, waiting for
  // review; the pointer rests on another row.
  {
    name: "knowledge",
    hover: '.koe-knowledge-entry[data-entry="k-0104"] .koe-knowledge-row-button',
    open: async (ctx) => {
      await sessionTab(ctx, KOE_ID, "knowledge", ".koe-knowledge-entry");
      await ctx.click('.koe-knowledge-entry[data-entry="k-0103"] .koe-knowledge-row-button');
      await ctx.waitFor(".koe-knowledge-document");
    },
  },
  // The editor of a procedure of Koe's knowledge.
  {
    name: "knowledge-edit",
    open: async (ctx) => {
      await sessionTab(ctx, KOE_ID, "knowledge", ".koe-knowledge-entry");
      await ctx.click('.koe-knowledge-entry[data-entry="k-0102"] .koe-knowledge-row-button');
      await ctx.waitFor(".koe-knowledge-document");
      await ctx.click(".koe-knowledge-detail-title .koe-ui-button");
      await ctx.waitFor('.koe-knowledge-entry-detail[data-editing="true"] .koe-knowledge-editor');
    },
  },
  // The MCP tab: servers of every origin (user, project, local), one disabled, one that differs in a folder, the tools
  // of one open with a tool just denied, and the offer to restart the sessions that follows the change.
  {
    name: "mcp",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", ".koe-mcp-server");
      await ctx.click('.koe-mcp-server[data-server="orbit-db"] .koe-mcp-actions button');
      await menuItem(ctx, "Show tools");
      await ctx.click('.koe-mcp-server[data-server="orbit-db"] [role="switch"][aria-label="schema"]');
      await ctx.waitFor('.koe-mcp-tool[data-denied="true"]');
      await ctx.waitFor(".koe-mcp-restart");
      // The closed menu gives the focus back to its button: the shot is of the page at rest, without a focus ring.
      (document.activeElement as HTMLElement | null)?.blur();
      await ctx.settle();
    },
  },
  // The editor of the local server, with its secret value hidden.
  {
    name: "mcp-editor",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", ".koe-mcp-server");
      await ctx.click('.koe-mcp-server[data-server="notes-search"] .koe-mcp-actions button');
      await menuItem(ctx, "Edit");
      await ctx.waitFor(".koe-mcp-editor .koe-mcp-editor-body");
    },
  },
  // The MCP tab with servers of the project's own: «De este proyecto» first,
  // with one of the project's own lacking its key and a local one left in Claude Code's configuration, the header's
  // «Añadir servidor», a global SSE server Codex skips, and the footer.
  {
    name: "mcp-store",
    sample: mcpStoreWorld,
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", '.koe-mcp-server[data-server="payments"]');
      await ctx.settle();
    },
  },
  // «Guardar en el proyecto»: the «…» menu of the local server left in Claude Code's configuration, open.
  {
    name: "mcp-store-save",
    sample: mcpStoreWorld,
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", '.koe-mcp-server[data-server="notes-search"]');
      await ctx.click('.koe-mcp-server[data-server="notes-search"] .koe-mcp-actions button');
      await ctx.waitFor('[role="menu"] [role^="menuitem"]');
      await ctx.settle();
    },
  },
  // A «Guardar en el proyecto» whose second part failed: notes-search is the project's own, its copy still in Claude
  // Code's configuration (`local_copy`), so the row keeps the mark and its menu the action, which removes the copy.
  {
    name: "mcp-store-copy-left",
    sample: mcpCopyLeftWorld,
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", '.koe-mcp-server[data-server="notes-search"] .koe-mcp-local-note');
      await ctx.click('.koe-mcp-server[data-server="notes-search"] .koe-mcp-actions button');
      await ctx.waitFor('[role="menu"] [role^="menuitem"]');
      await ctx.settle();
    },
  },
  // The same tab in a window tall enough for the whole list: «Integrado» and the footer under the global servers.
  {
    name: "mcp-store-end",
    sample: mcpStoreWorld,
    window: { ...HARNESS_WINDOW, height: 1120 },
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", '.koe-mcp-server[data-server="payments"]');
      await ctx.waitFor(".koe-mcp-footer");
      await ctx.settle();
    },
  },
  // «Falta un valor» opens the editor on the missing value.
  {
    name: "mcp-store-missing",
    sample: mcpStoreWorld,
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "mcp", '.koe-mcp-server[data-server="payments"]');
      await ctx.click('.koe-mcp-server[data-server="payments"] .koe-mcp-missing');
      await ctx.waitFor(".koe-mcp-editor .koe-mcp-editor-body");
    },
  },
  // Settings › Servidores MCP of that world: its footer says a server one project needs goes in that project's tab.
  {
    name: "settings-mcp-store",
    sample: mcpStoreWorld,
    open: async (ctx) => {
      await settings(ctx, "mcp");
      await ctx.waitFor(".koe-mcp-user [data-server]");
    },
  },
  { name: "settings-general", sample: parityWorld, open: (ctx) => settings(ctx, "general") },
  ...["list", "paste", "edit", "review", "many", "added", "error", "pending", "offline", "remove", "destination"].map((stage): ScreenEntry => ({
    name: stage === "list" ? "settings-mcp" : `settings-mcp-${stage}`,
    sample: world => {
      devicesWorld(world);
      world.mcp.user.clear();
      world.mcp.user.set("docs", {type:"stdio",command:"npx",args:["-y","docs-mcp","--local"],env:new Map([["DOCS_TOKEN","demo-only"]])});
      world.mcp.user.set("events", {type:"sse",url:"https://events.example.com/sse", headers:new Map([["Authorization","demo-only"]])});
      world.mcp.user.set("reports",{type:"http",url:"https://reports.example.com/mcp",headers:new Map([["Token",""]])});
      world.mcp.off.add("reports");
      if (stage === "pending") world.mcp.pendingSessionIds = [ORBIT_MAIN, LIGHTHOUSE_WEB];
      if (stage !== "error") world.mcp.preview = (["many", "added"].includes(stage) ? ["maps","weather"] : ["maps"]).map(name => ({
        name, origin:"user", enabled:true, disabled:false, overrides:false,
        definition:{type:"http",url:`https://${name}.example.org/mcp`},
      }));
    },
    open: async ctx => {
      await settings(ctx,"mcp");
      await ctx.waitFor('.koe-mcp-user [data-server="docs"]');
      if (stage === "offline") {await ctx.offline(); return;}
      if (stage === "edit" || stage === "remove" || stage === "destination") {
        await ctx.click(stage === "destination" ? '[data-server="events"] button' : '[data-server="docs"] button');
        const line = await ctx.waitFor("[data-mcp-line]");
        if (stage === "remove") await ctx.click(".koe-mcp-delete");
        if (stage === "destination") {
          Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(line,"https://maps.example.org/mcp");
          line.dispatchEvent(new Event("input",{bubbles:true}));
          await ctx.waitFor('.koe-mcp-editor [role="note"]');
        }
        return;
      }
      if (stage === "list" || stage === "pending") return;
      await ctx.click('.koe-mcp-user .koe-ui-form-row-label button');
      const field = await ctx.waitFor("[data-mcp-paste]");
      if (stage === "paste") return;
      const text = stage === "error" ? '{"mcpServers":' : JSON.stringify({mcpServers:Object.fromEntries(ctx.world.mcp.preview.map(s=>[s.name,s.definition]))});
      Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype,"value")!.set!.call(field,text);
      field.dispatchEvent(new Event("input",{bubbles:true}));
      await ctx.settle();
      await ctx.click(".koe-ui-dialog-primary");
      await ctx.waitFor(stage === "error" ? '[role="alert"]' : ["many", "added"].includes(stage) ? "[data-mcp-choices]" : "[data-mcp-line]");
      if (stage === "added") {
        await ctx.click("[data-mcp-choices] [data-navigates]");
        await ctx.waitFor("[data-mcp-line]");
        await ctx.click(".koe-ui-dialog-primary");
        await ctx.waitFor("[data-mcp-choices]");
      }
    },
  })),
  // Settings › Agentes with the agent catalogue and settings, and «Nueva sesión» with one agent.
  ...AGENTS_SCREENS,
  // The walk through Settings and back, a step per capture, each taken with the window's own rows and buttons: the
  // session, «Ajustes» at the foot, Engines in the sidebar, an engine in the list, and the island's back twice. The
  // fifth shows what the third does, and the sixth what the first does.
  ...SETTINGS_WALK.map((step, index): ScreenEntry => ({ name: `settings-walk-${index + 1}-${step.name}`, sample: devicesWorld, open: (ctx) => settingsWalk(ctx, index + 1) })),
  // The stack's menu: the back button held down on the engine's page, the list first and the session last.
  {
    name: "settings-back-menu",
    sample: devicesWorld,
    open: async (ctx) => {
      await settingsWalk(ctx, 4);
      const back = await ctx.waitFor(SETTINGS_BACK);
      back.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, pointerType: "mouse" }));
      await ctx.waitFor('.koe-ui-menu [data-back-steps="2"]');
      back.dispatchEvent(new PointerEvent("pointerup", { bubbles: true, pointerType: "mouse" }));
      back.click();
      await ctx.settle();
      await ctx.waitUntil(() => document.querySelector(".koe-ui-menu") !== null && document.querySelector(".koe-engine-page") !== null, "the menu open over the page");
    },
  },
  // The engine's page in the small window with the sidebar collapsed: the island whole between the window's buttons;
  // and with a name that leaves no room for the breadcrumbs, cut from their start.
  { name: "settings-engine-small", window: SMALL_WINDOW, sample: devicesWorld, open: engineWithoutSidebar },
  {
    name: "settings-engine-small-long-name",
    window: SMALL_WINDOW,
    sample: (world) => {
      devicesWorld(world);
      world.remote = { ...remoteWorld(), engineName: "build-box of the rendering team, second floor, by the lab" };
    },
    open: engineWithoutSidebar,
  },
  // Each engine's header with its computer's symbol in its colour: the own engine blue, «build-box»
  // purple, and «media-server», which nothing answers, orange as it said last, with its grey dot.
  {
    name: "sidebar-engines-color",
    sample: (world) => {
      devicesWorld(world);
      world.engineColor = "blue";
      if (world.remote !== undefined) world.remote.engineColor = "purple";
      world.offlineEngines.splice(0, world.offlineEngines.length, ...world.offlineEngines.map((engine) => ({ ...engine, color: "orange" as const })));
    },
    open: async (ctx) => {
      await ctx.waitUntil(() => document.querySelectorAll(".koe-engine-group").length >= 2 && document.querySelectorAll(".koe-engine-tag[data-color]").length >= 2, "two tinted engine groups");
    },
  },
  // The own engine's page: «Color» under its name, its colour marked.
  {
    name: "settings-engines-color",
    sample: (world) => {
      devicesWorld(world);
      world.engineColor = "teal";
    },
    open: (ctx) => enginePage(ctx, OWN_ENGINE_ID, '[data-fact="color"]'),
  },
  // The own engine's page: «Cambiar nombre» among its actions.
  {
    name: "settings-engines-rename",
    sample: (world) => {
      devicesWorld(world);
    },
    open: (ctx) => enginePage(ctx, OWN_ENGINE_ID, '[data-field="engine-name"]'),
  },
  // Test delivery on linked devices, including one without notifications enabled.
  {
    name: "settings-engine-alerts",
    window: { width: 1280, height: 980, scale: 2 },
    sample: (world) => {
      devicesWorld(world);
      world.engineSettings.alerts = {
        relay: true,
        devices: [
          { deviceId: SAMS_PHONE.deviceId, name: SAMS_PHONE.name, provider: "apns", environment: "production", registeredAt: minutesAgo(3 * 24 * 60) },
          { deviceId: SAMS_TABLET.deviceId, name: SAMS_TABLET.name, provider: "apns", environment: "development", registeredAt: minutesAgo(2 * 24 * 60) },
          { deviceId: "d0000000-0000-4000-8000-000000000003", name: "Pixel 9", provider: "fcm", registeredAt: minutesAgo(90) },
          { deviceId: "d0000000-0000-4000-8000-000000000004", name: "Work laptop" },
        ],
      };
      world.engineSettings.alertsTest = {
        pushDeliveries: [
          { deviceId: SAMS_PHONE.deviceId, result: "sent" },
          { deviceId: SAMS_TABLET.deviceId, result: "no_permit" },
          { deviceId: "d0000000-0000-4000-8000-000000000003", result: "sent" },
        ],
      };
    },
    open: async (ctx) => {
      await notificationsPage(ctx);
      await ctx.waitFor('[data-group="push-alerts"] [data-action="test-alert"]');
      await ctx.click('[data-group="push-alerts"] [data-action="test-alert"]');
      const results = await ctx.waitFor('[data-group="push-alerts"] [data-alerts-outcome="tested"]');
      results.scrollIntoView({ block: "end" });
    },
  },
  // Conversation with and without local speech models.
  ...[false, true].map((empty): ScreenEntry => ({
    name: empty ? "settings-voice-empty" : "settings-voice",
    window: { ...HARNESS_WINDOW, height: 1440 },
    sample: () => { harnessVoice.download = empty ? "absent" : null; },
    open: async (ctx) => {
      await settings(ctx, "conversation");
      await ctx.waitFor('[data-setting="other-session-tone"]');
      await ctx.settle();
    },
  })),
  // The first page of the welcome, on a computer that has not seen it.
  {
    name: "welcome",
    sample: welcomeWorld,
    open: async (ctx) => {
      await ctx.waitFor(".koe-welcome-compatible img");
      await ctx.waitFor('.koe-welcome-page[data-page="start"]');
    },
  },
  // The window before there is any session, once the engine said so: the empty home, its two states and its dialogs.
  ...HOME_SCREENS,
  // The guide over the window, on the MCP page: the index as the sidebar (sections, a symbol per page, the page
  // selected) and the page under the Mac's illustration.
  {
    name: "guide",
    open: async (ctx) => {
      await sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-step-row");
      await ctx.click('[data-action="open-guide"]');
      await ctx.click('[data-dialog="guide"] [data-guide-page="mcp"]');
      await ctx.waitFor('[data-dialog="guide"] [data-guide-shown="mcp"] .koe-distribution-guide-art img');
      await ctx.settle();
    },
  },
  // Settings › Devices and Advanced, the voice bar's states, the other welcome pages, pairing and the voice test.
  ...ENGINES_VOICE_SCREENS,
  ...ACCOUNT_SCREENS,
  // The session's chat bar in the chat, in voice mode, offline and away from the chat.
  ...CHAT_BAR_SCREENS,
  {
    ...imageScreen("narrow", 3, (world) => {
      world.plans.remove(ORBIT_PLAN_ID);
      manyProcesses(world);
    }),
    window: SMALL_WINDOW,
  },
  // «New session», «New project», the folder browser and «Project agent».
  ...NEW_SESSION_SCREENS,
  // A Claude Code session that resumed and shows, at its start, the offer of its fullscreen renderer in its terminal:
  // starting, waiting for the user on its startup dialog, read from the terminal. The chat says to answer it in the
  // agent's terminal; the terminal shows the offer under the band of the block.
  { name: "session-startup-dialog", sample: startupDialogWorld, open: (ctx) => chatTab(ctx, ORBIT_MAIN, '.koe-prompt-card[data-terminal="startup_dialog"]') },
  {
    name: "session-startup-dialog-terminal",
    sample: startupDialogWorld,
    open: async (ctx) => {
      // The live terminal, then its frames: its rows are not in the page here, so its text is not waited for.
      await sessionTab(ctx, ORBIT_MAIN, "agent", '.koe-terminal[data-slot="agent"][data-phase="live"] .xterm-screen');
      await ctx.settle();
    },
  },
  // The sidebar's lists, the inside of a project, its foot, the rows' menus and «+»'s.
  ...SIDEBAR_SCREENS,
  // The destructive confirmation of deleting a session, from its row's menu.
  {
    name: "confirm-dialog",
    open: async (ctx) => {
      ctx.app.navigation.enterProject(OWN_ENGINE_ID, LIGHTHOUSE);
      await rowMenu(ctx, sessionRow(LIGHTHOUSE_API));
      await ctx.click('.koe-session-actions [data-action="delete"]');
      await ctx.waitFor(".koe-confirm");
    },
  },
  {
    name: "controls",
    // Every bare control as base.css draws it, and the icons; the focus ring on one button.
    render: () => createElement(ControlsGallery),
    focus: FOCUSED_CONTROL,
  },
  // The shared controls of @koe/shell (ui/), each screen within the window: buttons; fields and choices; status.
  galleryScreen("primitives-buttons", BUTTON_SECTIONS),
  galleryScreen("primitives-inputs", INPUT_SECTIONS),
  galleryScreen("primitives-status", STATUS_SECTIONS),
  // The focus ring of a keyboard-focused Button.
  galleryScreen("primitives-focus", FOCUS_SECTIONS, { focus: FOCUSED_BUTTON }),
  // The structure primitives: rows (one hovered, one focused), headers, bars and the forms in a settings page.
  galleryScreen("structure", STRUCTURE_SECTIONS, { focus: FOCUSED_ROW, hover: HOVERED_ROW }),
  // The tab rail in every state (one tab hovered, one focused) and both tab strips.
  galleryScreen("structure-tabs", TAB_SECTIONS, { focus: FOCUSED_RAIL_TAB, hover: HOVERED_RAIL_TAB }),
  // The open overlays: a destructive confirmation over a lower dialog, a menu, a popover.
  galleryScreen("structure-dialog", DIALOG_SECTIONS),
  galleryScreen("structure-menu", MENU_SECTIONS),
  galleryScreen("structure-popover", POPOVER_SECTIONS),
  // Koe's fox in each phase of its life, drawn still in that pose: the harness's reduced motion keeps it at rest elsewhere.
  // At the harness's scale 2, then at 1 and at 1.5 (Windows at 150 %, GNOME's fractional scaling), where every art
  // pixel is rounded to whole screen pixels.
  galleryScreen("koe-fox", KOE_FOX_SECTIONS),
  { ...galleryScreen("koe-fox-1x", KOE_FOX_SECTIONS), window: { ...HARNESS_WINDOW, scale: 1 } },
  { ...galleryScreen("koe-fox-1-5x", KOE_FOX_SECTIONS), window: { ...HARNESS_WINDOW, scale: 1.5 } },
  galleryScreen("devices-art", DEVICES_ART_SECTIONS),
  { ...galleryScreen("devices-art-1x", DEVICES_ART_SECTIONS), window: { ...HARNESS_WINDOW, scale: 1 } },
];

/** The dev server's page of «atlas main» on the remote engine: a loopback address of that engine's computer. */
const ATLAS_PAGE = "http://localhost:5173/";

/** The remote engine «build-box» with `capabilities`, its «atlas main» showing its dev server's page. */
function remoteWithPage(capabilities: readonly Capability[]): RemoteWorld {
  const remote = remoteWorld();
  return {
    ...remote,
    capabilities,
    sessions: remote.sessions.map((s) => (s.id === ATLAS_MAIN ? { ...s, webView: { url: ATLAS_PAGE, title: "Atlas", presentation: "split" } } : s)),
  };
}

/**
 * The screen `name`: «atlas main»'s page on the remote engine «build-box», whose tunnel refused its main frame for
 * `cause` (the refusal the proxy records, from the engine's answer).
 */
function refusedPage(name: string, cause: "port_not_served" | "too_many_connections" | "engine_offline"): ScreenEntry {
  return {
    name,
    sample: (world) => {
      world.remote = remoteWithPage(["localhost_tunnel"]);
    },
    open: async (ctx) => {
      await ctx.openSession(ATLAS_MAIN, "web", REMOTE_ENGINE_ID);
      const pages = ctx.pageWebViews;
      const remotePage = () => [...pages.pages.values()].find((page) => page.remoteEngine === REMOTE_ENGINE_ID);
      await ctx.waitUntil(() => remotePage() !== undefined, "the remote engine's page webview");
      const id = remotePage()!.id;
      pages.emit(id, { kind: "page_load", phase: "started", url: ATLAS_PAGE });
      pages.emit(id, { kind: "main_frame_refused", url: ATLAS_PAGE, port: 5173, cause });
      await ctx.waitFor(`[data-refusal="${cause}"]`);
    },
  };
}

const OUTSIDE_FILE = "/home/sam/documents/launch-plan.md";

/** The remote engine «build-box» with the files of «atlas main» the preview screens open (previews.ts). */
function remoteFiles(world: SampleWorld): void {
  world.remote = {
    ...remoteWorld(),
    files: new FakeFiles().seed({
      [`${ATLAS_ROOT}/README.md`]: "# Atlas\n\nThe deploy service.\n",
      [`${ATLAS_ROOT}/docs/proposal.docx`]: sampleDocx(),
      [`${ATLAS_ROOT}/docs/sync-report.pdf`]: sampleReport(),
      [`${ATLAS_ROOT}/media/demo.mp4`]: sampleVideo(),
    }),
  };
}

/** The Files tab of «atlas main» on the remote engine, with the file `relative` (one folder deep) open. */
async function remoteFile(ctx: ScreenContext, relative: string): Promise<void> {
  await sessionTab(ctx, ATLAS_MAIN, "files", ".koe-files-tree", undefined, REMOTE_ENGINE_ID);
  const folder = relative.slice(0, relative.indexOf("/"));
  for (const path of [folder, relative]) await ctx.click(`[data-path="${ATLAS_ROOT}/${path}"] > [role="treeitem"]`);
}

/** How many dark pixels the PDF's first page has painted (0 before it paints). */
function pdfPagePainted(): number {
  const canvas = document.querySelector<HTMLCanvasElement>('.koe-files-pdf-page[data-page="1"] canvas');
  if (canvas === null || canvas.width === 0 || canvas.height === 0) return 0;
  const pixels = canvas.getContext("2d")?.getImageData(0, 0, canvas.width, canvas.height).data;
  let dark = 0;
  for (let i = 0; pixels !== undefined && i < pixels.length; i += 16) if (pixels[i]! < 128 && pixels[i + 3]! > 0) dark += 1;
  return dark;
}

/** The Plan tab on the plan of steps, with the block whose review needed a correction unfolded. */
async function openStepsBlock(ctx: ScreenContext): Promise<void> {
  await sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-step-row");
  await ctx.click('.koe-plan-step-row[data-step="10"] [data-action="toggle-block"]');
  const table = await ctx.waitFor('.koe-plan-step-row[data-step="13"]');
  table.closest(".koe-plan-steps")?.scrollIntoView({ block: "start" });
}

/** The Plan tab on the plan of steps, with the detail of the contract that waits, read. */
async function openStepContract(ctx: ScreenContext): Promise<void> {
  await sessionTab(ctx, ORBIT_MAIN, "plan", ".koe-plan-step-row");
  await ctx.click('[data-action="open-stop"]');
  await ctx.waitFor('[data-reads="contract"]');
}

/** A file of «orbit main» in the editor, with a line typed in Monaco and not saved. */
async function typeInFile(ctx: ScreenContext): Promise<void> {
  await sessionTab(ctx, ORBIT_MAIN, "files", ".koe-files-tree");
  for (const path of ["server", "server/main.go"]) await ctx.click(`[data-path="${ORBIT_ROOT}/${path}"] > [role="treeitem"]`);
  await ctx.monacoDrawn(".koe-files-editor");
  const frame = await ctx.waitFor(".koe-files-editor iframe[data-monaco-page]");
  const page = (frame as HTMLIFrameElement).contentWindow as unknown as { eval(code: string): void };
  page.eval(`editor.setPosition({ lineNumber: 10, column: 1 }); editor.trigger("keyboard", "type", { text: "// Every change goes through here.\\n" })`);
  await ctx.waitFor('.koe-files [data-action="save"]:not([disabled])');
}

/** Opens `tab` of session `sessionId` (of `engineId`) and waits for `ready` in its panel (holding `text`, if given). */
async function sessionTab(ctx: ScreenContext, sessionId: string, tab: SessionTabId, ready: string, text?: string, engineId?: string): Promise<void> {
  await ctx.openSession(sessionId, tab, engineId);
  const element = await ctx.waitFor(ready);
  if (text !== undefined) await ctx.waitUntil(() => (element.textContent ?? "").includes(text), `"${text}" in ${ready}`);
}

/** A leaf and the splits of a saved layout (version 1 of assets/panel-layout/schema.json), as the app saves it. */
type SavedNode =
  | { type: "leaf"; id: number; tabs: SessionTabId[]; active: SessionTabId }
  | { type: "split"; axis: "horizontal" | "vertical"; sizes: number[]; children: SavedNode[] };
const leaf = (id: number, tab: SessionTabId): SavedNode => ({ type: "leaf", id, tabs: [tab], active: tab });
const hsplit = (sizes: number[], ...children: SavedNode[]): SavedNode => ({ type: "split", axis: "horizontal", sizes, children });
const vsplit = (sizes: number[], ...children: SavedNode[]): SavedNode => ({ type: "split", axis: "vertical", sizes, children });
/** Four panels on three levels: Agent on the left, Files over a row of Tasks and Git on the right. */
const fourPanels = (): SavedNode => hsplit([0.38, 0.62], leaf(1, "agent"), vsplit([0.55, 0.45], leaf(2, "files"), hsplit([0.42, 0.58], leaf(3, "tasks"), leaf(4, "git"))));

/** «orbit main» with its dev server's page open: its Web tab shows. */
function withOrbitPage(world: SampleWorld): void {
  world.sessions = world.sessions.map((s) => (s.id === ORBIT_MAIN ? { ...s, webView: { url: "http://localhost:5173/notes", title: "Orbit Notes", presentation: "split" } } : s));
}

/** Saves `root`, with the focus on leaf `focus`, as «orbit main»'s layout: the one the app reads at launch. */
function savePanels(world: SampleWorld, root: SavedNode, focus: number): void {
  const layouts = { ...(world.stores["shell"]?.["layouts"] as Record<string, unknown> | undefined), [refKey({ engineId: OWN_ENGINE_ID, sessionId: ORBIT_MAIN })]: { version: 1, root, focus } };
  world.stores["shell"] = { ...world.stores["shell"], layouts };
}

/**
 * Opens «orbit main» on its saved layout at `focused` (the focused leaf's tab, so showing it keeps the focus where it
 * was saved) and waits for its `count` panels and `ready`. A view that takes the keyboard as it opens (the agent's
 * terminal) gives its panel the focus, as a click would; the focus is then given back to `focused`'s panel, where the
 * screen saved it, before the shot.
 */
async function openPanels(ctx: ScreenContext, focused: SessionTabId, count: number, ready: string): Promise<void> {
  const ref = { engineId: OWN_ENGINE_ID, sessionId: ORBIT_MAIN };
  await ctx.openSession(ORBIT_MAIN, focused);
  await ctx.waitFor(ready);
  await ctx.waitUntil(() => document.querySelectorAll(".koe-panel").length === count, `${count} panels`);
  await ctx.settle();
  (document.activeElement as HTMLElement | null)?.blur();
  ctx.app.navigation.changePanels(ref, new Set(), { kind: "focusTab", tab: focused });
  await ctx.waitUntil(() => {
    const layout = ctx.app.navigation.layout(ref);
    return layout !== undefined && focusedTab(layout) === focused;
  }, `the focus on ${focused}'s panel`);
}

/**
 * Drags rail tab `tab` with the pointer, as dnd-kit hears it, and holds it over panel `panel` a sixth of the way in
 * from its `zone` edge (at its middle for the center), until the preview of that zone and the chip are drawn. The drag
 * is left on for the shot.
 */
async function dragTabOver(ctx: ScreenContext, tab: SessionTabId, panel: string, zone: "left" | "right" | "top" | "bottom" | "center"): Promise<void> {
  const target = (await ctx.waitFor(panel)).getBoundingClientRect();
  const fx = zone === "left" ? 1 / 6 : zone === "right" ? 5 / 6 : 1 / 2;
  const fy = zone === "top" ? 1 / 6 : zone === "bottom" ? 5 / 6 : 1 / 2;
  await dragTabTo(ctx, tab, { x: target.left + target.width * fx, y: target.top + target.height * fy });
  await ctx.waitFor(`.koe-panel-drop-preview[data-zone="${zone}"]`);
}

/** Drags rail tab `tab` and holds it in the strip along the outer `side` of the panels, at its middle, until the preview
 * of that whole side is drawn. Gives where the pointer is held. */
async function dragTabToEdge(ctx: ScreenContext, tab: SessionTabId, side: "right" | "bottom"): Promise<DragPointer> {
  const panels = (await ctx.waitFor(".koe-panels")).getBoundingClientRect();
  const depth = PANEL_ROOT_EDGE_WIDTH / 2;
  const end =
    side === "right" ? { x: panels.right - depth, y: panels.top + panels.height / 2 } : { x: panels.left + panels.width / 2, y: panels.bottom - depth };
  await dragTabTo(ctx, tab, end);
  await ctx.waitFor(`.koe-panel-drop-preview[data-root="${side}"]`);
  return end;
}

/** Where a drag's pointer is, over the window. */
interface DragPointer {
  readonly x: number;
  readonly y: number;
}

/** The pointer of a drag, as dnd-kit hears it. */
const DRAG_POINTER = { bubbles: true, cancelable: true, pointerId: 1, isPrimary: true, pointerType: "mouse" } as const;

/** Drags rail tab `tab` to `end` with the pointer and leaves it held there, with its chip drawn. */
async function dragTabTo(ctx: ScreenContext, tab: SessionTabId, end: DragPointer): Promise<void> {
  const button = await ctx.waitFor(`.koe-session-rail [role="tab"][data-tab="${tab}"]`);
  const from = button.getBoundingClientRect();
  const start = { x: from.left + from.width / 2, y: from.top + from.height / 2 };
  button.dispatchEvent(new PointerEvent("pointerdown", { ...DRAG_POINTER, button: 0, buttons: 1, clientX: start.x, clientY: start.y }));
  // Past dnd-kit's threshold first, still over the rail, then over the panel in two steps.
  for (const point of [{ x: start.x + 12, y: start.y }, { x: (start.x + end.x) / 2, y: (start.y + end.y) / 2 }, end]) {
    document.dispatchEvent(new PointerEvent("pointermove", { ...DRAG_POINTER, button: -1, buttons: 1, clientX: point.x, clientY: point.y }));
    await ctx.settle();
  }
  await ctx.waitFor(`.koe-tab-drag-chip[data-tab="${tab}"]`);
}

/**
 * «orbit main» as a Claude Code session that resumed and shows the offer of its fullscreen renderer at its start, in
 * place of its input box: still starting, waiting for the user on that startup dialog, which the engine read from the
 * terminal and the user answers there.
 */
function startupDialogWorld(world: SampleWorld): void {
  const since = minutesAgo(1);
  world.sessions = world.sessions.map((s) =>
    s.id === ORBIT_MAIN
      ? {
          ...s,
          provider: "claude_code",
          model: "claude-opus-5-5",
          status: "starting",
          activity: "idle",
          state: "waiting_for_user",
          waitingFor: { kind: "blocked", signal: "terminal", reason: "startup_dialog", since },
          waitingSince: since,
        }
      : s,
  );
  world.terminals.open(ORBIT_MAIN, "agent", CLAUDE_FULLSCREEN_OFFER);
}

/** Claude Code's start with the offer of its fullscreen renderer, as the CLI draws it after `SessionStart`. */
const CLAUDE_FULLSCREEN_OFFER =
  "\u001b[2J\u001b[H\r\n" +
  "\u001b[38;2;215;119;87m ▐▛███▜▌\u001b[39m   \u001b[1mClaude Code\u001b[22m \u001b[2mv2.1.345\u001b[22m\r\n" +
  "\u001b[38;2;215;119;87m▝▜█████▛▘\u001b[39m  \u001b[2mOpus 5.5 · Claude Max\u001b[22m\r\n" +
  "\u001b[38;2;215;119;87m  ▘▘ ▝▝\u001b[39m    \u001b[2m~/code/orbit-notes\u001b[22m\r\n\r\n" +
  " \u001b[1mTry the new fullscreen renderer?\u001b[22m\r\n\r\n" +
  " \u001b[36m❯ 1. Yes\u001b[39m\r\n" +
  "   2. Not now\r\n\r\n" +
  " \u001b[2mEnter to confirm · Esc to cancel\u001b[22m";

/** The Agent tab of `sessionId` on its chat: the user's Chat first. */
async function chatTab(ctx: ScreenContext, sessionId: string, ready: string): Promise<void> {
  ctx.app.dispatcher.chooseAgentTerminal({ engineId: OWN_ENGINE_ID, sessionId }, false);
  await sessionTab(ctx, sessionId, "agent", ready);
}

/** «orbit main»'s chat with its usage button drawn: the compact use and the gauge. */
async function usageBar(ctx: ScreenContext): Promise<void> {
  await chatTab(ctx, ORBIT_MAIN, ".koe-chat-entry");
  await ctx.waitFor('.koe-agent-tab [data-field="usage"] [data-field="subscription-compact"]');
  await ctx.waitFor('.koe-agent-tab [data-field="usage"] [data-field="context-gauge"]');
}

/** «What Koe did», from the «⋯» of Koe's band, once its days are drawn. */
async function openKoeLog(ctx: ScreenContext): Promise<void> {
  await ctx.click(".koe-band-menu-button");
  await ctx.click('.koe-band-actions [data-action="log"]');
  await ctx.waitFor(".koe-log-days > *");
}

/** Clicks the item of the open menu labelled `label`. */
async function menuItem(ctx: ScreenContext, label: string): Promise<void> {
  const items = () => [...document.querySelectorAll<HTMLElement>('[role="menu"] [role^="menuitem"]')];
  await ctx.waitUntil(() => items().some((item) => item.textContent?.trim() === label), `menu item ${label}`);
  items().find((item) => item.textContent?.trim() === label)!.click();
  await ctx.settle();
}

async function notificationsPage(ctx: ScreenContext): Promise<void> {
  await settings(ctx, "notifications");
  await ctx.waitFor('[data-setting="notifications-test"]');
  await ctx.waitFor('[data-section="alert-switches"] [role="switch"]:not(:disabled)');
  await ctx.settle();
}

/** Opens Settings on `category` and waits for its sections. */
async function settings(ctx: ScreenContext, category: SettingsCategory): Promise<void> {
  ctx.app.navigate({ kind: "settings", category });
  await ctx.waitFor(`main[data-category="${category}"] section[data-section]`);
}

/** Opens the page of `engineId` from its row in Settings › Engines, and waits for `part` on it. */
async function enginePage(ctx: ScreenContext, engineId: string, part: string): Promise<void> {
  await settings(ctx, "engines");
  await ctx.click(`[data-navigates][data-engine-id="${engineId}"]`);
  await ctx.waitFor(`.koe-engine-page[data-engine-id="${engineId}"] ${part}`);
  await ctx.settle();
}

/** The terminal of Orbit's main session with the sidebar collapsed. */
async function collapsedSidebar(ctx: ScreenContext): Promise<void> {
  await sessionTab(ctx, ORBIT_MAIN, "shell", ".xterm-rows", "passed");
  ctx.app.navigation.setSidebarCollapsed(true);
  await ctx.waitUntil(() => document.querySelector(".koe-window-sidebar") === null, "the sidebar collapsed");
}

/** The entry named `name`, if there is one. */
export function screenNamed(name: string): ScreenEntry | undefined {
  return SCREENS.find((screen) => screen.name === name);
}

/**
 * Orbit has two MCP servers of its own, one of them
 * without its key, the local one of the sample stays in Claude Code's configuration, and a global SSE server joins.
 */
function mcpStoreWorld(world: SampleWorld): void {
  world.mcp.user.set("events", { type: "sse", url: "https://events.example.com/sse" });
  const orbit = world.mcp.projectConfig(ORBIT);
  orbit.own.set("payments", { type: "http", url: "https://mcp.example.com/payments", headers: new Map([["Authorization", ""]]) });
  orbit.own.set("docs", { type: "stdio", command: "npx", args: ["-y", "example-docs-mcp"] });
}

/** {@link mcpStoreWorld} after a «Guardar en el proyecto» of notes-search that could not remove its local copy. */
function mcpCopyLeftWorld(world: SampleWorld): void {
  mcpStoreWorld(world);
  const orbit = world.mcp.projectConfig(ORBIT);
  orbit.own.set("notes-search", orbit.local.get("notes-search")!);
}
