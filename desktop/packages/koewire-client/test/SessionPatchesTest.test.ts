/* Android's `connection/SessionPatchesTest.kt`: what `SessionDiff` writes, `patched` applies, field by field generically. */
import { KoeWireFixtures } from "@koe/testing";
import type { Session } from "@koecode/koewire";
import { describe, expect, it } from "vitest";
import { SessionDiff, patched } from "../src/index";

const base = KoeWireFixtures.session("s1", { name: "api", projectId: "p1" });
const permission = KoeWireFixtures.permission("Bash", "toolu_1", "ls", true);

function without<K extends keyof Session>(session: Session, key: K): Session {
  const { [key]: _gone, ...rest } = session;
  return rest as Session;
}

/** Pairs of versions of one session: fields that change, appear and go. */
const versions: Session[] = [
  base,
  { ...base, activity: "working", currentTool: "Bash", turnOrigin: "user" },
  { ...base, activity: "waiting_permission", pendingPermission: permission, model: "opus" },
  { ...without(base, "projectId"), status: "stopped", awaitingReplySince: 1_700_000_000_000 },
  { ...base, name: "api-2", activeSubagentIds: ["a1", "a2"], holdingPeerMessage: true, taskArea: "web" },
];

describe("SessionPatchesTest", () => {
  it("aPatchWrittenByTheDiffTakesEveryVersionToTheNext", () => {
    for (const before of versions) {
      for (const after of versions) {
        const diff = new SessionDiff(before, after);
        expect(diff.isEmpty).toBe(before === after);
        const patch = diff.patch(before.id, before.rev + 1);
        expect(patched(before, patch.rev, patch.changes, patch.unset)).toEqual({ ...after, rev: before.rev + 1 });
      }
    }
  });

  it("anUnsetNameThatIsRequiredOrUnknownIsIgnored", () => {
    const withModel: Session = { ...base, model: "opus" };
    const result = patched(withModel, 2, {}, ["name", "a_field_of_a_later_schema", "model"]);
    expect(result).toEqual({ ...base, rev: 2 });
    expect(result.name).toBe("api");
    expect("model" in result).toBe(false);
  });
});
