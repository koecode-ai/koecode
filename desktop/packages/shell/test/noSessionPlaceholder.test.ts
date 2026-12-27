import type { ClientState } from "@koe/state";
import { KoeWireFixtures } from "@koe/testing";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { noSessionPlaceholder } from "../src/index";

type Status = "connecting" | "connected" | "reconnecting" | "unreachable" | "disconnected";

/** An engine as the resolver reads it: its status, whether its first list came, and its sessions. */
function engine(status: Status, sessions: readonly Session[] | null) {
  return { status, state: { sessionsLoaded: sessions !== null, sessions: new Map((sessions ?? []).map((s) => [s.id, s])) } };
}
const state = (...engines: ReturnType<typeof engine>[]) => ({ engines }) as unknown as ClientState;
const work = KoeWireFixtures.session("11111111-1111-4111-8111-111111111111", { name: "work" });
const koe: Session = { ...KoeWireFixtures.session("22222222-2222-4222-8222-222222222222", { name: "Koe" }), role: "orchestrator" };

describe("noSessionPlaceholder (the Mac's NoSessionPlaceholder)", () => {
  it("says nothing while the engine connects for its first list: never the empty home then", () => {
    expect(noSessionPlaceholder(state())).toBe("loading");
    expect(noSessionPlaceholder(state(engine("connecting", null)))).toBe("loading");
    expect(noSessionPlaceholder(state(engine("connected", []), engine("connecting", null)))).toBe("loading");
  });

  it("the empty home once the engines said there is no session (Koe's own does not count); an unreachable one does not hold it", () => {
    expect(noSessionPlaceholder(state(engine("connected", [])))).toBe("home");
    expect(noSessionPlaceholder(state(engine("connected", [koe])))).toBe("home");
    expect(noSessionPlaceholder(state(engine("connected", []), engine("unreachable", null)))).toBe("home");
  });

  it("«choose a session» when any engine has one, even while another connects", () => {
    expect(noSessionPlaceholder(state(engine("connected", [work])))).toBe("pick_session");
    expect(noSessionPlaceholder(state(engine("reconnecting", [work]), engine("connecting", null)))).toBe("pick_session");
  });
});
