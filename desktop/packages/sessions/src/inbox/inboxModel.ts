/*
 * What «Lo que te espera» needs beyond the engines' lists (`@koe/state`'s `waitingItems`): Koe's escalation an item
 * names, from one state per engine (`koe/koeState.ts`), to answer it; how it is answered; ages and dates. Pure: the
 * view (`Waiting.tsx`) paints it and sends the answers.
 */
import type { EngineId } from "@koe/koewire-client";
import { type ClientState, type EngineView, type SessionRef, sessionRef } from "@koe/state";
import type { Decision } from "@koecode/koewire";
import { koeState } from "../koe/koeState";

/** An open item of Koe's inbox, with the engine it is on. */
export interface InboxDecision {
  readonly engineId: EngineId;
  readonly decision: Decision;
  /** The plan the escalation is about (`Decision.cause.plan_id`), with its project: «Ver plan». */
  readonly plan: { readonly planId: string; readonly projectId: string } | undefined;
  /** Where it comes from, in words: «project · session», the session, the project, or nothing (the Mac's). */
  readonly origin: string | undefined;
  /** The session it comes from, when this engine has it: «Ir a la sesión». */
  readonly session: SessionRef | undefined;
}

/**
 * The names of where something happened, in order and each once: a name equal to an earlier one but for case (the
 * Mac's `caseInsensitiveCompare`) is said once. The inbox's origin and the log's place both use it.
 */
export function placeNames(names: readonly (string | undefined)[], language: string): string[] {
  const places: string[] = [];
  for (const name of names) {
    if (name !== undefined && !places.some((place) => place.localeCompare(name, language, { sensitivity: "accent" }) === 0)) places.push(name);
  }
  return places;
}

/** The Mac's origin of an item: «project · session» (one when both are the same), the session, the project, or nothing. */
export function decisionOrigin(project: string | undefined, session: string | undefined, language: string): string | undefined {
  const places = placeNames([project, session], language);
  return places.length === 0 ? undefined : places.join(" · ");
}

function decisionItem(engine: EngineView, decision: Decision, language: string): InboxDecision {
  const state = engine.state;
  const project = decision.projectId === undefined ? undefined : state.projects.get(decision.projectId);
  const session = decision.sessionId === undefined ? undefined : state.sessions.get(decision.sessionId);
  const planId = decision.cause?.planId;
  const plan = planId === undefined || decision.projectId === undefined ? undefined : { planId, projectId: decision.projectId };
  return {
    engineId: engine.engineId,
    decision,
    plan,
    origin: decisionOrigin(project?.name, session?.name, language),
    session: session === undefined ? undefined : sessionRef(engine.engineId, session.id),
  };
}

/**
 * Escalation `decisionId` of engine `engineId`, while it is open there (Koe's inbox of that engine); undefined once
 * the engine closed it, or when the app does not hold it.
 */
export function escalationOf(state: ClientState, engineId: EngineId, decisionId: string, language: string): InboxDecision | undefined {
  const engine = state.engine(engineId);
  const koe = koeState(state, engineId);
  if (engine === undefined || koe === undefined) return undefined;
  const decision = koe.decisions.find((each) => each.id === decisionId);
  return decision === undefined ? undefined : decisionItem(engine, decision, language);
}

/**
 * How an escalation is answered: with one of its options or in words, or marked
 * done (an action); `none` for one this app cannot answer.
 */
export type InboxAnswer = "done" | "choose" | "none";

/**
 * How `item` is answered: as the engine says (`Decision.answer_kind`), or, when it does not say it or says a
 * kind this app does not know, by the same rule worked out here, so an item can always be answered.
 */
export function inboxAnswer(item: InboxDecision): InboxAnswer {
  const told = item.decision.answerKind;
  if (told !== undefined) {
    switch (told) {
      case "choose":
        return "choose";
      case "done":
        return "done";
    }
  }
  switch (item.decision.kind) {
    case "decision":
      return "choose";
    case "action":
      return "done";
    default:
      return "none";
  }
}

/** How long ago `at` was, in the app's language («hace 5 minutos», «ahora»), as the Mac's relative date. */
export function relativeAge(at: number, now: number, language: string): string {
  const format = new Intl.RelativeTimeFormat(language, { numeric: "auto" });
  const seconds = Math.round((at - now) / 1000);
  const abs = Math.abs(seconds);
  if (abs < 60) return format.format(0, "second");
  if (abs < 3600) return format.format(Math.round(seconds / 60), "minute");
  if (abs < 86_400) return format.format(Math.round(seconds / 3600), "hour");
  if (abs < 7 * 86_400) return format.format(Math.round(seconds / 86_400), "day");
  if (abs < 30 * 86_400) return format.format(Math.round(seconds / (7 * 86_400)), "week");
  if (abs < 365 * 86_400) return format.format(Math.round(seconds / (30 * 86_400)), "month");
  return format.format(Math.round(seconds / (365 * 86_400)), "year");
}

/** A date and time in the app's language, as the Mac says one («17 nov 2026, 10:30»). */
export function dateTime(at: number, language: string): string {
  return new Intl.DateTimeFormat(language, { dateStyle: "medium", timeStyle: "short" }).format(new Date(at));
}
