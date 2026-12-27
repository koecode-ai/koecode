/*
 * The agent and the model of «Nueva sesión» and «Nuevo proyecto» (agentForm.ts): the forms show what the engine would
 * start (the project's agent and model, else its default agent of sessions), and send only what the person chose.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { KoeWire, KoeWireFixtures, resultFields } from "@koe/testing";
import { type AgentSettings, type CatalogAgent, type Project, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, P_APP, P_REMOTE, P_WEB, REMOTE, S_WEB, all, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { type AgentOption, duplicatePreset, newProjectForm, newSessionForm, sessionAgentForm, sessionsFeature, setFolderPicker, withAgent, withModel } from "../src/index";
import { create, createButton, createCalls, dialog, es, field, hasField, openForm, openProjectForm, projectCalls, projectCreateButton, projectDialog, projectField, serveProjects, serveStartingAgents, set, updateCalls } from "./newSessionRig";
import { optionTexts, optionsOf, pickOption, selectValue } from "./selects";

afterEach(cleanup);

const model = (value: string, displayName: string) => ({ value, displayName });
const agent = (id: string, name: string, extra: Partial<CatalogAgent> = {}): CatalogAgent => ({
  id,
  name,
  provider: id === "claude_code" || id === "codex" ? id : "acp",
  origin: "included",
  installed: true,
  login: "ok",
  ...extra,
});
const CATALOG: CatalogAgent[] = [
  agent("claude_code", "Claude Code", { models: [model("opus", "Opus"), model("sonnet", "Sonnet")], defaultModel: "opus" }),
  agent("codex", "Codex", { models: [model("gpt", "GPT"), model("mini", "GPT mini")] }),
  agent("gemini", "Gemini CLI"),
  agent("grok", "Grok"),
];
const settings = (hidden: readonly string[] = []): AgentSettings => ({
  sessionAgent: "claude_code",
  planAgent: "claude_code",
  coAuthorship: true,
  agents: CATALOG.map((a) => ({ id: a.id, newSession: !hidden.includes(a.id), plans: true })),
});

const APP: Project = { ...KoeWireFixtures.project(P_APP, { name: "app" }), rootDirectory: "/home/ana/app", agent: "codex", model: "mini" };
const WEB: Project = { ...KoeWireFixtures.project(P_WEB, { name: "web" }), rootDirectory: "/home/ana/web", agent: "gemini" };
const PLAIN: Project = { ...KoeWireFixtures.project(P_REMOTE, { name: "suelto" }), rootDirectory: "/home/ana/suelto" };

async function mounted(o: { projects?: Project[]; catalog?: CatalogAgent[]; hidden?: string[]; passedOver?: string[] } = {}): Promise<Mounted> {
  const e = await twoEngines();
  e.own.host.projects = o.projects ?? [APP, WEB, PLAIN];
  e.own.store.reload();
  const m = await mount({ features: [sessionsFeature], engines: e });
  for (const engine of ["own", "remote"] as const) {
    m.engines[engine].host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents: o.catalog ?? CATALOG }));
    m.engines[engine].host.handlers.set(RpcMethods.AgentsSettings.name, () => resultFields(RpcMethods.AgentsSettings, { settings: settings(o.hidden) }));
    serveStartingAgents(m, engine, "claude_code", o.passedOver);
  }
  await m.settle();
  return m;
}

/** Opens «Nueva sesión» from the «+» on project `app`, the first of the own engine. */
async function openOn(m: Mounted): Promise<void> {
  await openForm(m);
  if (selectValue(field(m, "engine")) !== OWN_ENGINE_ID) await set(m, "engine", OWN_ENGINE_ID);
}

async function pickFolder(m: Mounted, path: string): Promise<void> {
  setFolderPicker(m.app.client, { pick: async () => path });
  fireEvent.click(one(dialog(m), '[data-action="pick-folder"]'));
  await m.settle();
}

const shown = (m: Mounted) => [selectValue(field(m, "provider")), hasField(m, "model") ? selectValue(field(m, "model")) : null];
const NOTHING = { kind: "agent" };
const sentAgent = (m: Mounted) => createCalls(m).map(({ agent, provider, model }) => ({ agent, provider, model }));

describe("the agent and the model of «Nueva sesión»", () => {
  it("shows the project's agent and model, the model right under the agent, and untouched sends neither", async () => {
    const m = await mounted();
    await openOn(m);
    expect(all(dialog(m), "[data-field]").map((e) => e.getAttribute("data-field"))).toEqual(["engine", "folder-path", "provider", "model", "name"]);
    expect(textsOf(dialog(m), ".koe-form-label")).toEqual([es("engine"), es("new_session_folder"), es("agent"), es("usage_model"), es("new_session_name")]);
    expect(shown(m)).toEqual(["codex", ""]);
    // «Predeterminado» first, with the project's model, which is the one that starts.
    expect(optionTexts(field(m, "model"))).toEqual([es("model_default_named", "GPT mini"), "GPT", "GPT mini"]);
    await create(m);
    expect(createCalls(m)).toEqual([{ projectId: P_APP, name: "app", ...NOTHING }]);
  });

  it("inside a project it has the same fields without the engine", async () => {
    const m = await mounted();
    act(() => newSessionForm(m.app.client).show({ engineId: OWN_ENGINE_ID, projectId: P_APP, inProject: true }));
    await m.settle();
    expect(all(dialog(m), "[data-field]").map((e) => e.getAttribute("data-field"))).toEqual(["folder-path", "provider", "model", "name"]);
    expect(shown(m)).toEqual(["codex", ""]);
  });

  it("another folder shows its project's, unless the agent was chosen by hand; a project without one, the engine's default agent of sessions", async () => {
    const m = await mounted();
    await openOn(m);
    // A model chosen alone goes with its project.
    await set(m, "model", "gpt");
    await pickFolder(m, "/home/ana/web/src");
    // Gemini CLI offers no models: no row.
    expect(shown(m)).toEqual(["gemini", null]);
    await pickFolder(m, "/home/ana/suelto");
    expect(shown(m)).toEqual(["claude_code", ""]);
    expect(optionTexts(field(m, "model"))[0]).toBe(es("model_default_named", "Opus"));
    await pickFolder(m, "/home/ana/app");
    expect(shown(m)).toEqual(["codex", ""]);

    await set(m, "provider", "claude_code");
    await set(m, "model", "sonnet");
    await pickFolder(m, "/home/ana/web");
    expect(shown(m)).toEqual(["claude_code", "sonnet"]);
    await create(m);
    expect(sentAgent(m)).toEqual([{ agent: "claude_code", provider: undefined, model: "sonnet" }]);
  });

  it("another engine starts over, also after an agent chosen by hand", async () => {
    const m = await mounted();
    await openOn(m);
    await set(m, "provider", "grok");
    await set(m, "engine", REMOTE);
    expect(shown(m)).toEqual(["claude_code", ""]);
    await set(m, "engine", OWN_ENGINE_ID);
    expect(shown(m)).toEqual(["codex", ""]);
  });

  it("a model goes with its agent, and another agent goes back to «Predeterminado»", async () => {
    const m = await mounted();
    await openOn(m);
    await set(m, "model", "gpt");
    expect(shown(m)).toEqual(["codex", "gpt"]);
    await set(m, "provider", "claude_code");
    expect(shown(m)).toEqual(["claude_code", ""]);
    await set(m, "provider", "codex");
    expect(shown(m)).toEqual(["codex", ""]);
    await set(m, "model", "gpt");
    await create(m);
    expect(sentAgent(m)).toEqual([{ agent: "codex", provider: undefined, model: "gpt" }]);
  });

  it("an agent chosen alone goes without a model; «Predeterminado» again with the agent untouched sends nothing", async () => {
    const m = await mounted();
    await openOn(m);
    await set(m, "provider", "claude_code");
    await create(m);
    await openOn(m);
    await set(m, "model", "gpt");
    await set(m, "model", "");
    await create(m);
    expect(sentAgent(m)).toEqual([
      { agent: "claude_code", provider: undefined, model: undefined },
      { agent: undefined, provider: undefined, model: undefined },
    ]);
  });

  it("the project's agent shows and is offered also when hidden from «Nueva sesión»", async () => {
    const m = await mounted({ hidden: ["codex"] });
    await openOn(m);
    expect(shown(m)).toEqual(["codex", ""]);
    expect(optionsOf(field(m, "provider")).map(([id]) => id)).toEqual(["claude_code", "codex", "gemini", "grok"]);
    await pickFolder(m, "/home/ana/web");
    expect(optionsOf(field(m, "provider")).map(([id]) => id)).toEqual(["claude_code", "gemini", "grok"]);
  });

  it.each([
    ["not installed", CATALOG.map((a) => (a.id === "codex" ? { ...a, installed: false } : a))],
    ["the engine cannot run", CATALOG.map((a) => (a.id === "codex" ? { ...a, unavailable: { code: "agent_too_old", text: "too old" } } : a))],
    ["gone from the catalogue", CATALOG.filter((a) => a.id !== "codex")],
  ])("a project's agent %s gives way to the engine's default agent of sessions, with its own model", async (_, catalog) => {
    const m = await mounted({ catalog, passedOver: ["codex"] });
    await openOn(m);
    expect(shown(m)).toEqual(["claude_code", ""]);
    expect(optionTexts(field(m, "model"))[0]).toBe(es("model_default_named", "Opus"));
    await create(m);
    expect(sentAgent(m)).toEqual([{ agent: undefined, provider: undefined, model: undefined }]);
  });

  it("a project's agent not signed in shows, as it is the one the engine would start: «Crear» off, with the reason", async () => {
    const m = await mounted({ catalog: CATALOG.map((a) => (a.id === "codex" ? { ...a, login: "required" } : a)) });
    await openOn(m);
    expect(shown(m)[0]).toBe("codex");
    expect(createButton(m).disabled).toBe(true);
    expect(dialog(m).textContent).toContain(es("agent_signed_out_note", "Codex"));
  });

  it("shows the agent the engine says, whatever the project and the settings say, and the same once it says another", async () => {
    const m = await mounted();
    const says = (agent?: string) =>
      m.engines.own.host.handlers.set(RpcMethods.AgentsStarting.name, () => resultFields(RpcMethods.AgentsStarting, { agent: "gemini", projects: [{ projectId: P_APP, ...(agent === undefined ? {} : { agent }) }] }));
    says("grok");
    await openOn(m);
    expect(shown(m)).toEqual(["grok", null]);
    says("gemini");
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "agents.settings_changed", settings: settings() })));
    await m.settle();
    expect(shown(m)).toEqual(["gemini", null]);
    says();
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "agents.settings_changed", settings: settings() })));
    await m.settle();
    expect(shown(m)).toEqual(["", null]);
    expect(createButton(m).disabled).toBe(true);
    expect(dialog(m).textContent).toContain(es("agent_none_available"));
  });

  it("a project that arrives, or gets another agent, with the form open shows its own; what was chosen stays", async () => {
    const m = await mounted({ projects: [] });
    await openOn(m);
    expect(shown(m)).toEqual(["claude_code", ""]);
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "project.upsert", project: APP })));
    await m.settle();
    expect(shown(m)).toEqual(["codex", ""]);
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "project.upsert", project: { ...APP, rev: APP.rev + 1, agent: "gemini" } })));
    await m.settle();
    expect(shown(m)).toEqual(["gemini", null]);
    await set(m, "provider", "grok");
    act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "project.upsert", project: { ...APP, rev: APP.rev + 2 } })));
    await m.settle();
    expect(shown(m)).toEqual(["grok", null]);
  });

  it("«Duplicar» starts on the original's agent, sent as chosen, while it can run", async () => {
    const m = await mounted();
    const state = m.engines.own.store.state.value;
    const session = { ...state.sessions.get(S_WEB)!, projectId: P_APP };
    const open = async (id: string) => {
      act(() => newSessionForm(m.app.client).show(duplicatePreset(OWN_ENGINE_ID, session, state.projects.get(P_APP), "copia", id)));
      await m.settle();
    };
    await open("grok");
    expect(shown(m)).toEqual(["grok", null]);
    await create(m);
    await open("gone");
    expect(shown(m)).toEqual(["codex", ""]);
    await create(m);
    expect(sentAgent(m).map((sent) => sent.agent)).toEqual(["grok", undefined]);
  });
});

describe("the project's agent in «Nuevo proyecto»", () => {
  const ROOT = "/home/ana/nuevo";
  const pickRoot = async (m: Mounted) => {
    setFolderPicker(m.app.client, { pick: async () => ROOT });
    fireEvent.click(one(projectDialog(), '[data-action="pick-folder"]'));
    await m.settle();
  };
  const pick = async (m: Mounted, name: string, value: string) => {
    pickOption(projectField(name), value);
    await m.settle();
  };
  const submit = async (m: Mounted) => {
    fireEvent.click(projectCreateButton());
    await m.settle();
  };
  /** «Nueva sesión» with a folder in no project, and from it «Nuevo proyecto…». */
  const toNewProject = async (m: Mounted, before: () => Promise<void> = async () => undefined) => {
    await openOn(m);
    await pickFolder(m, ROOT);
    await before();
    fireEvent.click(one(dialog(m), '[data-action="new-project"]'));
    await m.settle();
  };

  it("from the «+»: the fields in order with their note; only what was chosen is sent, as the project's own", async () => {
    const m = await mounted();
    serveProjects(m);
    await openProjectForm(m);
    if (selectValue(projectField("engine")) !== OWN_ENGINE_ID) await pick(m, "engine", OWN_ENGINE_ID);
    expect(textsOf(projectDialog(), ".koe-form-label").slice(0, 7)).toEqual([
      es("engine"),
      es("project_name"),
      es("new_project_folder"),
      es("agent"),
      es("usage_model"),
      es("project_color"),
      es("project_icon"),
    ]);
    expect(textsOf(projectDialog(), '[data-field="agent-use"]')).toEqual([es("project_agent_note")]);
    expect(selectValue(projectField("provider"))).toBe("claude_code");
    await pickRoot(m);
    await submit(m);
    expect(projectCalls(m).map(({ agent, model, mainSession }) => ({ agent, model, mainSession }))).toEqual([{ agent: undefined, model: undefined, mainSession: { start: true } }]);
  });

  it("a model chosen alone goes with its agent", async () => {
    const m = await mounted();
    serveProjects(m);
    act(() => newProjectForm(m.app.client).show({ engineId: OWN_ENGINE_ID, folder: ROOT }));
    await m.settle();
    await pick(m, "model", "sonnet");
    await submit(m);
    expect(projectCalls(m).map(({ agent, model, mainSession }) => ({ agent, model, mainSession }))).toEqual([{ agent: "claude_code", model: "sonnet", mainSession: { start: true } }]);
  });

  it("from «Nueva sesión»: what is chosen for the project shows back there and goes in its one project.create", async () => {
    const m = await mounted();
    serveProjects(m);
    await toNewProject(m, () => set(m, "provider", "grok"));
    expect(textsOf(projectDialog(), ".koe-form-label").slice(0, 5)).toEqual([es("engine"), es("project_name"), es("new_project_folder"), es("agent"), es("usage_model")]);
    expect(textsOf(projectDialog(), '[data-field="agent-use"]')).toEqual([es("project_agent_note")]);
    expect(projectCreateButton().textContent).toBe(es("new_project_continue"));
    await pick(m, "provider", "codex");
    await pick(m, "model", "mini");
    await submit(m);
    expect(projectCalls(m)).toEqual([]);
    expect(shown(m)).toEqual(["codex", ""]);
    expect(optionTexts(field(m, "model"))[0]).toBe(es("model_default_named", "GPT mini"));
    // The session may still take another model of its own.
    await set(m, "model", "gpt");
    await create(m);
    expect(projectCalls(m)).toEqual([
      {
        name: "nuevo",
        rootDirectory: ROOT,
        icon: "folder.fill",
        agent: "codex",
        model: "mini",
        mainSession: { name: "nuevo", agent: "codex", model: "gpt", start: true },
      },
    ]);
    expect(createCalls(m)).toEqual([]);
    expect(updateCalls(m)).toEqual([]);
  });

  it("from «Nueva sesión» with nothing chosen for the project, the agent chosen by hand there stays, with its model", async () => {
    const m = await mounted();
    serveProjects(m);
    await toNewProject(m, async () => {
      await set(m, "provider", "codex");
      await set(m, "model", "gpt");
    });
    await submit(m);
    expect(shown(m)).toEqual(["codex", "gpt"]);
    await create(m);
    expect(projectCalls(m).map(({ agent, model, mainSession }) => ({ agent, model, mainSession }))).toEqual([
      { agent: undefined, model: undefined, mainSession: { name: "nuevo", agent: "codex", model: "gpt", start: true } },
    ]);
  });

  it("another engine starts over its agent; «Más agentes…» from the form opened by «Nueva sesión» leaves both", async () => {
    const m = await mounted();
    await toNewProject(m);
    await pick(m, "provider", "grok");
    await pick(m, "engine", REMOTE);
    expect(selectValue(projectField("provider"))).toBe("claude_code");
    fireEvent.click(one(projectDialog(), '[data-action="more-agents"]'));
    await m.settle();
    expect(document.body.querySelector(".koe-new-session, .koe-new-project")).toBeNull();
    expect(m.app.navigation.state.value.settingsEngineId).toBe(REMOTE);
  });
});

describe("sessionAgentForm", () => {
  const option = (id: string, extra: Partial<AgentOption> = {}): AgentOption => ({ id, name: id, icon: { kind: "symbol", name: "cpu" } as never, status: "available", ...extra });
  const options = [option("claude_code", { models: [model("opus", "Opus")] }), option("codex", { models: [model("gpt", "GPT")] })];

  it("a model the agent no longer offers is «Predeterminado», and a default it does not list is named by its id", () => {
    const form = sessionAgentForm(options, undefined, "codex", withModel({}, "gone", "codex"), { agent: "codex", model: "old" });
    expect([form.agent?.id, form.model, form.models[0], form.sent.model]).toEqual(["codex", null, { value: null, name: "old" }, undefined]);
  });

  it("choosing the same agent keeps its model; with none known, «Predeterminado» names none", () => {
    const form = sessionAgentForm(options, undefined, "claude_code", withAgent(withModel({}, "gpt", "codex"), "codex"));
    expect([form.agent?.id, form.model, form.models[0]]).toEqual(["codex", "gpt", { value: null }]);
  });
});
