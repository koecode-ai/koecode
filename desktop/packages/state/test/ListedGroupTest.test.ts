/*
 * What one engine's group shows in the sidebar's general lists (`SessionOrder.listed`), the one source for the rows the
 * sessions feature draws and for the shell's one «Sin sesiones»: in the projects list every project, also without
 * sessions, and the sessions outside any; in «Activas» the projects with a running session and the running loose ones;
 * Koe in none, since its band is apart.
 */
import type { Session } from "@koecode/koewire";
import { KoeWireFixtures } from "@koe/testing";
import { describe, expect, it } from "vitest";
import { EngineState, SessionOrder } from "../src/index";

const P1 = "11111111-1111-4111-8111-111111111111";
const P2 = "22222222-2222-4222-8222-222222222222";
const [S1, S2, S3, KOE] = ["aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "cccccccc-cccc-4ccc-8ccc-cccccccccccc", "dddddddd-dddd-4ddd-8ddd-dddddddddddd"] as const;

const koe = (status: "running" | "stopped"): Session => ({ ...KoeWireFixtures.session(KOE, { name: "Koe", status }), role: "orchestrator", isOrchestrator: true });

function state(sessions: readonly Session[], projects: readonly string[] = []): EngineState {
  return new EngineState("engine-1").withSessionList({ sessions: [...sessions] }, 1).withProjectList({ projects: projects.map((id) => KoeWireFixtures.project(id)) }, 1);
}

const ids = (items: readonly { id: string }[]) => items.map((item) => item.id);
const projectIds = (listed: { projects: readonly { project: { id: string } }[] }) => listed.projects.map((group) => group.project.id);

describe("ListedGroupTest", () => {
  it("the projects list: every project, also without sessions, each with all its sessions, and the loose ones", () => {
    const order = SessionOrder.of(state([KoeWireFixtures.session(S1, { projectId: P1, status: "stopped" }), KoeWireFixtures.session(S2, { status: "stopped" })], [P1, P2]));
    const listed = order.listed("projects");
    expect(projectIds(listed)).toEqual([P1, P2]);
    expect(ids(listed.projects[0]!.sessions)).toEqual([S1]);
    expect(ids(listed.loose)).toEqual([S2]);
    expect(listed.isEmpty).toBe(false);
  });

  it("«Activas»: only the projects with a running session, with all their sessions, and the running loose ones", () => {
    const order = SessionOrder.of(
      state(
        [
          KoeWireFixtures.session(S1, { projectId: P1, status: "stopped", sortOrder: 0 }),
          KoeWireFixtures.session(S2, { projectId: P1, status: "running", sortOrder: 1 }),
          KoeWireFixtures.session(S3, { status: "stopped" }),
        ],
        [P1, P2],
      ),
    );
    const listed = order.listed("active");
    expect(projectIds(listed)).toEqual([P1]);
    expect(ids(listed.projects[0]!.sessions)).toEqual([S1, S2]);
    expect(listed.loose).toEqual([]);
    expect(listed.isEmpty).toBe(false);
  });

  it("a project without sessions is something to list in the projects list, nothing in «Activas»", () => {
    const order = SessionOrder.of(state([], [P1]));
    expect(order.listed("projects").isEmpty).toBe(false);
    expect(order.listed("active").isEmpty).toBe(true);
  });

  it("nothing but stopped sessions: listed in the projects list, nothing in «Activas»", () => {
    const order = SessionOrder.of(state([KoeWireFixtures.session(S1, { status: "stopped" })]));
    expect(order.listed("projects").isEmpty).toBe(false);
    expect(order.listed("active").isEmpty).toBe(true);
  });

  it("Koe is never something to list: its band is apart, running or not", () => {
    for (const status of ["running", "stopped"] as const) {
      const order = SessionOrder.of(state([koe(status)]));
      expect(order.koe?.id).toBe(KOE);
      expect(order.listed("projects")).toEqual({ projects: [], loose: [], isEmpty: true });
      expect(order.listed("active")).toEqual({ projects: [], loose: [], isEmpty: true });
    }
  });
});
