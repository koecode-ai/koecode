/*
 * The engines that count, as the iPhone's `HostConnections.listedEngineIds` (apple/macOSTests/
 * HostConnectionsRoutingTests.swift): the connected ones and those whose sessions or projects are still listed, in
 * the registry's order; one that never connected and lists nothing does not count.
 */
import type { HostState } from "@koe/koewire-client";
import { KoeWireFixtures } from "@koe/testing";
import { describe, expect, it } from "vitest";
import { ClientState, EngineState, type EngineStatus, EngineView } from "../src/index";

const HOST: HostState = { kind: "connecting" };

function view(id: string, status: EngineStatus, o: { sessions?: number; projects?: number } = {}): EngineView {
  const sessions = Array.from({ length: o.sessions ?? 0 }, (_, i) => KoeWireFixtures.session(`${id}-s${i}`));
  const projects = Array.from({ length: o.projects ?? 0 }, (_, i) => KoeWireFixtures.project(`${id}-p${i}`));
  const state = new EngineState(id, {
    sessions: new Map(sessions.map((s) => [s.id, s])),
    projects: new Map(projects.map((p) => [p.id, p])),
  });
  return new EngineView(id, id, "remote", status, HOST, state);
}

const ids = (state: ClientState): string[] => state.listedEngines.map((engine) => engine.engineId);

describe("ClientState.listedEngines", () => {
  it("counts the connected engines, in the registry's order", () => {
    const state = new ClientState([view("b", "connected"), view("a", "connected")]);
    expect(ids(state)).toEqual(["b", "a"]);
    expect(state.listsSeveralEngines).toBe(true);
  });

  it("does not count an engine that never connected and lists nothing", () => {
    const state = new ClientState([view("own", "connected"), view("far", "connecting")]);
    expect(ids(state)).toEqual(["own"]);
    expect(state.listsSeveralEngines).toBe(false);
  });

  it("counts an engine gone offline while it still lists sessions or projects", () => {
    expect(ids(new ClientState([view("own", "connected"), view("far", "unreachable", { sessions: 1 })]))).toEqual(["own", "far"]);
    expect(ids(new ClientState([view("own", "connected"), view("far", "reconnecting", { projects: 1 })]))).toEqual(["own", "far"]);
    expect(ids(new ClientState([view("own", "connected"), view("far", "unreachable")]))).toEqual(["own"]);
  });

  it("counts none while nothing is connected nor listed", () => {
    const state = new ClientState([view("own", "connecting"), view("far", "disconnected")]);
    expect(ids(state)).toEqual([]);
    expect(state.listsSeveralEngines).toBe(false);
  });
});
