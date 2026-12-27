/*
 * The engines that forgot this computer are shown as the paired ones
 * are, every one with Pro and none without it; they stay kept, to pair again once the account has Pro.
 */
import { ConnectionError, EngineRegistry, InMemoryEngineStore } from "@koe/koewire-client";
import { describe, expect, it } from "vitest";
import { ForgottenEngines } from "../src/index";

const OLD = { id: "engine-old", name: "old-laptop", hosts: ["192.0.2.40"], port: 8765, spkiPin: "ef".repeat(32), addedAt: 1 };

describe("the engines that forgot this computer", () => {
  it("are shown with Pro and hidden without it, and stay kept", async () => {
    const registry = await EngineRegistry.load(new InMemoryEngineStore([OLD]));
    registry.allowSeveral(true);
    const forgotten = new ForgottenEngines(registry);
    registry.remove(OLD.id, ConnectionError.unpaired("revoked"));
    expect(forgotten.shown.value.map((e) => e.id)).toEqual([OLD.id]);
    registry.allowSeveral(false);
    expect(forgotten.shown.value).toEqual([]);
    expect(forgotten.engines.value.map((e) => e.id), "kept").toEqual([OLD.id]);
    registry.allowSeveral(true);
    expect(forgotten.shown.value.map((e) => e.id)).toEqual([OLD.id]);
    forgotten.dispose();
  });
});
