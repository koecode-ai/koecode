/*
 * The agent's plan, fixed at the chat's foot while its turn works: the counterpart of the Apple apps'
 * apple/Shared/Views/Chat/ThreadPlanBarView.swift. It sits under the chat's list,
 * so between the chat and the project bar, above the session's chat bar; being the chat's own, it shows only with the
 * chat on screen, never over the agent's terminal. One line with ListChecks, «Plan», the app's progress track, «N de M»,
 * the step in course cut at its end and a chevron; a click unfolds every step above it: done with a
 * green check, in course with the app's spinner, pending with an empty circle, and «Prioridad alta» in orange. What it
 * says, and whether it shows, are `threadPlanBar`'s (threadRows.ts): a new revision changes it in place, and it goes
 * when the turn ends.
 */
import { Icon, Progress, Spinner } from "@koe/shell";
import type { ChatEntry } from "@koe/state";
import { useTexts } from "@koe/texts";
import { useId, useState } from "react";
import { CHAT_ICON_SIZE } from "./ChatEntries";
import { ThreadFormat, type ThreadPlanBar, type ThreadPlanEntry, threadPlanBar } from "./threadRows";

/** The bar of `entries`' last turn while it works (`working`, as for `threadBlocks`); nothing otherwise. */
export function ThreadPlanBarView({ entries, working }: { entries: readonly ChatEntry[]; working: boolean }) {
  const { t } = useTexts();
  const bar = threadPlanBar(t, entries, working);
  // Its own component, so the bar folds again when it goes and comes back with another turn's plan.
  return bar === null ? null : <PlanBarStrip bar={bar} />;
}

function PlanBarStrip({ bar }: { bar: ThreadPlanBar }) {
  const { t } = useTexts();
  const [open, setOpen] = useState(false);
  const listId = useId();
  return (
    <div className="koe-thread-plan-bar" data-plan={bar.id} data-open={open}>
      {open && (
        <ol id={listId} className="koe-thread-plan-list" aria-label={bar.title}>
          {bar.entries.map((entry, index) => (
            <PlanEntryRow key={index} entry={entry} />
          ))}
        </ol>
      )}
      <button
        type="button"
        className="koe-thread-plan-line"
        aria-expanded={open}
        aria-controls={listId}
        title={ThreadFormat.disclosureLabel(t, open)}
        onClick={() => setOpen(!open)}
      >
        <Icon name="checklist" size={CHAT_ICON_SIZE} className="koe-thread-plan-icon" />
        <span className="koe-thread-plan-title">{bar.title}</span>
        <Progress value={bar.done} total={bar.total} className="koe-thread-plan-progress" aria-hidden="true" />
        <span className="koe-thread-plan-count" data-field="progress">
          {bar.progress}
        </span>
        <span className="koe-thread-plan-current" data-field="current">
          {bar.current ?? ""}
        </span>
        <Icon name="chevron.up" size={CHAT_ICON_SIZE} className="koe-thread-plan-chevron" />
      </button>
    </div>
  );
}

const MARKS = { done: "circle.badge.checkmark", pending: "circle" } as const;

/** One step: its mark named by its state, its text, and «Prioridad alta» when the agent says so. */
function PlanEntryRow({ entry }: { entry: ThreadPlanEntry }) {
  return (
    <li className="koe-thread-plan-entry" data-state={entry.state}>
      <span className="koe-thread-plan-mark" role="img" aria-label={entry.stateLabel}>
        {entry.state === "inProgress" ? <Spinner /> : <Icon name={MARKS[entry.state]} size={CHAT_ICON_SIZE} />}
      </span>
      <span className="koe-thread-plan-text">{entry.content}</span>
      {entry.priority !== null && <span className="koe-thread-plan-priority">{entry.priority}</span>}
    </li>
  );
}
