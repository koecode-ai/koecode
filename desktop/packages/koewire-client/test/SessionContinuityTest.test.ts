/*
 * Android's `connection/SessionContinuityTest.kt`. There four threads read the same frames at once; here
 * the readers are four connections whose turns interleave (JavaScript runs one at a time), which is how
 * two overlapping connections to one engine reach the same continuity.
 */
import { describe, expect, it } from "vitest";
import { SessionContinuity, isUnset } from "../src/index";

const SEQS = 20_000;

describe("SessionContinuityTest", () => {
  it("eachSeqIsAdmittedOnceAcrossOverlappingConnections", async () => {
    const continuity = new SessionContinuity();
    let admitted = 0;
    const readers = Array.from({ length: 4 }, async () => {
      for (let seq = 1; seq <= SEQS; seq++) {
        if (continuity.admit(seq)) admitted++;
        if (seq % 7 === 0) await Promise.resolve();
      }
    });
    await Promise.all(readers);
    expect(admitted).toBe(SEQS);
    expect(continuity.lastSeq).toBe(SEQS);
  });

  it("the position starts unset, only moves forward, and a reset places it with its run", () => {
    const continuity = new SessionContinuity();
    expect(isUnset(continuity.position)).toBe(true);
    continuity.resetSeq(40, "run-1");
    continuity.recordSeq(42);
    continuity.recordSeq(41);
    expect(continuity.position).toEqual({ seq: 42, bootId: "run-1" });
    continuity.resetSeq(7); // a gap of the same run
    expect(continuity.position).toEqual({ seq: 7, bootId: "run-1" });
    continuity.resetSeq(3, null); // an engine that sends no boot_id
    expect(continuity.position).toEqual({ seq: 3, bootId: undefined });
    expect(isUnset(continuity.position)).toBe(false);
  });
});
