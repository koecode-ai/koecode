/*
 * «New session» and «New project» (the sidebar's «+»), the folder browser of a remote engine and «Project agent», over
 * an engine that keeps the project's agent and lists its folders: Orbit Notes runs Codex with GPT-5.5
 * mini, the rest the engine's default agent, and a new project would be pink. Everything in it is made up.
 */
import { type FakeDomain, FakeRpcError, fakeMethod } from "@koe/testing";
import { type FolderEntry, KoeValue, RpcMethods } from "@koecode/koewire";
import { setFolderPicker } from "@koe/sessions";
import { agentsDomain, agentsWorld, sampleAgentSettings, sampleCatalog } from "./agents";
import PIXEL_GARDEN_PNG from "./fixtures/pixel-garden.png?inline";
import type { ScreenContext } from "./harness";
import { ATLAS, ATLAS_ROOT, ORBIT, REMOTE_ENGINE_ID, type SampleWorld, pngBytes, remoteWorld } from "./sample";
import type { ScreenEntry } from "./screens";
import { insideOrbit, projectMenuChoice } from "./sidebar";

/** A folder of the sample computer in no project. */
const NEW_IDEA = "/home/sam/new-idea";

/** The folders of «build-box», by the one they are in; Atlas's root says whose it is. */
const BUILD_BOX_FOLDERS: Readonly<Record<string, readonly FolderEntry[]>> = {
  "/": [{ name: "etc" }, { name: "home" }, { name: "srv" }, { name: "var" }],
  "/home": [{ name: "build" }],
  "/home/build": [{ name: "archive" }, { name: "services" }],
  "/home/build/services": [{ name: "invoices" }, { name: "mailer" }, { name: "weather-station" }],
  "/home/build/services/weather-station": [{ name: "api" }, { name: "dashboard" }],
  "/srv": [{ name: "atlas", projectId: ATLAS }, { name: "backups" }],
  "/srv/atlas": [{ name: "deploy" }, { name: "docs" }, { name: "web" }],
  "/srv/atlas/web": [],
};

/** What these forms ask an engine: the agent each project's sessions start on, the colour of its next project and, with `folders`, `folders.list` from `home`. */
function projectSetup(nextColor: string, folders: Readonly<Record<string, readonly FolderEntry[]>> = {}, home = "/"): FakeDomain {
  return {
    id: "screens.projectSetup",
    start: (engine) => void (engine.state.nextColor = nextColor),
    methods: {
      [RpcMethods.AgentsStarting.name]: fakeMethod(RpcMethods.AgentsStarting, (_params, { state }) => ({
        agent: "claude_code",
        projects: state.projects.map(({ id, agent = "claude_code" }) => ({ projectId: id, agent })),
      })),
      [RpcMethods.FoldersList.name]: fakeMethod(RpcMethods.FoldersList, ({ path = home }) => {
        const inside = folders[path];
        if (inside === undefined) {
          throw new FakeRpcError("not_found", "no such folder", {
            detail: { code: "folder_not_found", args: new Map([["path", KoeValue.str(path)]]), text: `The folder ${path} does not exist` },
          });
        }
        return { path, ...(path === "/" ? {} : { parent: path.slice(0, Math.max(path.lastIndexOf("/"), 1)) }), folders: [...inside] };
      }),
    },
  };
}

function setupWorld(world: SampleWorld): void {
  agentsWorld()(world);
  world.extraDomains.push(projectSetup("pink"));
  world.projects = world.projects.map((project) => (project.id === ORBIT ? { ...project, agent: "codex", model: "gpt-5.5-mini" } : project));
}

/** The same with «build-box» paired, which keeps its projects' agents too. */
function remoteSetupWorld(world: SampleWorld): void {
  setupWorld(world);
  world.remote = {
    ...remoteWorld(),
    extraDomains: [agentsDomain(sampleCatalog(), sampleAgentSettings()), projectSetup("orange", BUILD_BOX_FOLDERS, "/home/build")],
  };
}

async function openForm(ctx: ScreenContext, form: "new-session" | "new-project"): Promise<void> {
  await ctx.click('.koe-sidebar-header [data-action="new-menu"]');
  await ctx.click(`[role="menu"] [data-action="${form}"]`);
  await ctx.waitFor(`.koe-${form} .koe-new-session-form`);
  await ctx.settle();
}

/** Chooses `value` in the select `name` of `form`. */
async function choose(ctx: ScreenContext, form: string, name: string, value: string): Promise<void> {
  await ctx.click(`.${form} [data-field="${name}"]`);
  // A list that was open stays in the page, closed.
  const list = '[role="listbox"]:not([data-closed])';
  await ctx.click(`${list} [data-value="${value}"]`);
  await ctx.waitUntil(() => document.querySelector(list) === null, "closed list");
  await ctx.settle();
}

/** The folder of this computer the form `form` is given. */
async function pickFolder(ctx: ScreenContext, form: "koe-new-session" | "koe-new-project"): Promise<void> {
  setFolderPicker(ctx.app.client, { pick: async () => NEW_IDEA, home: async () => "/home/sam" });
  await ctx.click(`.${form} [data-action="pick-folder"]`);
  await ctx.waitFor(`.${form} [data-field="folder-path"]`);
  await ctx.settle();
}

/** «New session» on a folder in no project, then «New project…» with it, its agent chosen. */
async function projectForSession(ctx: ScreenContext): Promise<void> {
  await openForm(ctx, "new-session");
  await pickFolder(ctx, "koe-new-session");
  await ctx.click('.koe-new-session [data-field="no-project"] [data-action="new-project"]');
  await ctx.waitFor('.koe-new-project [data-field="for-session"]');
  await ctx.settle();
  await choose(ctx, "koe-new-project", "provider", "codex");
}

/** «New project» from «+» with its folder; with `picture`, a picture instead of the icon. */
async function newProject(ctx: ScreenContext, picture = false): Promise<void> {
  await openForm(ctx, "new-project");
  await pickFolder(ctx, "koe-new-project");
  if (!picture) return;
  const input = await ctx.waitFor(".koe-new-project-picture-input");
  if (!(input instanceof HTMLInputElement)) throw new Error("the picture's field is not an input");
  const files = new DataTransfer();
  files.items.add(new File([pngBytes(PIXEL_GARDEN_PNG).slice().buffer], "pixel-garden.png", { type: "image/png" }));
  input.files = files.files;
  input.dispatchEvent(new Event("change", { bubbles: true }));
  await ctx.waitFor(".koe-new-project-picture img");
  await ctx.settle();
}

/** Waits for the folder browser to show the folder `path`. */
async function browsing(ctx: ScreenContext, path: string): Promise<void> {
  await ctx.waitUntil(() => document.querySelector(".koe-folder-browser [data-field='crumbs']")?.getAttribute("title") === path, `the folder ${path}`);
  await ctx.settle();
}

/** The folder browser of «build-box» from `form`, inside `folders`. */
async function browse(ctx: ScreenContext, form: "new-session" | "new-project", ...folders: string[]): Promise<void> {
  await openForm(ctx, form);
  await choose(ctx, `koe-${form}`, "engine", REMOTE_ENGINE_ID);
  await ctx.click(`.koe-${form} [data-action="pick-folder"]`);
  for (const folder of folders) await ctx.click(`.koe-folder-browser [data-folder="${folder}"]`);
  await ctx.waitFor(".koe-folder-browser [data-field='crumbs']");
  await ctx.settle();
}

export const NEW_SESSION_SCREENS: readonly ScreenEntry[] = [
  // «New session» on Orbit Notes: the project's agent and model, chosen for the user.
  { name: "new-session", sample: setupWorld, open: (ctx) => openForm(ctx, "new-session") },
  // The same with another model chosen for this session.
  {
    name: "new-session-model",
    sample: setupWorld,
    open: async (ctx) => {
      await openForm(ctx, "new-session");
      await choose(ctx, "koe-new-session", "model", "gpt-5.5");
    },
  },
  // Inside Orbit Notes, «+» opens the form for the open project.
  {
    name: "new-session-in-project",
    sample: setupWorld,
    open: async (ctx) => {
      await insideOrbit(ctx);
      await ctx.click('.koe-sidebar-header [data-action="new-session"]');
      await ctx.waitFor(".koe-new-session .koe-new-session-form");
      await ctx.settle();
    },
  },
  // On an engine with no project yet: the folder chosen is in none, and the form offers «New project…» with it.
  {
    name: "new-session-first-project",
    sample: (world) => {
      setupWorld(world);
      world.projects = [];
    },
    open: async (ctx) => {
      await openForm(ctx, "new-session");
      await pickFolder(ctx, "koe-new-session");
      await ctx.waitFor('.koe-new-session [data-field="no-project"]');
    },
  },
  // «New project…» from «New session»: the same form with «Continue», which makes nothing yet.
  { name: "new-session-new-project", sample: setupWorld, open: projectForSession },
  // Back in «New session» with that project drafted: the session named after it and on its agent, and the note saying
  // the project is created with this session.
  {
    name: "new-session-pending-project",
    sample: setupWorld,
    open: async (ctx) => {
      await projectForSession(ctx);
      await ctx.click(".koe-new-project .koe-ui-dialog-primary");
      await ctx.waitFor(".koe-new-session .koe-new-session-form .koe-form-note");
      await ctx.settle();
    },
  },
  // «New project» from «+», its folder chosen: the name, the folder, its agent, the colour the engine gives it, the
  // icon in that colour and the picture.
  { name: "new-project", sample: setupWorld, open: (ctx) => newProject(ctx) },
  // The same with a picture: the icons dimmed.
  { name: "new-project-picture", sample: setupWorld, open: (ctx) => newProject(ctx, true) },
  // «New project» on a remote engine, its folder chosen in its browser.
  {
    name: "new-project-remote",
    sample: remoteSetupWorld,
    open: async (ctx) => {
      await browse(ctx, "new-project", "services", "weather-station");
      await ctx.click(".koe-folder-browser .koe-ui-dialog-primary");
      await ctx.waitFor('.koe-new-project [data-field="folder-path"]');
      await ctx.settle();
    },
  },
  // The remote engine's folders, for the project's root: where it is, the one above, those inside (Atlas's root dimmed,
  // with its name) and «New folder…».
  {
    name: "folder-browser",
    sample: remoteSetupWorld,
    open: async (ctx) => {
      await browse(ctx, "new-project");
      for (const path of ["/home", "/"]) {
        await ctx.click('.koe-folder-browser [data-action="go-up"]');
        await browsing(ctx, path);
      }
      await ctx.click('.koe-folder-browser [data-folder="srv"]');
      await browsing(ctx, "/srv");
    },
  },
  // The same for a session inside Atlas («+» with the project open): it starts at its root, which it does not leave.
  {
    name: "folder-browser-session",
    sample: remoteSetupWorld,
    open: async (ctx) => {
      await ctx.waitFor(`.koe-project-row[data-project-id="${ATLAS}"]`);
      ctx.app.navigation.enterProject(REMOTE_ENGINE_ID, ATLAS);
      await ctx.waitFor('[data-list="project"] .koe-project-main .koe-session-row');
      await ctx.click('.koe-sidebar-header [data-action="new-session"]');
      await ctx.waitFor(".koe-new-session .koe-new-session-form");
      await ctx.click('.koe-new-session [data-action="pick-folder"]');
      await browsing(ctx, ATLAS_ROOT);
    },
  },
  // «Project agent» of Orbit Notes's menu: its agent and its model.
  { name: "project-agent", sample: setupWorld, open: (ctx) => projectMenuChoice(ctx, ORBIT, "agent", '.koe-project-agent [data-field="project-model"]') },
  // «New project» on a folder the engine has no answer for: before making the project, whether the user trusts
  // it (`folder_trust.status` undecided). Only the engine's own computer asks (`desktop_app`).
  {
    name: "folder-trust",
    sample: (world) => {
      world.linuxRole = true;
      world.extraDomains.push({
        id: "screens.folderTrust",
        methods: { [RpcMethods.FolderTrustStatus.name]: fakeMethod(RpcMethods.FolderTrustStatus, () => ({ decision: "undecided" })) },
      });
    },
    open: async (ctx) => {
      await newProject(ctx);
      await ctx.click(".koe-new-project .koe-ui-dialog-primary");
      await ctx.waitFor('.koe-folder-trust [data-field="folder-trust-message"]');
    },
  },
];
