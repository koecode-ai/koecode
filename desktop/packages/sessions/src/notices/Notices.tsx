/*
 * Passing notices of the window: a short text over the corner of the window that goes away by itself or when
 * closed, several stacked, none covering the others for good. The chat that closes because its session or its
 * engine went says so here; the engine's own notices (`engine.notice`) come here too, with the name of
 * the engine that sends them when the lists hold several engines (`listsSeveralEngines`), and a way to their session when they have one.
 */
import { type EngineId, type ReadonlyState, StateValue } from "@koe/koewire-client";
import { type ClientStore, type SessionRef, sessionRef } from "@koe/state";
import { Button, IconButton, Notice as NoticePanel, engineName, useApp, useClientState, useStateValue } from "@koe/shell";
import { useText } from "@koe/texts";
import type { Text } from "@koecode/koewire";
import { useEngineText } from "../engineText";
import "./notices.css";

/** How a notice looks: an unknown level is shown as `info`. */
export type NoticeLevel = "info" | "warning" | "error";

const LEVELS: readonly string[] = ["info", "warning", "error"];

/** `level` as a notice shows it: one the app does not know is `info`. */
export function noticeLevel(level: string): NoticeLevel {
  return LEVELS.includes(level) ? (level as NoticeLevel) : "info";
}

/** What a notice says: a text of the app, already in its language; or an engine's `Text`, rendered when painted. */
export type NoticeContent = { readonly kind: "app"; readonly text: string } | { readonly kind: "engine"; readonly engineId: EngineId; readonly message: Text };

export interface Notice {
  readonly id: number;
  readonly level: NoticeLevel;
  readonly content: NoticeContent;
  /** The session it concerns: the notice takes there. */
  readonly session?: SessionRef;
}

/** An engine's `engine.notice`, as {@link Notices.showEngine} takes it. */
export interface EngineNoticeInput {
  readonly engineId: EngineId;
  /** As it came: one the app does not know is shown as `info`. */
  readonly level: string;
  readonly message: Text;
  /** Lower-case UUID of the session it concerns, when there is one. */
  readonly sessionId?: string;
}

/** How long a notice stays, unless closed before. */
export const NOTICE_MS = 8_000;

/** The notices on screen, newest last. */
export class Notices {
  private readonly list = new StateValue<readonly Notice[]>([]);
  private next = 0;
  private readonly timers = new Map<number, ReturnType<typeof setTimeout>>();

  get state(): ReadonlyState<readonly Notice[]> {
    return this.list;
  }

  /** Shows `text`; it goes away after {@link NOTICE_MS}. Returns its id. */
  show(text: string, level: NoticeLevel = "info"): number {
    return this.add({ kind: "app", text }, level, undefined);
  }

  /** Shows an engine's notice (`engine.notice`), with its level and its session. Returns its id. */
  showEngine(notice: EngineNoticeInput): number {
    const session = notice.sessionId === undefined || notice.sessionId === "" ? undefined : sessionRef(notice.engineId, notice.sessionId.toLowerCase());
    return this.add({ kind: "engine", engineId: notice.engineId, message: notice.message }, noticeLevel(notice.level), session);
  }

  private add(content: NoticeContent, level: NoticeLevel, session: SessionRef | undefined): number {
    const id = ++this.next;
    this.list.set([...this.list.value, { id, level, content, ...(session === undefined ? {} : { session }) }]);
    this.timers.set(
      id,
      setTimeout(() => this.dismiss(id), NOTICE_MS),
    );
    return id;
  }

  dismiss(id: number): void {
    const timer = this.timers.get(id);
    if (timer !== undefined) clearTimeout(timer);
    this.timers.delete(id);
    if (this.list.value.some((notice) => notice.id === id)) this.list.set(this.list.value.filter((notice) => notice.id !== id));
  }
}

const byClient = new WeakMap<ClientStore, Notices>();

/** The notices of the app whose state is `client` (one per app). */
export function noticesOf(client: ClientStore): Notices {
  let notices = byClient.get(client);
  if (notices === undefined) {
    notices = new Notices();
    byClient.set(client, notices);
  }
  return notices;
}

/** The stack of notices, over the bottom corner of the window. */
export function NoticeStack({ notices }: { notices: Notices }) {
  const list = useStateValue(notices.state);
  if (list.length === 0) return null;
  return (
    <div className="koe-notices" role="status" aria-live="polite">
      {list.map((notice) => (
        <NoticeView key={notice.id} notice={notice} notices={notices} />
      ))}
    </div>
  );
}

/**
 * One notice: its text; an engine's says which engine sends it when the lists hold several engines, and one with a
 * session takes there («Ir a la sesión»), closing.
 */
function NoticeView({ notice, notices }: { notice: Notice; notices: Notices }) {
  const app = useApp();
  const t = useText();
  const render = useEngineText();
  const state = useClientState();
  const { content, session } = notice;
  const engine = content.kind === "engine" ? state.engine(content.engineId) : undefined;
  const source = content.kind === "engine" && engine !== undefined && state.listsSeveralEngines ? engineName(engine, t) : undefined;
  const open = () => {
    if (session === undefined) return;
    if (app.navigate({ kind: "session", ref: session })) notices.dismiss(notice.id);
  };
  return (
    <div className="koe-notice" data-level={notice.level} data-source={content.kind} {...(content.kind === "engine" ? { "data-engine": content.engineId } : {})}>
      <NoticePanel
        tone={notice.level}
        className="koe-notice-panel"
        title={source !== undefined ? <span className="koe-notice-source">{source}</span> : undefined}
        actions={
          session !== undefined && (
            <Button variant="link" size="sm" className="koe-notice-link" data-action="go-to-session" onClick={open}>
              {t("waiting_escalation_go_to_session")}
            </Button>
          )
        }
      >
        <span className="koe-notice-text">{content.kind === "app" ? content.text : render(content.message)}</span>
      </NoticePanel>
      <IconButton icon="xmark" size="sm" className="koe-notice-close" label={t("close")} onClick={() => notices.dismiss(notice.id)} />
    </div>
  );
}
