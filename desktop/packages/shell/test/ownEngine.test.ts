/* The supervisor of the engine of this computer, as the interface sees it: its status and its changes. */
import { describe, expect, it } from "vitest";
import { type OwnEngineStatus, type SupervisorIpc, TauriEngineSupervisor, ownEngineStatus } from "../src/index";

class FakeIpc implements SupervisorIpc {
  readonly commands: string[] = [];
  readonly handlers = new Map<string, (payload: unknown) => void>();
  answers: Record<string, unknown> = {};
  unlistened = 0;

  async invoke(command: string): Promise<unknown> {
    this.commands.push(command);
    const answer = this.answers[command];
    if (answer instanceof Error) throw answer;
    return answer;
  }

  async listen(event: string, handler: (payload: unknown) => void): Promise<() => void> {
    this.handlers.set(event, handler);
    return () => {
      this.unlistened++;
      this.handlers.delete(event);
    };
  }
}

describe("ownEngineStatus", () => {
  it("reads the four states the core tells", () => {
    expect(ownEngineStatus({ state: "starting", socket: "/tmp/e.sock" })).toEqual({ state: "starting", socket: "/tmp/e.sock" });
    expect(ownEngineStatus({ state: "adopted", socket: "/tmp/e.sock" })).toEqual({ state: "adopted", socket: "/tmp/e.sock" });
    expect(ownEngineStatus({ state: "started", pid: 42, socket: "/tmp/e.sock" })).toEqual({ state: "started", pid: 42, socket: "/tmp/e.sock" });
    expect(ownEngineStatus({ state: "started", socket: "/tmp/e.sock" })).toEqual({ state: "started", socket: "/tmp/e.sock" });
    expect(ownEngineStatus({ state: "error", reason: { kind: "binary_missing", message: "the engine's binary is not at /x" }, socket: "/tmp/e.sock" })).toEqual({
      state: "error",
      reason: { kind: "binary_missing", message: "the engine's binary is not at /x" },
      socket: "/tmp/e.sock",
    });
    // A wrong configuration has no socket.
    expect(ownEngineStatus({ state: "error", reason: { kind: "socket_too_long", message: "too long" } })).toEqual({
      state: "error",
      reason: { kind: "socket_too_long", message: "too long" },
    });
  });

  it("what it does not know is an error of kind unknown, never an exception", () => {
    expect(ownEngineStatus({ state: "error", reason: { kind: "from_the_future", message: "new" } })).toEqual({
      state: "error",
      reason: { kind: "unknown", message: "new" },
    });
    for (const odd of [null, "started", { state: "resting" }, { state: "error" }]) {
      const status = ownEngineStatus(odd);
      expect(status.state).toBe("error");
      if (status.state === "error") expect(status.reason.kind).toBe("unknown");
    }
  });
});

describe("TauriEngineSupervisor", () => {
  it("asks the plugin for the status and to ensure the engine", async () => {
    const ipc = new FakeIpc();
    ipc.answers = {
      "plugin:koe-engine-supervisor|status": { state: "starting", socket: "/tmp/e.sock" },
      "plugin:koe-engine-supervisor|ensure": { state: "started", pid: 7, socket: "/tmp/e.sock" },
    };
    const supervisor = new TauriEngineSupervisor(ipc);
    expect(await supervisor.status()).toEqual({ state: "starting", socket: "/tmp/e.sock" });
    expect(await supervisor.ensure()).toEqual({ state: "started", pid: 7, socket: "/tmp/e.sock" });
    expect(ipc.commands).toEqual(["plugin:koe-engine-supervisor|status", "plugin:koe-engine-supervisor|ensure"]);
  });

  it("a core that does not answer is an error status", async () => {
    const ipc = new FakeIpc();
    ipc.answers = { "plugin:koe-engine-supervisor|ensure": new Error("plugin not found") };
    expect(await new TauriEngineSupervisor(ipc).ensure()).toEqual({ state: "error", reason: { kind: "unknown", message: "plugin not found" } });
  });

  it("tells every change of the status until it is stopped", async () => {
    const ipc = new FakeIpc();
    const supervisor = new TauriEngineSupervisor(ipc);
    const seen: OwnEngineStatus[] = [];
    const stop = supervisor.onChange((status) => seen.push(status));
    await Promise.resolve();
    const emit = ipc.handlers.get("koe-engine-supervisor:status");
    if (emit === undefined) throw new Error("not listening");
    emit({ state: "starting", socket: "/tmp/e.sock" });
    emit({ state: "adopted", socket: "/tmp/e.sock" });
    expect(seen).toEqual([
      { state: "starting", socket: "/tmp/e.sock" },
      { state: "adopted", socket: "/tmp/e.sock" },
    ]);

    stop();
    emit({ state: "error", reason: { kind: "exited", message: "gone" } });
    await Promise.resolve();
    await Promise.resolve();
    expect(seen).toHaveLength(2);
    expect(ipc.unlistened).toBe(1);
  });
});
