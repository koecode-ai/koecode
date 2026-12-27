/*
 * The person's order over an engine's lists: the projects by `sort_order`, a dragged order
 * in flight, each project's saved sessions' order with its main session first, new sessions next and deleted ones
 * skipped, and where a drop lands.
 */
import { KoeWireFixtures } from "@koe/testing";
import { describe, expect, it } from "vitest";
import { EngineState, SessionOrder, inManualOrder, movedOnto, projectsInOrder } from "../src/index";

const P1 = "11111111-1111-4111-8111-111111111111";
const P2 = "22222222-2222-4222-8222-222222222222";
const P3 = "33333333-3333-4333-8333-333333333333";
const [S1, S2, S3, S4] = ["aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "cccccccc-cccc-4ccc-8ccc-cccccccccccc", "dddddddd-dddd-4ddd-8ddd-dddddddddddd"] as const;

/** Projects listed P1, P2, P3 whose `sort_order` says P3, P1, P2; P1 has S1 (main) to S4. */
function state(): EngineState {
  return new EngineState("engine-1")
    .withSessionList({
      sessions: [S1, S2, S3, S4].map((id, index) => KoeWireFixtures.session(id, { name: id, projectId: P1, sortOrder: index })),
    }, 1)
    .withProjectList({
      projects: [
        { ...KoeWireFixtures.project(P1), sortOrder: 2, mainSessionId: S1 },
        { ...KoeWireFixtures.project(P2), sortOrder: 3 },
        { ...KoeWireFixtures.project(P3), sortOrder: 1 },
      ],
    }, 1);
}

const ids = (items: readonly { id: string }[]) => items.map((item) => item.id);

describe("ManualOrderTest", () => {
  it("projects follow sort_order; a dragged order applies only while it names exactly the engine's projects", () => {
    expect(ids(projectsInOrder(state()))).toEqual([P3, P1, P2]);
    expect(ids(projectsInOrder(state(), { projects: [P2, P3, P1] }))).toEqual([P2, P3, P1]);
    // Another client created or deleted a project meanwhile: the engine's order.
    expect(ids(projectsInOrder(state(), { projects: [P2, P1] }))).toEqual([P3, P1, P2]);
    expect(ids(projectsInOrder(state(), { projects: [P2, P3, P1, "other"] }))).toEqual([P3, P1, P2]);
  });

  it("a project's sessions: main first, new sessions, then the saved order; deleted ids skipped", () => {
    const order = SessionOrder.of(state(), { sessions: (projectId) => (projectId === P1 ? [S4, "gone", S2] : undefined) });
    expect(ids(order.project(P1))).toEqual([S1, S3, S4, S2]);
    expect(ids(SessionOrder.of(state()).project(P1))).toEqual([S1, S2, S3, S4]);
  });

  it("inManualOrder puts the unknown ones first, in their order", () => {
    expect(inManualOrder(["a", "b", "c", "d"], ["c", "a"], (id) => id)).toEqual(["b", "d", "c", "a"]);
    expect(inManualOrder(["a", "b"], undefined, (id) => id)).toEqual(["a", "b"]);
  });

  it("a drop takes the target's place, from above or from below", () => {
    expect(movedOnto(["a", "b", "c"], "c", "a")).toEqual(["c", "a", "b"]);
    expect(movedOnto(["a", "b", "c"], "a", "c")).toEqual(["b", "c", "a"]);
    expect(movedOnto(["a", "b", "c"], "a", "b")).toEqual(["b", "a", "c"]);
    expect(movedOnto(["a", "b", "c"], "b", "b")).toEqual(["a", "b", "c"]);
    expect(movedOnto(["a", "b", "c"], "x", "b")).toEqual(["a", "b", "c"]);
  });
});
