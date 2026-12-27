/*
 * The sample world every screen of the harness shares: one made-up engine with four made-up projects (one with a
 * picture, one with a symbol, one with the monogram, one without sessions), their sessions (working, idle, stopped,
 * waiting for the user, finished while away), two sessions outside any project, Koe's, a chat with a finished Edit, a pending permission, files, a
 * repository with changes, a running process, a plan, tasks, knowledge, MCP servers and a paired phone; and, for the
 * screens that add them, a richer chat (every kind of entry), a question and a second, paired engine. Everything
 * here is invented: no name, path, host or text comes from a real machine or project. It is built with the packages' own fakes and
 * `KoeWireFixtures`, and lives only in the harness page (screens.html), never in the app's build. The sessions' Koe
 * double is not exported by @koe/sessions, so it comes by path, as the app test takes the platform's double.
 */
import type { HarnessAccount } from "./account";
import { type FakeKnowledgeDoc, FakeMcp, FakePlans, FakePower, FakeKnowledge, FakeProject, FakeTasks, plan, planStep, longPlan, type LongPlanMoment } from "@koe/organization/testing";
import { FakeFiles, FakeGit, type FakeGitFile, FakeProcesses, FakeTerminals, fakeProcess, terminalDomain } from "@koe/project/testing";
import { FakeDevices, FakeEngineSettings } from "@koe/engines/testing";
import { type FakeDomain, FakeEngine, KoeWire, KoeWireFixtures, defined } from "@koe/testing";
import { type Alert, type Capability, type ChatItem, type PairedDevice, type ChatTool, type ChatToolState, type Diff, type EngineColor, KoeValue, type MachineKind, type Plan, type Project, type Session, type Task, type ToolDetail } from "@koecode/koewire";
import { KOE_ID, KoeEngineDouble, koeDomains, koeSession } from "../../packages/sessions/src/testing/index";
import { SAMPLE_NOW, minutesAgo } from "./clock";
import PIXEL_GARDEN_PNG from "./fixtures/pixel-garden.png?inline";

// --- Identities -------------------------------------------------------------------------------------------------

export const ENGINE_ID = "5a3e1c7d-2b4f-4e6a-9c8d-0f1e2d3c4b5a";
export const BOOT_ID = "b0075eed-0000-4000-8000-000000000001";
export const ENGINE_NAME = "sam-workstation";

/** Orbit Notes: a notes app, the project the session screens show. */
export const ORBIT = "0b17a2c4-1111-4c1e-8a11-0000000000a1";
export const ORBIT_ROOT = "/home/sam/code/orbit-notes";
/** Lighthouse: a status page, the second project of the sidebar. */
export const LIGHTHOUSE = "0b17a2c4-2222-4c1e-8a11-0000000000b2";
export const LIGHTHOUSE_ROOT = "/home/sam/code/lighthouse";

/** Pixel Garden: a drawing game, the project with a picture (`fixtures/pixel-garden.png`, served by `project.image`). */
export const PIXEL_GARDEN = "0b17a2c4-4444-4c1e-8a11-0000000000d4";
export const PIXEL_GARDEN_ROOT = "/home/sam/code/pixel-garden";
/** Field Guide: a project without sessions yet, with a symbol. */
export const FIELD_GUIDE = "0b17a2c4-5555-4c1e-8a11-0000000000e5";
export const FIELD_GUIDE_ROOT = "/home/sam/code/field-guide";

/** The main session of Orbit Notes: the chat with a finished Edit, the files, git, the shell. */
export const ORBIT_MAIN = "5e55a000-0000-4000-8000-000000000001";
/** A session of Orbit Notes waiting on a permission. */
export const ORBIT_DOCS = "5e55a000-0000-4000-8000-000000000002";
/** A stopped session of Lighthouse. */
export const LIGHTHOUSE_API = "5e55a000-0000-4000-8000-000000000003";
/** A running, idle session of Lighthouse. */
export const LIGHTHOUSE_WEB = "5e55a000-0000-4000-8000-000000000004";

/** The main session of Pixel Garden: it finished while the user was away (a reply not read yet). */
export const PIXEL_GARDEN_MAIN = "5e55a000-0000-4000-8000-000000000005";
/** Sessions outside any project: one running, one stopped. */
export const SCRATCH = "5e55a000-0000-4000-8000-000000000006";
export const DOTFILES = "5e55a000-0000-4000-8000-000000000007";

/** Koe, the orchestrator: its session holds the Knowledge tab of every project. */
export { KOE_ID };

/** The process of Orbit Notes that runs. */
export const DEV_SERVER = "9c0c0000-0000-4000-8000-000000000001";

// --- The world --------------------------------------------------------------------------------------------------

/**
 * What a screen may change before the engine is built (`sample` of a screen entry): plain data and the packages'
 * fakes, already seeded.
 */
export interface SampleWorld {
  manualRetries?: boolean;
  engineName: string;
  /** The own engine's colour, when a screen gives it one. */
  engineColor?: EngineColor;
  /** The kind of computer the own engine says it runs on (`EngineInfo.machine`), when a screen gives it one. */
  machine?: MachineKind;
  projects: Project[];
  sessions: Session[];
  /** The chat of every session, oldest first. */
  chat: ChatItem[];
  /**
   * The features' stores in the app's data (`store/<feature>.json`), by feature id: the welcome is skipped and the
   * theme is System (the browser's emulated colour scheme decides it), unless a screen says otherwise.
   */
  stores: Record<string, Record<string, unknown>>;
  readonly git: FakeGit;
  readonly files: FakeFiles;
  readonly terminals: FakeTerminals;
  readonly processes: FakeProcesses;
  readonly tasks: FakeTasks;
  readonly knowledge: FakeKnowledge;
  readonly plans: FakePlans;
  readonly mcp: FakeMcp;
  /** Whether the engine runs on battery. */
  readonly power: FakePower;
  /** Koe's escalations, pause and log. */
  readonly koe: KoeEngineDouble;
  /** «Lo que te espera», newest first: what `waiting.list` answers. */
  waiting: Alert[];
  /** The alerts in force, newest first: what `alert.list` answers. */
  alerts: Alert[];
  /** Domains a screen adds. */
  extraDomains: FakeDomain[];
  /** A second engine, paired over TCP, when a screen adds one ({@link remoteWorld}). */
  remote?: RemoteWorld;
  /** More paired engines that answer, after `remote` in the registry, when a screen adds them ({@link studioWorld}). */
  moreRemotes: RemoteWorld[];
  /** More paired engines in the registry that nothing answers (they show as unreachable), when a screen adds them. */
  offlineEngines: OfflineEngine[];
  /** The phones paired with the own engine, and its pairing window (its `pairing.open` may be replaced). */
  readonly devices: FakeDevices;
  /** The own engine's updates, restart and alerts on paired devices (a screen may set their answers). */
  readonly engineSettings: FakeEngineSettings;
  /**
   * Whether the core says Linux whatever the emulated system, so the own engine's connection is `desktop_app` (on
   * macOS and Windows it is `cli`, which may not call `session.set_koe_footprint`): the chrome stays the system's.
   */
  notificationsDisabled?: boolean;
  linuxRole: boolean;
  /** The own engine's state as its supervisor tells it: started unless a screen says otherwise; failed: it could not start. */
  ownEngine: "started" | "starting" | "failed";
  /**
   * The KoeCode account (account.ts): Pro unless a screen says otherwise, so every paired engine is shown; `billing`
   * is the accounts service of the tests, which the runner starts with `--account`.
   */
  account: HarnessAccount;
  /** The projects' pictures, by project id, as `project.image` serves them (their `image` must match). */
  readonly pictures: Map<string, Uint8Array>;
}

/** A paired engine of the registry that nothing answers: its identity and the address it is looked for at. */
export interface OfflineEngine {
  readonly engineId: string;
  readonly engineName: string;
  /** The colour it said when it last connected (the registry's), when a screen gives it one. */
  readonly color?: EngineColor;
  readonly hosts: readonly string[];
  readonly port: number;
  readonly spkiPin: string;
}

/** A paired remote engine of the sample world: its identity, its projects and sessions, and its own Koe. */
export interface RemoteWorld {
  readonly forward?: { address: string };
  readonly engineId: string;
  readonly engineName: string;
  /** Its colour, when a screen gives it one. */
  engineColor?: EngineColor;
  /** The kind of computer it says it runs on (`EngineInfo.machine`), when a screen gives it one. */
  machine?: MachineKind;
  /** Where it listens (documentation addresses: nothing real is dialled, the frame pipe answers). */
  readonly hosts: readonly string[];
  readonly port: number;
  readonly spkiPin: string;
  readonly projects: Project[];
  readonly sessions: Session[];
  readonly koe: KoeEngineDouble;
  /** Capabilities of its `welcome` (`localhost_tunnel`: it opens loopback tunnels). */
  readonly capabilities?: readonly Capability[];
  /** Its sessions' files, when a screen shows them. */
  readonly files?: FakeFiles;
  /** Domains a screen adds. */
  readonly extraDomains?: readonly FakeDomain[];
}

/** The shared world, freshly built: every screen starts from the same one. */
export function sampleWorld(): SampleWorld {
  const git = new FakeGit().seed(ORBIT_ROOT, "feature/offline-sync", ORBIT_GIT);
  const files = new FakeFiles({ working: git }).seed(LIGHTHOUSE_FILES);
  const terminals = new FakeTerminals();
  terminals.open(ORBIT_MAIN, "shell", SHELL_OUTPUT);
  terminals.open(ORBIT_MAIN, "agent", AGENT_OUTPUT);
  const processes = new FakeProcesses({ terminals, clock: () => SAMPLE_NOW });
  processes.seed([
    { ...fakeProcess(DEV_SERVER, ORBIT, "dev server", "npm run dev", { state: "running", url: "http://localhost:5173" }), createdAt: minutesAgo(600), startedAt: minutesAgo(42) },
    { ...fakeProcess("9c0c0000-0000-4000-8000-000000000002", ORBIT, "unit tests", "npm test -- --watch"), createdAt: minutesAgo(600) },
    { ...fakeProcess("9c0c0000-0000-4000-8000-000000000003", ORBIT, "storybook", "npm run storybook", { state: "exited", exitCode: 0 }), createdAt: minutesAgo(600) },
  ]);
  const world: SampleWorld = {
    engineName: ENGINE_NAME,
    projects: [orbitProject(), lighthouseProject(), pixelGardenProject(), fieldGuideProject()],
    sessions: SESSIONS(),
    chat: ORBIT_CHAT(),
    stores: { shell: { welcomeCompleted: true }, organization: { appTheme: "system" } },
    git,
    files,
    terminals,
    processes,
    tasks: new FakeTasks({ [ORBIT]: ORBIT_TASKS }),
    knowledge: new FakeKnowledge({ [ORBIT]: ORBIT_KNOWLEDGE, global: GLOBAL_KNOWLEDGE }),
    plans: new FakePlans({ plans: [ORBIT_PLAN] }),
    mcp: new FakeMcp(MCP_SEED),
    power: new FakePower(),
    koe: new KoeEngineDouble(),
    waiting: SAMPLE_WAITING(),
    linuxRole: false,
    alerts: [],
    extraDomains: [],
    moreRemotes: [],
    offlineEngines: [],
    devices: new FakeDevices({ hosts: ["192.0.2.20", "sam-workstation.local"], devices: [SAMS_PHONE] }),
    engineSettings: new FakeEngineSettings(),
    ownEngine: "started",
    account: "pro",
    pictures: new Map([[PIXEL_GARDEN, pngBytes(PIXEL_GARDEN_PNG)]]),
  };
  // The world's projects as a screen leaves them.
  processes.exists = (projectId) => world.projects.some((p) => p.id === projectId);
  processes.rootOf = (projectId) => world.projects.find((p) => p.id === projectId)?.rootDirectory;
  return world;
}

/** The fake engine of `world`, with its fixed identity and clock. */
export function engineOf(world: SampleWorld): FakeEngine {
  const project = new FakeProject();
  for (const [projectId, data] of world.pictures) project.pictures.set(projectId, data);
  const engine = new FakeEngine({
    engine: {
      engineId: ENGINE_ID,
      engineName: world.engineName,
      ...(world.engineColor === undefined ? {} : { engineColor: world.engineColor }),
      kind: "linux",
      os: "linux",
      arch: "amd64",
      ...(world.machine === undefined ? {} : { machine: world.machine }),
      engineVersion: "0.4.0",
    },
    bootId: BOOT_ID,
    projects: world.projects,
    sessions: world.sessions,
    clock: () => SAMPLE_NOW,
    domains: [
      world.git.domain(),
      world.files.domain(),
      terminalDomain(world.terminals),
      world.processes.domain(),
      world.tasks,
      world.knowledge,
      world.plans,
      world.power,
      world.mcp,
      project,
      world.engineSettings,
      world.devices,
      ...koeDomains(world.koe),
      ...world.extraDomains,
    ],
  });
  engine.state.waiting = [...world.waiting];
  engine.state.alerts = [...world.alerts];
  for (const item of world.chat) {
    const items = engine.state.chat.get(item.sessionId) ?? [];
    items.push(item);
    engine.state.chat.set(item.sessionId, items);
  }
  return engine;
}

/** The phone paired with the own engine, connected. */
export const SAMS_PHONE: PairedDevice = { deviceId: "d0000000-0000-4000-8000-000000000001", name: "Sam's phone", pairedAt: minutesAgo(30 * 24 * 60), lastSeenAt: minutesAgo(5), connected: true };

/** A second paired device, a tablet, not connected (the devices screen). */
export const SAMS_TABLET: PairedDevice = { deviceId: "d0000000-0000-4000-8000-000000000002", name: "Sam's tablet", pairedAt: minutesAgo(9 * 24 * 60), lastSeenAt: minutesAgo(2 * 24 * 60), connected: false };

// --- A second engine --------------------------------------------------------------------------------------------

/** The remote engine of the two-engine screens: a build box with one project, Atlas. */
export const REMOTE_ENGINE_ID = "5a3e1c7d-3c5a-4f7b-8d9e-1a2b3c4d5e6f";
export const ATLAS = "0b17a2c4-3333-4c1e-8a11-0000000000c3";
export const ATLAS_MAIN = "5e55a000-0000-4000-8000-000000000011";
/** The folder of Atlas on «build-box». */
export const ATLAS_ROOT = "/srv/atlas";
export const ATLAS_DEPLOY = "5e55a000-0000-4000-8000-000000000012";
const REMOTE_KOE_ID = "0c0e0c0e-0000-4000-8000-00000000c0e1";

/** The second engine, freshly built. */
export function remoteWorld(): RemoteWorld {
  const root = ATLAS_ROOT;
  return {
    engineId: REMOTE_ENGINE_ID,
    engineName: "build-box",
    hosts: ["192.0.2.10"],
    port: 7443,
    spkiPin: "ab".repeat(32),
    projects: [{ ...KoeWireFixtures.project(ATLAS, { name: "Atlas", color: "purple" }), icon: "server.rack", rootDirectory: root, mainSessionId: ATLAS_MAIN }],
    sessions: [
      koeSession(REMOTE_KOE_ID, { path: "~/KoeCode/Koe", fullPath: "/home/build/KoeCode/Koe" }),
      session(ATLAS_MAIN, "atlas main", ATLAS, root, { sortOrder: 0, path: "/srv/atlas" }),
      session(ATLAS_DEPLOY, "atlas deploy", ATLAS, `${root}/deploy`, { sortOrder: 1, path: "/srv/atlas/deploy", status: "stopped" }),
    ],
    koe: new KoeEngineDouble(),
  };
}

/** Another remote engine of the screens with several: a studio computer with one project, Harbor. */
export function studioWorld(): RemoteWorld {
  const root = "/srv/harbor";
  const project = "5a0b0000-0000-4000-8000-000000000001";
  const main = "5a0b0000-0000-4000-8000-000000000002";
  return {
    engineId: "5a0b0000-0000-4000-8000-000000000003",
    engineName: "studio",
    engineColor: "orange",
    hosts: ["192.0.2.20"],
    port: 7443,
    spkiPin: "ef".repeat(32),
    projects: [{ ...KoeWireFixtures.project(project, { name: "Harbor", color: "green" }), rootDirectory: root, mainSessionId: main }],
    sessions: [
      koeSession(STUDIO_KOE_ID, { path: "~/KoeCode/Koe", fullPath: "/home/studio/KoeCode/Koe" }),
      session(main, "harbor main", project, root, { sortOrder: 0, path: root }),
    ],
    koe: new KoeEngineDouble(),
  };
}

const STUDIO_KOE_ID = "5a0b0000-0000-4000-8000-000000000004";

/** The fake engine of `remote`, with the sample clock: sessions and Koe only. */
export function remoteEngineOf(remote: RemoteWorld): FakeEngine {
  remote.koe.newKoeId = REMOTE_KOE_ID;
  return new FakeEngine({
    engine: {
      engineId: remote.engineId,
      engineName: remote.engineName,
      ...(remote.engineColor === undefined ? {} : { engineColor: remote.engineColor }),
      kind: "linux",
      os: "linux",
      arch: "arm64",
      ...(remote.machine === undefined ? {} : { machine: remote.machine }),
      engineVersion: "0.4.0",
    },
    bootId: "b0075eed-0000-4000-8000-000000000002",
    capabilities: remote.capabilities ?? [],
    projects: remote.projects,
    sessions: remote.sessions,
    clock: () => SAMPLE_NOW,
    domains: [...koeDomains(remote.koe), ...(remote.files === undefined ? [] : [remote.files.domain()]), ...(remote.extraDomains ?? [])],
  });
}

// --- Projects and sessions --------------------------------------------------------------------------------------

function orbitProject(): Project {
  return {
    ...KoeWireFixtures.project(ORBIT, { name: "Orbit Notes", color: "blue" }),
    icon: "folder.fill",
    rootDirectory: ORBIT_ROOT,
    mainSessionId: ORBIT_MAIN,
    context: "# Orbit Notes\n\nA notes app that works offline and syncs when it can.\n\n- Web client in `web/`, sync server in `server/`.\n- Run `npm test` before every commit.",
    contextUpdatedAt: minutesAgo(3 * 24 * 60),
    contextUpdatedBy: "user",
  };
}

function lighthouseProject(): Project {
  return {
    ...KoeWireFixtures.project(LIGHTHOUSE, { name: "Lighthouse", color: "green" }),
    icon: "chevron.left.forwardslash.chevron.right",
    rootDirectory: LIGHTHOUSE_ROOT,
    mainSessionId: LIGHTHOUSE_WEB,
  };
}

function pixelGardenProject(): Project {
  return {
    ...KoeWireFixtures.project(PIXEL_GARDEN, { name: "Pixel Garden", color: "teal" }),
    icon: "folder.fill",
    rootDirectory: PIXEL_GARDEN_ROOT,
    mainSessionId: PIXEL_GARDEN_MAIN,
    image: { hash: PIXEL_GARDEN_PNG_SHA256, bytes: pngBytes(PIXEL_GARDEN_PNG).length },
  };
}

function fieldGuideProject(): Project {
  return { ...KoeWireFixtures.project(FIELD_GUIDE, { name: "Field Guide", color: "orange" }), icon: "bookmark.fill", rootDirectory: FIELD_GUIDE_ROOT };
}

/** The SHA-256 of `fixtures/pixel-garden.png`, the hash the engine gives a picture (`shasum -a 256`). */
const PIXEL_GARDEN_PNG_SHA256 = "fd6a2a7782ffcd9d91dbd3101d09b029dda121102d4e5466337e4db822ec7f4e";

/** The bytes of a `data:image/png;base64,` URL (Vite's `?inline`). */
/** The bytes of an inlined PNG. */
export function pngBytes(url: string): Uint8Array {
  const binary = atob(url.slice(url.indexOf(",") + 1));
  return Uint8Array.from(binary, (c) => c.charCodeAt(0));
}

function session(id: string, name: string, projectId: string, root: string, o: Parameters<typeof KoeWireFixtures.session>[1] = {}): Session {
  return KoeWireFixtures.session(id, { name, projectId, path: root.replace("/home/sam", "~"), fullPath: root, ...o });
}

const SESSIONS = (): Session[] => [
  koeSession(KOE_ID, { path: "~/KoeCode/Koe", fullPath: "/home/sam/KoeCode/Koe" }),
  session(ORBIT_MAIN, "orbit main", ORBIT, ORBIT_ROOT, { sortOrder: 0, activity: "working" }),
  session(ORBIT_DOCS, "orbit docs", ORBIT, `${ORBIT_ROOT}/docs`, {
    sortOrder: 1,
    activity: "waiting_permission",
    pending: KoeWireFixtures.permission("Bash", "toolu_sample_rm", "rm -rf docs/.cache", true),
    awaitingSince: minutesAgo(3),
  }),
  session(LIGHTHOUSE_WEB, "lighthouse web", LIGHTHOUSE, LIGHTHOUSE_ROOT, { sortOrder: 0 }),
  session(LIGHTHOUSE_API, "lighthouse api", LIGHTHOUSE, `${LIGHTHOUSE_ROOT}/api`, { sortOrder: 1, status: "stopped" }),
  session(PIXEL_GARDEN_MAIN, "pixel garden", PIXEL_GARDEN, PIXEL_GARDEN_ROOT, { sortOrder: 0, awaitingSince: minutesAgo(6) }),
  KoeWireFixtures.session(SCRATCH, { name: "scratch", path: "~/scratch", fullPath: "/home/sam/scratch", sortOrder: 0 }),
  KoeWireFixtures.session(DOTFILES, { name: "dotfiles", path: "~/dotfiles", fullPath: "/home/sam/dotfiles", sortOrder: 1, status: "stopped" }),
];

/**
 * What waits for the user as the engine lists it, newest first: the permission of «orbit docs». A turn that ended is
 * no wait: the engine only notifies it (informational alert), it never lists it.
 */
const SAMPLE_WAITING = (): Alert[] => [
  KoeWireFixtures.alert("w-docs", {
    reason: "permission",
    title: "orbit docs",
    body: { code: "alert_permission", args: new Map([["request", KoeValue.str("Bash: rm -rf docs/.cache")]]), text: "Asks for permission: Bash: rm -rf docs/.cache" },
    sessionId: ORBIT_DOCS,
    projectId: ORBIT,
    since: minutesAgo(3),
  }),
];

// --- Chat -------------------------------------------------------------------------------------------------------

function tool(
  id: string,
  minutes: number,
  name: string,
  input: Record<string, string>,
  detail: ToolDetail,
  diff?: Diff,
  state: ChatToolState = "succeeded",
  agentId?: string,
): ChatItem {
  return KoeWire.item(id, 2, minutesAgo(minutes), "tool", {
    sessionId: ORBIT_MAIN,
    tool: defined<ChatTool>({
      toolUseId: id,
      name,
      agentId,
      input: new Map(Object.entries(input).map(([key, value]) => [key, KoeValue.str(value)])),
      state,
      detail,
      diff,
    }),
  });
}

const EDIT_DIFF: Diff = {
  filePath: `${ORBIT_ROOT}/web/src/sync/queue.ts`,
  isNewFile: false,
  hunks: [
    {
      oldStart: 18,
      oldLines: 4,
      newStart: 18,
      newLines: 6,
      lines: [
        " export function flush(queue: Change[]): Change[] {",
        "-  return queue.filter((change) => !change.sent);",
        "+  const pending = queue.filter((change) => !change.sent);",
        "+  // Oldest first, so a later edit never lands before an earlier one.",
        "+  return pending.sort((a, b) => a.at - b.at);",
        " }",
      ],
    },
  ],
};

const ORBIT_CHAT = (): ChatItem[] => [
  KoeWire.userItem("d-01", minutesAgo(4), "The docs build is stale. Clear its cache and build it again.", { sessionId: ORBIT_DOCS }),
  KoeWire.assistantItem("d-02", minutesAgo(3), "I'll remove the cache folder first.", { sessionId: ORBIT_DOCS }),
  KoeWire.userItem("c-01", minutesAgo(14), "The sync queue sends edits out of order when the app comes back online. Can you fix it?", { sessionId: ORBIT_MAIN }),
  KoeWire.assistantItem("c-02", minutesAgo(13), "Let me look at how the queue is flushed.", { sessionId: ORBIT_MAIN }),
  tool("c-03", 13, "Grep", { pattern: "flush\\(" }, { primaryInfo: "flush\\(", resultInfo: "3 files" }),
  tool("c-04", 12, "Read", { file_path: `${ORBIT_ROOT}/web/src/sync/queue.ts` }, { primaryInfo: "web/src/sync/queue.ts", resultInfo: "42 lines" }),
  KoeWire.assistantItem(
    "c-05",
    minutesAgo(11),
    "`flush` keeps the order in which changes were **queued**, not the order in which they were **made**. After a reconnect, retried changes go to the end. I'll sort the pending changes by their timestamp.",
    { sessionId: ORBIT_MAIN },
  ),
  tool("c-06", 10, "Edit", { file_path: EDIT_DIFF.filePath, old_string: "return queue.filter", new_string: "const pending = queue.filter" }, { primaryInfo: "web/src/sync/queue.ts" }, EDIT_DIFF),
  tool("c-07", 9, "Bash", { command: "npm test -- sync" }, { primaryInfo: "npm test -- sync", resultInfo: "12 passed" }),
  KoeWire.assistantItem("c-08", minutesAgo(8), "Fixed. Pending changes are now flushed oldest first, and the 12 sync tests pass.", { sessionId: ORBIT_MAIN }),
  KoeWire.userItem("c-09", minutesAgo(2), "Great. Now add a test for two edits made while offline.", { sessionId: ORBIT_MAIN }),
];

/** A new file of 16 lines: the long diff, collapsed to its first 5 lines. */
const WRITE_DIFF: Diff = {
  filePath: `${ORBIT_ROOT}/web/src/sync/queue.test.ts`,
  isNewFile: true,
  hunks: [
    {
      oldStart: 0,
      oldLines: 0,
      newStart: 1,
      newLines: 16,
      lines: [
        '+import { describe, expect, test } from "vitest";',
        '+import { flush } from "./queue";',
        "+",
        '+describe("flush", () => {',
        '+  test("sends the oldest edit first", () => {',
        "+    const queue = [",
        '+      { id: "b", at: 20, sent: false },',
        '+      { id: "a", at: 10, sent: false },',
        "+    ];",
        '+    expect(flush(queue).map((c) => c.id)).toEqual(["a", "b"]);',
        "+  });",
        "+",
        '+  test("drops what was sent", () => {',
        '+    expect(flush([{ id: "a", at: 1, sent: true }])).toEqual([]);',
        "+  });",
        "+});",
      ],
    },
  ],
};

function chatItem(id: string, minutes: number, fields: Omit<ChatItem, "id" | "sessionId" | "rev" | "ts">): ChatItem {
  return { id, sessionId: ORBIT_MAIN, rev: 1, ts: minutesAgo(minutes), ...fields };
}

const MARKDOWN_ANSWER = [
  "The queue keeps **queue order**, not **edit order**. Three places touch it:",
  "",
  "1. `flush` in `web/src/sync/queue.ts`",
  "2. the retry loop in `web/src/sync/retry.ts`",
  "3. the server's `acceptChanges`",
  "",
  "| File | Sorted | Tests |",
  "| --- | --- | --- |",
  "| queue.ts | no | 12 |",
  "| retry.ts | yes | 4 |",
  "",
  "The fix is one line:",
  "",
  "```ts",
  "return pending.sort((a, b) => a.at - b.at);",
  "```",
].join("\n");

/**
 * The chat of the chat screen: every kind of entry in one turn. Bubbles both ways, markdown with a list, a
 * table and code, tools that succeeded and failed, a short Edit diff (open) and a long Write diff (collapsed), a
 * subagent with a tool of its own, an error, and a tool still running at the end.
 */
export function richChat(): ChatItem[] {
  return [
    KoeWire.userItem("r-01", minutesAgo(20), "Edits made offline arrive out of order. Find why, fix it and add tests.", { sessionId: ORBIT_MAIN }),
    tool("r-02", 19, "Grep", { pattern: "flush\\(" }, { primaryInfo: "flush\\(", resultInfo: "3 files" }),
    KoeWire.assistantItem("r-03", minutesAgo(18), MARKDOWN_ANSWER, { sessionId: ORBIT_MAIN }),
    tool("r-04", 17, "Edit", { file_path: EDIT_DIFF.filePath, old_string: "return queue.filter", new_string: "const pending = queue.filter" }, { primaryInfo: "web/src/sync/queue.ts" }, EDIT_DIFF),
    tool("r-05", 16, "Write", { file_path: WRITE_DIFF.filePath, content: "" }, { primaryInfo: "web/src/sync/queue.test.ts" }, WRITE_DIFF),
    tool("r-06", 15, "Bash", { command: "npm run lint" }, { primaryInfo: "npm run lint", resultInfo: "exit code 1" }, undefined, "failed"),
    chatItem("r-07", 14, {
      kind: "subagent",
      subagent: { agentId: "agent-explore-1", toolUseId: "r-07", subagentType: "Explore", description: "Find every caller of flush", toolCount: 6, running: false },
    }),
    tool("r-08", 13, "Read", { file_path: `${ORBIT_ROOT}/web/src/sync/retry.ts` }, { primaryInfo: "web/src/sync/retry.ts", resultInfo: "58 lines" }, undefined, "succeeded", "agent-explore-1"),
    chatItem("r-09", 12, { kind: "error", error: { message: { code: "agent_error", args: new Map([["message", KoeValue.str("The lint server stopped answering.")]]), text: "The lint server stopped answering." } } }),
    KoeWire.userItem("r-10", minutesAgo(3), "Run the sync tests again.", { sessionId: ORBIT_MAIN }),
    tool("r-11", 2, "Bash", { command: "npm test -- sync" }, { primaryInfo: "npm test -- sync" }, undefined, "running"),
  ];
}

/** The question «orbit docs» asks instead of its permission (the question screen). */
export function sampleQuestion(): Session["pendingPermission"] {
  return {
    requestId: "request-sample-question",
    toolUseId: "toolu_sample_question",
    tool: "AskUserQuestion",
    message: KoeWireFixtures.permissionMessage("Which docs should I rebuild?"),
    allowAlways: false,
    question: {
      questions: [
        {
          question: "Which docs should I rebuild?",
          header: "Docs",
          options: [
            { label: "Only the sync guide", description: "Fast: one page changed." },
            { label: "Everything", description: "Slower, clears every cached page." },
            { label: "Nothing for now" },
          ],
        },
      ],
      currentIndex: 0,
      answers: [],
    },
  };
}

// --- Files and git ----------------------------------------------------------------------------------------------

const QUEUE_HEAD = `export interface Change {
  id: string;
  at: number;
  sent: boolean;
}

/** The changes made while offline, in the order they were queued. */
export function flush(queue: Change[]): Change[] {
  return queue.filter((change) => !change.sent);
}
`;

const QUEUE_NOW = `export interface Change {
  id: string;
  at: number;
  sent: boolean;
}

/** The changes made while offline, in the order they were queued. */
export function flush(queue: Change[]): Change[] {
  const pending = queue.filter((change) => !change.sent);
  // Oldest first, so a later edit never lands before an earlier one.
  return pending.sort((a, b) => a.at - b.at);
}
`;

/** What the files screen opens: Go, which Monaco colours without a language worker, so it settles at once. */
const SERVER_MAIN = `package main

import (
	"log"
	"net/http"
	"time"
)

// The sync server: it takes the changes of every client and keeps them in the order they were made.
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /changes", acceptChanges)
	mux.HandleFunc("GET /changes", listChanges)

	server := &http.Server{
		Addr:         ":8080",
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
	}
	log.Printf("listening on %s", server.Addr)
	log.Fatal(server.ListenAndServe())
}
`;

const README = "# Orbit Notes\n\nNotes that work offline.\n";

const ORBIT_GIT: Record<string, FakeGitFile> = {
  "README.md": { head: README, index: README, working: `${README}\n## Sync\n\nEdits made offline are sent oldest first.\n` },
  "package.json": { head: '{\n  "name": "orbit-notes",\n  "private": true\n}\n', index: '{\n  "name": "orbit-notes",\n  "private": true\n}\n', working: '{\n  "name": "orbit-notes",\n  "private": true\n}\n' },
  "web/src/sync/queue.ts": { head: QUEUE_HEAD, index: QUEUE_HEAD, working: QUEUE_NOW },
  "web/src/sync/types.ts": { head: "export interface Change {\n  id: string;\n  at: number;\n  sent: boolean;\n}\n", index: "export interface Change {\n  id: string;\n  at: number;\n  sent: boolean;\n}\n", working: "export interface Change {\n  id: string;\n  at: number;\n  sent: boolean;\n}\n" },
  "web/src/sync/queue.test.ts": { working: 'import { flush } from "./queue";\n\ntest("oldest first", () => {\n  expect(flush([])).toEqual([]);\n});\n' },
  "web/src/app.tsx": { head: "export function App() {\n  return null;\n}\n", index: "export function App() {\n  return <Notes />;\n}\n", working: "export function App() {\n  return <Notes />;\n}\n" },
  "web/index.html": { head: "<!doctype html>\n<title>Orbit Notes</title>\n", index: "<!doctype html>\n<title>Orbit Notes</title>\n", working: "<!doctype html>\n<title>Orbit Notes</title>\n" },
  "server/main.go": { head: SERVER_MAIN, index: SERVER_MAIN, working: SERVER_MAIN },
  "server/go.mod": { head: "module example.com/orbit\n\ngo 1.24\n", index: "module example.com/orbit\n\ngo 1.24\n", working: "module example.com/orbit\n\ngo 1.24\n" },
  "docs/sync.md": { head: "# Sync\n", index: "# Sync\n", working: undefined },
  "LICENSE": { head: "MIT License\n", index: "MIT License\n", working: "MIT License\n" },
};

const LIGHTHOUSE_FILES: Record<string, string> = {
  [`${LIGHTHOUSE_ROOT}/README.md`]: "# Lighthouse\n\nA status page.\n",
  [`${LIGHTHOUSE_ROOT}/api/main.py`]: "def health():\n    return {'ok': True}\n",
  [`${LIGHTHOUSE_ROOT}/web/index.html`]: "<!doctype html>\n<title>Lighthouse</title>\n",
};

/** What the shell of «orbit main» shows. */
const SHELL_OUTPUT =
  "\u001b[32msam@workstation\u001b[0m:\u001b[34m~/code/orbit-notes\u001b[0m$ git status --short\r\n" +
  " M README.md\r\n M web/src/sync/queue.ts\r\n D docs/sync.md\r\n?? web/src/sync/queue.test.ts\r\n" +
  "\u001b[32msam@workstation\u001b[0m:\u001b[34m~/code/orbit-notes\u001b[0m$ npm test -- sync\r\n\r\n" +
  " \u001b[32m✓\u001b[0m web/src/sync/queue.test.ts \u001b[2m(12 tests)\u001b[0m\r\n\r\n" +
  " \u001b[1mTest Files\u001b[0m  \u001b[32m1 passed\u001b[0m (1)\r\n" +
  " \u001b[1m     Tests\u001b[0m  \u001b[32m12 passed\u001b[0m (12)\r\n\r\n" +
  "\u001b[32msam@workstation\u001b[0m:\u001b[34m~/code/orbit-notes\u001b[0m$ ";

/**
 * «orbit main»'s agent in its terminal, as OpenCode draws it: the alternate screen on its own near-black, the last
 * answer, and at its foot the folder and the agent's version (what `terminal-barra-inferior.png` shows of OpenCode),
 * so a capture tells whether the last rows are whole and its background reaches the panel's edges.
 */
export const AGENT_OUTPUT =
  "\u001b[?1049h\u001b[48;2;10;10;10m\u001b[2J\u001b[H" +
  "\r\n  \u001b[38;5;75m┃\u001b[0m\u001b[48;2;10;10;10m  Make the offline queue retry with backoff.\u001b[K\r\n\r\n" +
  "  I changed \u001b[1mweb/src/sync/queue.ts\u001b[22m so a failed upload waits 1 s, 2 s, 4 s… up to a minute.\u001b[K\r\n" +
  "  \u001b[32m✓\u001b[39m web/src/sync/queue.test.ts \u001b[2m(12 tests)\u001b[22m\u001b[K\r\n\r\n" +
  "  \u001b[38;5;75m▣\u001b[39m  Build · \u001b[2mClaude Sonnet 5.5\u001b[22m\u001b[K\r\n" +
  "\u001b[200B\u001b[2A" +
  "  \u001b[2m~/code/\u001b[22morbit-notes\u001b[K\r\n\r\n" +
  "  \u001b[32m●\u001b[39m \u001b[1mOpen\u001b[22m\u001b[1mCode\u001b[22m \u001b[2m1.19.5\u001b[22m\u001b[K";

// --- Tasks, knowledge, plan, MCP --------------------------------------------------------------------------------

function task(id: string, title: string, status: Task["status"], o: Partial<Task> = {}): Task {
  return { id, title, status, priority: "none", createdAt: minutesAgo(5 * 24 * 60), ...o };
}

/** The task in progress of Orbit Notes: the one the task detail screen opens. */
export const TASK_IN_PROGRESS = "7a5c0000-0000-4000-8000-000000000001";

const ORBIT_TASKS: Task[] = [
  task(TASK_IN_PROGRESS, "Sort offline edits before sending them", "in_progress", { priority: "high", area: "web", notes: "Edits made offline arrive out of order after a reconnect." }),
  task("7a5c0000-0000-4000-8000-000000000002", "Show a badge while changes wait to sync", "pending", { priority: "medium", area: "web" }),
  task("7a5c0000-0000-4000-8000-000000000003", "Retry failed uploads with backoff", "pending", { area: "server" }),
  task("7a5c0000-0000-4000-8000-000000000004", "Export notes as Markdown", "pending"),
  task("7a5c0000-0000-4000-8000-000000000005", "Add a dark app icon", "done", { completedAt: minutesAgo(26 * 60), resolution: "Icon added for both themes." }),
  task("7a5c0000-0000-4000-8000-000000000006", "Keep the cursor after a sync", "verified", { completedAt: minutesAgo(3 * 24 * 60), verifiedAt: minutesAgo(2 * 24 * 60) }),
];

function doc(id: string, kind: "procedure" | "note", slug: string, title: string, description: string, tags: string[], body: string): FakeKnowledgeDoc {
  return {
    entry: { id, kind, slug, title, description, tags, createdAt: minutesAgo(9 * 24 * 60), updatedAt: minutesAgo(2 * 24 * 60), author: "user", reviewed: true },
    body,
    files: [],
  };
}

const ORBIT_KNOWLEDGE: FakeKnowledgeDoc[] = [
  doc("k-0001", "procedure", "release-the-web-client", "Release the web client", "Build, tag and publish a new version of the web client.", ["release", "web"], "# Release\n\n1. `npm run build`\n2. Tag the version.\n3. Publish the bundle."),
  doc("k-0002", "procedure", "reset-the-sync-database", "Reset the sync database", "Start the local sync server from an empty database.", ["server"], "# Reset\n\nStop the server and delete `server/data/`."),
  doc("k-0003", "note", "why-changes-carry-a-timestamp", "Why changes carry a timestamp", "The queue sorts by it after a reconnect.", ["sync"], "Every change records when it was made."),
  unreviewed(
    doc("k-0004", "note", "the-sync-tests-need-a-server", "The sync tests need a server", "Start the local sync server before `npm test -- sync`.", ["sync", "tests"], "The sync tests talk to `localhost:8080`."),
    "session",
    "orbit docs",
  ),
];

/** `value` written by an agent and not reviewed yet: the orange dot and the review notice. */
function unreviewed(value: FakeKnowledgeDoc, author: "orchestrator" | "session", authorSession?: string): FakeKnowledgeDoc {
  return { ...value, entry: { ...value.entry, author, reviewed: false, ...(authorSession === undefined ? {} : { authorSession }) } };
}

const GLOBAL_KNOWLEDGE: FakeKnowledgeDoc[] = [
  doc("k-0101", "note", "commit-messages", "Commit messages", "Short imperative subject, body explains why.", ["git"], "Subject under 72 characters."),
  doc(
    "k-0102",
    "procedure",
    "open-a-pull-request",
    "Open a pull request",
    "Rebase, run the checks and open the pull request with a summary.",
    ["git", "review"],
    "# Open a pull request\n\n1. Rebase on `main`.\n2. Run `npm test` and the linter.\n3. Open the pull request with a summary of **why** the change is needed.\n\n> Keep pull requests small: one change each.",
  ),
  unreviewed(
    doc(
      "k-0103",
      "procedure",
      "write-release-notes",
      "Write release notes",
      "Group the changes since the last tag by what the user notices.",
      ["release"],
      "# Release notes\n\n1. List the commits since the last tag: `git log v1.2.0..HEAD --oneline`.\n2. Group them as **New**, **Better** and **Fixed**.\n3. Write each line for the user, not for the team.",
    ),
    "orchestrator",
  ),
  doc("k-0104", "note", "time-zones-are-stored-in-utc", "Time zones are stored in UTC", "Every timestamp is UTC; the apps convert it to local time.", ["data"], "Store UTC, show local time."),
];

/** «Offline sync», the plan of Orbit Notes. */
export const ORBIT_PLAN_ID = "91a40000-0000-4000-8000-000000000001";

const ORBIT_PLAN = plan({
  id: ORBIT_PLAN_ID,
  projectId: ORBIT,
  number: 3,
  title: "Offline sync",
  goal: "Edits made offline reach the server in order, and the user sees what is still waiting.",
  status: "running",
  createdAt: minutesAgo(4 * 24 * 60),
  startedAt: minutesAgo(2 * 24 * 60 + 10),
  steps: [planStep({ number: 1, title: "Sync offline edits", status: "running" })],
});

const MCP_SEED = {
  user: {
    "issue-tracker": { type: "http", url: "https://mcp.example.com/issues" },
    browser: { type: "stdio", command: "npx", args: ["-y", "example-browser-mcp"] },
  },
  projects: {
    [ORBIT]: {
      folders: [ORBIT_ROOT],
      project: {
        "orbit-db": { definition: { type: "stdio", command: "node", args: ["tools/db-mcp.js"] }, approval: "approved" },
      },
      local: {
        "notes-search": { type: "stdio", command: "node", args: ["tools/search-mcp.js", "--index", "web/.index"], env: new Map([["SEARCH_TOKEN", "sample-token-0000"]]) },
      },
      disabled: ["browser"],
      differing: [["notes-search", ["web"]]],
    },
  },
  tools: {
    "orbit-db": {
      status: "listed",
      tools: [
        { name: "query", description: "Runs a read-only query." },
        { name: "schema", description: "Describes the tables." },
        { name: "migrate", description: "Applies the pending migrations." },
      ],
    },
  },
} satisfies ConstructorParameters<typeof FakeMcp>[0];

/**
 * The plan of the screens of a plan made of steps, in place of the sample's: more than forty steps,
 * invented in Spanish (the texts of a plan are whoever planned it's), at work with a contract to approve or completed.
 * `o`: what a screen changes of it.
 */
export function stepsPlan(world: SampleWorld, moment: LongPlanMoment, o: Partial<Plan> = {}): void {
  world.plans.remove(ORBIT_PLAN_ID);
  world.plans.upsert({ ...longPlan(moment, { projectId: ORBIT, now: SAMPLE_NOW }), ...o });
}
