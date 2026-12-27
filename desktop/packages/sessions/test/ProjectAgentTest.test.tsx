/*
 * «Agente del proyecto», in the menu of a project's row and of the header's title: what it lists and marks, and the
 * one `project.update` of each change.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { sessionRef } from "@koe/state";
import { FakeRpcError, KoeWire, KoeWireFixtures, resultFields } from "@koe/testing";
import { type AgentSettings, type CatalogAgent, type Project, RpcMethods } from "@koecode/koewire";
import { act, cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import type { FakeContextMenu } from "../../shell/src/index";
import { type Mounted, P_WEB, S_WEB, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { engineText, sessionsFeature, textOf } from "../src/index";
import { es, serveStartingAgents, updateCalls } from "./newSessionRig";
import { optionTexts, optionsOf, pickOption, selectValue } from "./selects";

afterEach(cleanup);

const CATALOG: CatalogAgent[] = [
  { id: "claude_code", name: "Claude Code", provider: "claude_code", origin: "included", installed: true, login: "ok" },
  { id: "codex", name: "Codex", provider: "codex", origin: "included", installed: true, login: "ok", models: [{ value: "gpt", displayName: "GPT" }, { value: "mini", displayName: "GPT mini" }], defaultModel: "gpt" },
  { id: "grok", name: "Grok", provider: "acp", origin: "included", installed: true, login: "required" },
  { id: "gemini", name: "Gemini CLI", provider: "acp", origin: "included", installed: false, login: "unchecked" },
];
// Hidden from «Nueva sesión», Codex may still be a project's own.
const SETTINGS: AgentSettings = { sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true, agents: CATALOG.map((a) => ({ id: a.id, newSession: a.id !== "codex", plans: true })) };

async function rig(own: Partial<Project> = {}): Promise<Mounted> {
  const e = await twoEngines();
  const project: Project = { ...KoeWireFixtures.project(P_WEB, { name: "web" }), ...own };
  e.own.host.projects = [project];
  e.own.store.reload();
  const m = await mount({ features: [sessionsFeature], engines: e });
  const host = m.engines.own.host;
  host.handlers.set(RpcMethods.AgentsList.name, () => resultFields(RpcMethods.AgentsList, { agents: CATALOG }));
  host.handlers.set(RpcMethods.AgentsSettings.name, () => resultFields(RpcMethods.AgentsSettings, { settings: SETTINGS }));
  serveStartingAgents(m, "own", "claude_code");
  await m.settle();
  return m;
}

const menu = (m: Mounted) => m.app.contextMenu as FakeContextMenu;
async function rowMenu(m: Mounted): Promise<string[]> {
  act(() => m.app.navigation.leaveProject());
  fireEvent.contextMenu(one(m.container, `.koe-project-row[data-project-id="${P_WEB}"]`), { clientX: 7, clientY: 9 });
  await m.settle();
  return menu(m).ids().filter((id) => !id.includes(":"));
}
async function openDialog(m: Mounted): Promise<void> {
  await rowMenu(m);
  act(() => menu(m).choose("agent"));
  await m.settle();
}
const dialog = () => one(document.body, ".koe-project-agent");
const field = (name: string) => one(dialog(), `[data-field="${name}"]`);
const hasModel = () => dialog().querySelector('[data-field="project-model"]') !== null;
async function pick(m: Mounted, name: string, value: string): Promise<void> {
  pickOption(field(name), value);
  await m.settle();
}
async function upsert(m: Mounted, project: Partial<Project>): Promise<void> {
  const before = m.engines.own.store.state.value.projects.get(P_WEB)!;
  const { agent: _, model: __, ...rest } = before;
  act(() => m.engines.own.link.current.emit(KoeWire.event({ type: "project.upsert", project: { ...rest, rev: before.rev + 1, ...project } })));
  await m.settle();
}

describe("«Agente del proyecto»", () => {
  it("is next to the colour and the icon, in the row's menu and in the title's", async () => {
    const m = await rig();
    expect((await rowMenu(m)).slice(0, 4)).toEqual(["rename", "color", "icon", "agent"]);
    expect(menu(m).item("agent")?.text).toBe(es("project_agent"));
    act(() => m.app.navigation.select(sessionRef(OWN_ENGINE_ID, S_WEB)));
    await m.settle();
    fireEvent.click(one(m.container, '[data-action="session-project"]'));
    await m.settle();
    fireEvent.click(one(document.body, '[role="menu"] [data-action="agent"]'));
    await m.settle();
    expect(textsOf(dialog(), ".koe-ui-dialog-title")).toEqual([es("project_agent")]);
  });

  it("without one of its own: the engine's default first and marked, then the installed agents, and no models", async () => {
    const m = await rig();
    await openDialog(m);
    expect(selectValue(field("project-agent"))).toBe("");
    expect(optionsOf(field("project-agent"))).toEqual([
      ["", es("model_default_named", "Claude Code")],
      ["claude_code", "Claude Code"],
      ["codex", "Codex"],
      ["grok", es("agent_with_status", "Grok", es("agent_state_signed_out"))],
    ]);
    expect(hasModel()).toBe(false);
  });

  it("each change is one project.update with only what changed, and the dialog shows what the engine answers", async () => {
    const m = await rig();
    await openDialog(m);
    await pick(m, "project-agent", "codex");
    expect(updateCalls(m)).toEqual([{ projectId: P_WEB, agent: "codex" }]);
    await upsert(m, { agent: "codex" });
    expect(selectValue(field("project-agent"))).toBe("codex");
    expect(optionTexts(field("project-model"))).toEqual([es("model_default_named", "GPT"), "GPT", "GPT mini"]);
    await pick(m, "project-model", "mini");
    await upsert(m, { agent: "codex", model: "mini" });
    expect(selectValue(field("project-model"))).toBe("mini");
    await pick(m, "project-model", "");
    await upsert(m, { agent: "codex" });
    // The one it has is not sent again.
    await pick(m, "project-agent", "codex");
    await pick(m, "project-agent", "");
    expect(updateCalls(m).slice(1)).toEqual([
      { projectId: P_WEB, model: "mini" },
      { projectId: P_WEB, model: "" },
      { projectId: P_WEB, agent: "" },
    ]);
    await upsert(m, {});
    expect(selectValue(field("project-agent"))).toBe("");
    expect(hasModel()).toBe(false);
  });

  it("another agent takes the model with it", async () => {
    const m = await rig({ agent: "codex", model: "mini" });
    await openDialog(m);
    expect([selectValue(field("project-agent")), selectValue(field("project-model"))]).toEqual(["codex", "mini"]);
    await pick(m, "project-agent", "grok");
    expect(updateCalls(m)).toEqual([{ projectId: P_WEB, agent: "grok" }]);
    await upsert(m, { agent: "grok" });
    expect(hasModel()).toBe(false);
  });

  it("one that is no longer installed stays listed and marked with its state, without models", async () => {
    const m = await rig({ agent: "gemini" });
    await openDialog(m);
    expect(selectValue(field("project-agent"))).toBe("gemini");
    expect(optionTexts(field("project-agent")).at(-1)).toBe(es("agent_with_status", "Gemini CLI", es("agent_state_not_installed")));
    expect(hasModel()).toBe(false);
  });

  it("a refusal is said in the app's language and nothing changes", async () => {
    const m = await rig();
    const detail = textOf("project_model_without_agent", {}, "a model without an agent");
    m.engines.own.host.handlers.set(RpcMethods.ProjectUpdate.name, () => {
      throw new FakeRpcError("invalid_params", "no such agent", { detail });
    });
    await openDialog(m);
    await pick(m, "project-agent", "codex");
    expect(textsOf(dialog(), '[role="alert"]')).toEqual([engineText(detail, "es")]);
    expect(selectValue(field("project-agent"))).toBe("");
  });
});
