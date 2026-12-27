/*
 * The Tasks tab's badge on the session's rail, as the Mac's (apple/macOS/Views/ContentViewPieces.swift):
 * the pending tasks the tab would show (its area filter), red with any of high priority, orange when the highest is
 * medium, green otherwise.
 */
import type { TabBadge, TabContribution } from "@koe/shell";
import type { ClientState, SessionRef } from "@koe/state";
import type { Task } from "@koecode/koewire";
import { HeldListLoader } from "../common/HeldListLoader";
import { AreaFilter } from "./AreaFilter";
import { TaskBoard, TaskColumn } from "./TaskBoard";
import { taskLists } from "./TaskList";

/** Red, orange or green by the highest priority among `pending` (the Mac's `tasksBadgeColor`). */
export function tasksBadgeTint(pending: readonly Task[]): "red" | "orange" | "green" {
  if (pending.some((task) => task.priority === "high")) return "red";
  if (pending.some((task) => task.priority === "medium")) return "orange";
  return "green";
}

/** The pending tasks of `tasks` that `filter` shows, counted and coloured. A count of 0 shows no badge. */
export function tasksBadgeOf(tasks: readonly Task[], filter: AreaFilter): TabBadge {
  const pending = tasks.filter((task) => TaskColumn.of(task.status) === "pending" && AreaFilter.shows(filter, task.area));
  return { count: pending.length, tint: tasksBadgeTint(pending) };
}

/**
 * The badge of `ref`'s Tasks tab in `state`: its project's list, filtered by the session's area as the tab opens.
 * Nothing on a session without a project (the tab is hidden there) or before the list is loaded.
 */
export function sessionTasksBadge(state: ClientState, ref: SessionRef): TabBadge | undefined {
  const session = state.session(ref);
  if (session === undefined || session.projectId === undefined || session.projectId === "") return undefined;
  const scope = TaskBoard.scopeOf(ref, session.projectId, true);
  const list = scope === null ? undefined : state.held(ref.engineId, taskLists, scope);
  if (list === undefined) return undefined;
  return tasksBadgeOf(list.tasks, TaskBoard.initialFilter(session.taskArea));
}

/** Loads the project's task list of the session on screen, so its badge shows with the tab closed. */
export const followTasksBadge: NonNullable<TabContribution["follow"]> = ({ ref, app }) => {
  const loader = new HeldListLoader(app.client, app.dispatcher, ref.engineId, taskLists);
  loader.follow((state) => {
    const projectId = state.session(ref)?.projectId;
    return projectId === undefined || projectId === "" ? null : TaskBoard.scopeOf(ref, projectId, true);
  });
  return () => loader.dispose();
};
