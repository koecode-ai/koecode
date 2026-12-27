import { StateValue } from "@koe/koewire-client";
import type { ClientState } from "@koe/state";
import type { Language, Translate } from "@koe/texts";
import type { Project, Session } from "@koecode/koewire";

/** The most characters a project's context keeps (the engine's `MaxProjectContext`). */
export const MAX_CONTEXT_LENGTH = 8000;

/** The project's sessions that run on its engine: they keep the old context until they are opened again. */
export function runningSessions(state: ClientState, engineId: string, projectId: string): number {
  const sessions = state.engine(engineId)?.state.sessions;
  if (sessions === undefined) return 0;
  return [...sessions.values()].filter((session: Session) => session.projectId === projectId && session.status !== "stopped").length;
}

/** «hace 2 horas», «ahora», as the Mac's `RelativeDateTimeFormatter` (`.named`); never in the future. */
export function relativeTime(language: Language, at: number, now: number): string {
  const format = new Intl.RelativeTimeFormat(language, { numeric: "auto" });
  const seconds = Math.round((Math.min(at, now) - now) / 1000);
  const units: [Intl.RelativeTimeFormatUnit, number][] = [
    ["year", 365 * 24 * 3600],
    ["month", 30 * 24 * 3600],
    ["week", 7 * 24 * 3600],
    ["day", 24 * 3600],
    ["hour", 3600],
    ["minute", 60],
  ];
  for (const [unit, size] of units) if (Math.abs(seconds) >= size) return format.format(Math.round(seconds / size), unit);
  return format.format(0, "second");
}

/**
 * The context's last change: when and who (you, Koe, or the session that wrote it). Null without a date. A
 * session is named by its id in the engine's state; an author the app does not know is shown without a name.
 */
export function contextChangeText(t: Translate, language: Language, project: Project, state: ClientState, engineId: string, now: number): string | null {
  const at = project.contextUpdatedAt;
  if (at === undefined) return null;
  const when = relativeTime(language, at, now);
  const by = project.contextUpdatedBy?.trim() ?? "";
  switch (by) {
    case "user":
      return t("project_context_changed_by_user", when);
    case "orchestrator":
      return t("project_context_changed_by_koe", when);
    case "":
      return t("project_context_changed", when);
    case "session": {
      const id = project.contextUpdatedBySession;
      const name = id === undefined ? undefined : state.engine(engineId)?.state.sessions.get(id)?.name;
      return name === undefined ? t("project_context_changed", when) : t("project_context_changed_by_session", when, name);
    }
    default:
      // The name of the session itself.
      return t("project_context_changed_by_session", when, by);
  }
}

/**
 * The context being edited: the text typed, the stored context it started from, and whether the editor is
 * open (the Mac's `ProjectContextDraft`). Kept outside the tab ({@link contextDraft}) so it survives a change
 * of tab or of session while the app runs.
 */
export interface ContextDraft {
  readonly text: string;
  /** The stored context the draft started from (undefined: none). */
  readonly loaded: string | undefined;
  readonly editing: boolean;
}

export const ContextDraft = {
  EMPTY: { text: "", loaded: undefined, editing: false } as ContextDraft,

  /** Whether the typed text (trimmed) differs from the context it started from. */
  hasChanges(draft: ContextDraft): boolean {
    return draft.text.trim() !== (draft.loaded ?? "");
  },

  /** Whether `context` is no longer what the draft started from: someone else saved while it was edited. */
  isStale(draft: ContextDraft, context: string | undefined): boolean {
    return (draft.loaded ?? "") !== (context ?? "");
  },

  /** The draft of `context`, as stored. */
  load(draft: ContextDraft, context: string | undefined): ContextDraft {
    return { ...draft, loaded: context, text: context ?? "" };
  },

  /** Saved: shown as typed until the stored value comes back with `project.upsert` (the engine cleans it). */
  saved(draft: ContextDraft): ContextDraft {
    const text = draft.text.trim();
    return { text, loaded: text === "" ? undefined : text, editing: false };
  },

  /** The characters the context will keep, counted as the engine counts them. */
  length(draft: ContextDraft): number {
    return [...draft.text.trim()].length;
  },
};

const drafts = new WeakMap<object, Map<string, StateValue<ContextDraft>>>();

/** The context draft of a project, per engine, for as long as the app runs; `owner` is the app's client. */
export function contextDraft(owner: object, engineId: string, projectId: string): StateValue<ContextDraft> {
  let byProject = drafts.get(owner);
  if (byProject === undefined) {
    byProject = new Map();
    drafts.set(owner, byProject);
  }
  const key = `${engineId}/${projectId}`;
  let draft = byProject.get(key);
  if (draft === undefined) {
    draft = new StateValue(ContextDraft.EMPTY);
    byProject.set(key, draft);
  }
  return draft;
}
