/* A session's ref, and the ref as a key (`refKey`). */
import { describe, expect, it } from "vitest";
import { parseRefKey, refKey, sameRef, sessionRef } from "../src/index";

describe("SessionRefTest", () => {
  it("sameSessionIdOnTwoEnginesAreDifferentSessions", () => {
    expect(sessionRef("engine-a", "s1")).not.toEqual(sessionRef("engine-b", "s1"));
    expect(sessionRef("engine-a", "s1")).toEqual(sessionRef("engine-a", "s1"));
    expect(sameRef(sessionRef("engine-a", "s1"), sessionRef("engine-b", "s1"))).toBe(false);
    expect(sameRef(sessionRef("engine-a", "s1"), sessionRef("engine-a", "s1"))).toBe(true);
    expect(refKey(sessionRef("engine-a", "s1"))).not.toBe(refKey(sessionRef("engine-b", "s1")));
  });

  it("aRefKeyNamesTheEngineAndTheSessionAndReadsBack", () => {
    const ref = sessionRef("own", "6f9619ff-8b86-d011-b42d-00c04fc964ff");
    expect(refKey(ref)).toBe("own/6f9619ff-8b86-d011-b42d-00c04fc964ff");
    expect(parseRefKey(refKey(ref))).toEqual(ref);
    expect(parseRefKey("no-session")).toBeNull();
    expect(parseRefKey("engine/")).toBeNull();
  });
});
