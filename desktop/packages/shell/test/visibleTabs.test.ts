/*
 * The rail's tabs for a session (the Mac's `hiddenTabs`, apple/macOS/Views/ContentViewPieces.swift): the
 * project's views and tasks only on a session with a project; the rest as each tab's own `available` says.
 */
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import type { SessionRef } from "@koe/state";
import { KoeWireFixtures } from "@koe/testing";
import { describe, expect, it } from "vitest";
import { type AppContext, type Feature, SESSION_TABS, type SessionTabId, type TextKey, composeApp, coreFeature, visibleTabs } from "../src/index";
import { feature } from "./support";

const PROJECT = "11111111-1111-4111-8111-111111111111";
const ref: SessionRef = { engineId: OWN_ENGINE_ID, sessionId: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" };

/** Every tab, the project's views marked so; `git` and `knowledge` only where `shown` names them. */
function everyTab(shown: ReadonlySet<SessionTabId>): Feature {
  const own = new Set<SessionTabId>(["git", "knowledge", "web"]);
  return feature("tabs", {
    tabs: SESSION_TABS.map((id) => ({
      id,
      icon: "folder",
      title: `test_${id}` as TextKey,
      projectTab: ["plan", "sessions", "context", "mcp"].includes(id),
      ...(own.has(id) ? { available: () => shown.has(id) } : {}),
      render: () => null,
    })),
  });
}

function ids(shown: ReadonlySet<SessionTabId>, projectId: string | undefined): SessionTabId[] {
  const composition = composeApp([coreFeature, everyTab(shown)]);
  const session = KoeWireFixtures.session(ref.sessionId, projectId === undefined ? { name: "s" } : { name: "s", projectId });
  return visibleTabs(composition, ref, session, () => true, {} as AppContext).map((tab) => tab.id);
}

describe("visibleTabs", () => {
  it("Koe's session without a repository: agent, files, terminal and knowledge, neither git nor tasks", () => {
    expect(ids(new Set(["knowledge"]), undefined)).toEqual(["agent", "files", "shell", "knowledge"]);
  });

  it("a session without a project hides tasks and the project's views, but keeps git on a repository", () => {
    expect(ids(new Set(["git"]), undefined)).toEqual(["agent", "files", "shell", "git"]);
  });

  it("a session of a project shows tasks and the project's views; web only with its page", () => {
    expect(ids(new Set(["git"]), PROJECT)).toEqual(["agent", "files", "tasks", "shell", "git", "plan", "sessions", "context", "mcp"]);
    expect(ids(new Set(["git", "web"]), PROJECT)).toEqual(["agent", "files", "tasks", "shell", "git", "web", "plan", "sessions", "context", "mcp"]);
  });
});
