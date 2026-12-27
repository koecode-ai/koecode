// Every row of assets/pro/proof-cases.json, in place.
import { describe, expect, it } from "vitest";
import { type ProFeature, type ProofVerdict, SKEW_SECONDS, checkProof, proState } from "../src/ProProof";
import { proofCases } from "./assets";

interface ProofCase {
  name: string;
  envelope: string;
  installation: string;
  keys: string[];
  allow_test_key: boolean;
  now: number;
  feature: ProFeature;
  verdict: string;
  reason: string | null;
}

interface StateCase {
  name: string;
  signed_in: boolean;
  proof: ProofVerdict | "none";
  reached: boolean;
  server_time: number | null;
  now: number;
  state: string;
}

interface Table {
  skew_seconds: number;
  features: string[];
  proofs: ProofCase[];
  states: StateCase[];
  verdicts: string[];
  reasons: string[];
  state_names: string[];
}

const table = proofCases<Table>();

describe("the proof rule", () => {
  it("uses the table's skew and features", () => {
    expect(SKEW_SECONDS).toBe(table.skew_seconds);
    expect([...table.features].sort()).toEqual(["multi_engine", "push"]);
  });

  it.each(table.proofs.map((row) => [row.name, row] as const))("%s", (_name, row) => {
    expect(checkProof(row.envelope, row.installation, row.keys, row.allow_test_key, row.now, row.feature)).toEqual({ verdict: row.verdict, reason: row.reason });
  });

  it("covers every verdict and reason of the table", () => {
    expect(new Set(table.proofs.map((row) => row.verdict))).toEqual(new Set(table.verdicts));
    expect(new Set(table.proofs.flatMap((row) => (row.reason === null ? [] : [row.reason])))).toEqual(new Set(table.reasons));
  });
});

describe("the five states", () => {
  it.each(table.states.map((row) => [row.name, row] as const))("%s", (_name, row) => {
    expect(proState({ signedIn: row.signed_in, proof: row.proof, reached: row.reached, serverTime: row.server_time, now: row.now })).toBe(row.state);
  });

  it("covers every state of the table", () => {
    expect(new Set(table.states.map((row) => row.state))).toEqual(new Set(table.state_names));
  });
});
