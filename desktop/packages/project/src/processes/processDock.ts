/*
 * The state the project bar's chips and the processes dock share: whether the dock is open,
 * which process it shows, the editor, the delete question and the failed action of each (engine, project), and the
 * dock's height. The chips live in the slot `session.projectBar` and the dock in `session.dock`, so neither can own
 * it; it is kept per app, for as long as the app runs (the Mac keeps the height in its preferences, the desktop has no
 * saved layout).
 */
import { type App, useApp } from "@koe/shell";
import type { ProjectProcess } from "@koecode/koewire";
import { useCallback, useSyncExternalStore } from "react";
import type { ProcessDraft } from "./ProcessDraft";

/** The dock's heights in px: it opens at 220 (apple/macOS/ContentView.swift) and its top edge moves it between 120 and 700 (apple/Shared/Processes/ProjectProcessesPanel.swift). */
export const DOCK_HEIGHT = { initial: 220, min: 120, max: 700 } as const;

/**
 * The height for a dock that was `start` px high when its top edge moved by `delta` px (positive is up), kept between
 * the Mac's limits and, when known, `room`: the most the window has for it while the content keeps its minimum.
 */
export function dockHeight(start: number, delta: number, room?: number): number {
  const max = room === undefined ? DOCK_HEIGHT.max : Math.max(DOCK_HEIGHT.min, Math.min(DOCK_HEIGHT.max, room));
  return Math.round(Math.min(max, Math.max(DOCK_HEIGHT.min, start + delta)));
}

/** What the chips and the dock of one project share. */
export interface ProjectDock {
  readonly open: boolean;
  /** The process the user chose; the dock falls back to another one when it is gone (`shownProcess`). */
  readonly selection: string | null;
  readonly editing: ProcessDraft | null;
  readonly deleting: ProjectProcess | null;
  /** An action the engine refused, in the app's language. */
  readonly actionError: string | null;
}

const CLOSED: ProjectDock = { open: false, selection: null, editing: null, deleting: null, actionError: null };

/** The docks of one app: one state per (engine, project) and one height for all of them, as the Mac's window has. */
export class ProcessDocks {
  private readonly projects = new Map<string, ProjectDock>();
  private readonly listeners = new Set<() => void>();
  private currentHeight: number = DOCK_HEIGHT.initial;

  get height(): number {
    return this.currentHeight;
  }

  of(engineId: string, projectId: string): ProjectDock {
    return this.projects.get(keyOf(engineId, projectId)) ?? CLOSED;
  }

  update(engineId: string, projectId: string, change: Partial<ProjectDock>): void {
    const key = keyOf(engineId, projectId);
    this.projects.set(key, { ...(this.projects.get(key) ?? CLOSED), ...change });
    this.changed();
  }

  setHeight(height: number): void {
    const next = dockHeight(height, 0);
    if (next === this.currentHeight) return;
    this.currentHeight = next;
    this.changed();
  }

  subscribe(listener: () => void): () => void {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  }

  private changed(): void {
    for (const listener of [...this.listeners]) listener();
  }
}

function keyOf(engineId: string, projectId: string): string {
  return `${engineId}\n${projectId}`;
}

const docks = new WeakMap<App, ProcessDocks>();

/** The app's docks, made on first use. */
export function processDocksOf(app: App): ProcessDocks {
  let found = docks.get(app);
  if (found === undefined) {
    found = new ProcessDocks();
    docks.set(app, found);
  }
  return found;
}

/** The dock of (engine, project) and the dock's height, kept up to date, with their setters. */
export function useProcessDock(engineId: string, projectId: string) {
  const all = processDocksOf(useApp());
  const subscribe = useCallback((listener: () => void) => all.subscribe(listener), [all]);
  const dock = useSyncExternalStore(subscribe, () => all.of(engineId, projectId));
  const height = useSyncExternalStore(subscribe, () => all.height);
  const update = useCallback((change: Partial<ProjectDock>) => all.update(engineId, projectId, change), [all, engineId, projectId]);
  const setHeight = useCallback((next: number) => all.setHeight(next), [all]);
  return { dock, height, update, setHeight };
}
