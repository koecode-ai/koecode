/*
 * A step read in full (`plan.step`), as its detail shows it (the Mac's `PlanStepReading`). What was read is of the step
 * as the plan listed it then: once the plan lists it differently it is out of date, nothing of it is shown, and the
 * step is read again.
 */
import { type ActionProblem, actionProblem } from "@koe/state";
import { useAppContext } from "@koe/shell";
import type { PlanContract, PlanStep, PlanStepVerdict } from "@koecode/koewire";
import { RpcMethods } from "@koecode/koewire";
import { useCallback, useEffect, useState } from "react";
import { wireKey } from "./PlanStepAnswers";
import { contractHolder, correctionOf } from "./PlanStepDetail";
import { type StepTree, reviewOutcome } from "./PlanSteps";

/** What the detail has of the step. `contract`: the one it writes, judges or has. `nextVerdict`: that of the review that followed it. */
export type StepReading =
  | { readonly kind: "reading" }
  | { readonly kind: "read"; readonly step: PlanStep; readonly contract?: PlanContract; readonly nextVerdict?: PlanStepVerdict }
  | { readonly kind: "failed"; readonly problem: ActionProblem };

const READING: StepReading = { kind: "reading" };

/**
 * Reads the step `stepId` of `tree` and the others it tells something of, while the engine is `connected`, and again
 * when any of them changes. The function reads it again after a reading that failed.
 */
export function useStepReading(engineId: string, planId: string, stepId: string, tree: StepTree, connected: boolean): readonly [StepReading, () => void] {
  const { dispatcher } = useAppContext();
  const step = tree.node(stepId)?.step;
  const holder = step === undefined ? undefined : contractHolder(tree, step);
  const next = step === undefined ? undefined : correctionOf(tree, step)?.review;
  // Its verdict is there once it is judged.
  const judged = next !== undefined && reviewOutcome(next) !== undefined ? next : undefined;
  const key = step === undefined ? undefined : wireKey([step, holder, judged]);
  const holderId = holder?.id;
  const nextId = judged?.id;
  const [held, setHeld] = useState<{ readonly key: string; readonly reading: StepReading } | null>(null);
  const [attempt, setAttempt] = useState(0);
  const isRead = held !== null && held.key === key && held.reading.kind === "read";

  useEffect(() => {
    if (key === undefined || !connected || isRead) return undefined;
    let current = true;
    const read = async (): Promise<StepReading> => {
      const ask = (id: string) => dispatcher.request(engineId, RpcMethods.PlanStep, { planId, stepId: id });
      const steps = new Map<string, PlanStep>();
      for (const id of new Set([stepId, holderId, nextId])) {
        if (id === undefined) continue;
        const result = await ask(id);
        if (result.kind !== "done") return { kind: "failed", problem: actionProblem(result)! };
        steps.set(id, result.value.step);
      }
      const contract = holderId === undefined ? undefined : steps.get(holderId)?.contract;
      const nextVerdict = nextId === undefined ? undefined : steps.get(nextId)?.verdict;
      return { kind: "read", step: steps.get(stepId)!, ...(contract === undefined ? {} : { contract }), ...(nextVerdict === undefined ? {} : { nextVerdict }) };
    };
    void read().then((reading) => {
      if (current) setHeld({ key, reading });
    });
    return () => {
      current = false;
    };
    // `isRead` only keeps a step already read from being read again when the engine comes back.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [dispatcher, engineId, planId, stepId, key, holderId, nextId, connected, attempt]);

  const retry = useCallback(() => {
    setHeld(null);
    setAttempt((current) => current + 1);
  }, []);
  return [held !== null && held.key === key ? held.reading : READING, retry];
}
