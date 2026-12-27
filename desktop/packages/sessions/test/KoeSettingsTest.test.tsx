/*
 * Settings › Agents › Defaults: «Agente de Koe» with only the agents the engine lists, confirmed before
 * `koe.update_agent`; no mode and no wake settings; and read only where the connection may not change it. Over the app's window with two fake engines and the double of `src/testing/`.
 */
import type { DesktopOs } from "@koe/state";
import { FakeRpcError, resultFields } from "@koe/testing";
import { createTexts } from "@koe/texts";
import { RpcMethods } from "@koecode/koewire";
import { act, cleanup } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type Mounted, REMOTE, mount, one, textsOf, twoEngines } from "../../shell/test/support";
import { pauseChange, sessionsFeature } from "../src/index";
import { type KoeEngineDouble, koeAgentOptions } from "../src/testing";
import { click, installKoe } from "./koeRig";
import { optionTexts, pickOption, selectValue } from "./selects";

const started: (() => void)[] = [];

afterEach(() => {
  for (const stop of started.splice(0)) stop();
  cleanup();
});

const es = createTexts("es").t;
const M = RpcMethods;

interface Rig {
  readonly m: Mounted;
  readonly own: KoeEngineDouble;
  readonly remote: KoeEngineDouble;
}

/** Two engines with independent Koe defaults. */
async function rig(prepare: (own: KoeEngineDouble, remote: KoeEngineDouble) => void = () => {}, o: { os?: DesktopOs; engineId?: string } = {}): Promise<Rig> {
  const engines = await twoEngines({ os: o.os ?? "linux" });
  const own = installKoe(engines.own);
  const remote = installKoe(engines.remote);
  for (const { host } of [engines.own, engines.remote]) {
    host.handlers.set(M.AgentsList.name, () => resultFields(M.AgentsList, { agents: [] }));
    host.handlers.set(M.AgentsSettings.name, () => resultFields(M.AgentsSettings, {
      settings: { sessionAgent: "claude_code", planAgent: "claude_code", coAuthorship: true, agents: [] },
    }));
  }
  prepare(own, remote);
  const m = await mount({ features: [sessionsFeature], engines });
  started.push(m.app.start());
  await m.settle();
  act(() => void m.app.navigate({ kind: "settings", category: "agent", ...(o.engineId === undefined ? {} : { engineId: o.engineId }) }));
  await m.settle();
  return { m, own, remote };
}

const agentSection = (container: Element): HTMLElement => one(container, '[data-part="defaults"] [data-settings="agent"]');
const agentPicker = (container: Element): HTMLElement => one(agentSection(container), '[data-setting="agent"] button');

describe("Koe menu pause", () => {
  it("the pure change", () => {
    expect(pauseChange(true)).toEqual({ paused: true });
    expect(pauseChange(false)).toEqual({ paused: false });
  });
});

describe("«Agente de Koe»", () => {
  it("shows Koe's agent among only the agents the engine lists, the unavailable ones not choosable, with their reason", async () => {
    const { m } = await rig((_, r) => void (r.koeAgents = koeAgentOptions({ codex: { state: "signed_out" } })), { engineId: REMOTE });
    const section = agentSection(m.container);
    expect(section.dataset.agent).toBe("claude_code");
    expect(selectValue(agentPicker(m.container))).toBe("claude_code");
    expect(optionTexts(agentPicker(m.container))).toEqual(["Claude Code", `Codex · ${es("agent_state_signed_out")}`]);
    expect(section.querySelector('[data-note="agent-unavailable"]')).toBeNull();
  });

  it("asks first: «Cancelar» sends nothing; confirmed, `koe.update_agent` and Koe's upsert show the new agent", async () => {
    const { m } = await rig(() => {}, { engineId: REMOTE });
    pickOption(agentPicker(m.container), "codex");
    await m.settle();
    expect(one(document.body, ".koe-confirm").textContent).toContain(es("koe_agent_confirm_message", "Codex"));
    await click(m, one(document.body, ".koe-confirm .koe-ui-dialog-cancel"));
    expect(document.body.querySelector(".koe-confirm")).toBeNull();
    expect(m.engines.remote.host.callsOf(M.KoeUpdateAgent)).toHaveLength(0);
    expect(selectValue(agentPicker(m.container))).toBe("claude_code");
    pickOption(agentPicker(m.container), "codex");
    await m.settle();
    await click(m, one(document.body, ".koe-confirm .koe-ui-dialog-primary"));
    expect(m.engines.remote.host.callsOf(M.KoeUpdateAgent).map((call) => call.paramsOf(M.KoeUpdateAgent))).toEqual([{ agent: "codex" }]);
    expect(agentSection(m.container).dataset.agent).toBe("codex");
  });

  it("a refusal keeps the previous agent and shows the engine's reason", async () => {
    const { m, remote } = await rig(() => {}, { engineId: REMOTE });
    remote.failing.set(M.KoeUpdateAgent.name, new FakeRpcError("conflict", "koe_agent_busy"));
    pickOption(agentPicker(m.container), "codex");
    await m.settle();
    await click(m, one(document.body, ".koe-confirm .koe-ui-dialog-primary"));
    expect(agentSection(m.container).dataset.agent).toBe("claude_code");
    expect(textsOf(agentSection(m.container), '[role="alert"]')).toHaveLength(1);
  });

  it("a saved agent no longer available is shown with its state and the line that Koe does not start", async () => {
    const { m } = await rig((_, r) => {
      r.koeAgent = "codex";
      r.koeAgents = koeAgentOptions({ codex: { state: "not_installed" } });
    }, { engineId: REMOTE });
    expect(textsOf(agentSection(m.container), '[data-note="agent-unavailable"]')).toEqual([`${es("agent_state_not_installed")} · ${es("koe_agent_unavailable_note", "Codex")}`]);
  });
});

describe("read only", () => {
  it("on macOS the local socket's `cli` may pause Koe but not change the agent: the agent shown read only with its explanation", async () => {
    const { m } = await rig(() => {}, { os: "macos" });
    expect(agentSection(m.container).dataset.readOnly).toBe("true");
    // Said once.
    expect(textsOf(m.container, '[data-note="read-only"]')).toEqual([es("koe_settings_read_only_reason")]);
    act(() => m.app.navigation.setSettingsEngine(REMOTE));
    await m.settle();
    expect(agentSection(m.container).dataset.readOnly).toBe("false");
    expect(m.container.querySelector('[data-note="read-only"]')).toBeNull();
  });
});
