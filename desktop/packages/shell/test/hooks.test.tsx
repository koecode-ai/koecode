/* The hooks a feature's components use: the state of an engine, `canCall` and the held lists. */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type HeldListKind, type SessionRef, sessionRef } from "@koe/state";
import { RpcMethods, type TaskListParams, type TaskListResult } from "@koecode/koewire";
import { cleanup, fireEvent } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { type TextKey, useCanCall, useEngine, useHeldList } from "../src/index";
import { REMOTE, SHARED, feature, mount, one, twoEngines } from "./support";

afterEach(cleanup);

/** A project's tasks as a test's own kind of list (the real one is `@koe/organization`'s). */
const TASKS: HeldListKind<string, TaskListParams, TaskListResult, { count: number }> = {
  id: "test.tasks",
  method: RpcMethods.TaskList,
  keyOf: (projectId) => projectId,
  params: (projectId) => ({ scope: "project", scopeId: projectId }),
  fromResult: (result) => ({ count: result.tasks.length }),
};

function Tasks({ sessionRef: ref }: { sessionRef: SessionRef }) {
  const list = useHeldList(ref.engineId, TASKS, "p-1");
  const canCall = useCanCall();
  const engine = useEngine(ref.engineId);
  return (
    <p data-tasks="">
      {JSON.stringify({ engine: engine?.engineId, list: list ?? null, stop: canCall(ref.engineId, "engine.shutdown") })}
    </p>
  );
}

describe("the hooks", () => {
  it("useHeldList loads a feature's list on the session's engine while its screen is shown, and releases it after", async () => {
    const tasks = feature("test-tasks", { heldLists: [TASKS], tabs: [{ id: "tasks", icon: "checklist", title: "test_files" as TextKey, projectTab: false, render: ({ ref }) => <Tasks sessionRef={ref} /> }] });
    const m = await mount({ features: [tasks], engines: await twoEngines() });
    expect(m.app.composition.heldLists.get("test.tasks")).toBe(TASKS);
    const own = sessionRef(OWN_ENGINE_ID, SHARED);
    fireEvent.click(one(m.container, `.koe-session-row[data-ref="own/${SHARED}"]`));
    fireEvent.click(one(m.container, '[role="tab"][data-tab="tasks"]'));
    await m.settle();

    expect(JSON.parse(one(m.container, "[data-tasks]").textContent ?? "")).toEqual({ engine: OWN_ENGINE_ID, list: { count: 0 }, stop: true });
    expect(m.engines.own.host.callsOf(RpcMethods.TaskList)).toHaveLength(1);
    expect(m.engines.remote.host.callsOf(RpcMethods.TaskList)).toHaveLength(0);
    expect(m.engines.client.state.value.held(OWN_ENGINE_ID, TASKS, "p-1")).toEqual({ count: 0 });

    // The same screen on the other engine asks that engine, and canCall answers for it.
    fireEvent.click(one(m.container, `.koe-session-row[data-ref="${REMOTE}/${SHARED}"]`));
    fireEvent.click(one(m.container, '[role="tab"][data-tab="tasks"]'));
    await m.settle();
    expect(JSON.parse(one(m.container, "[data-tasks]").textContent ?? "")).toMatchObject({ engine: REMOTE, stop: false });
    expect(m.engines.remote.host.callsOf(RpcMethods.TaskList)).toHaveLength(1);
    // The first engine's list was released when its screen went.
    expect(m.engines.client.state.value.held(OWN_ENGINE_ID, TASKS, "p-1")).toBeUndefined();
    expect(own.engineId).toBe(OWN_ENGINE_ID);
  });
});
