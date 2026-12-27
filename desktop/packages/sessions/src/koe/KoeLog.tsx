/*
 * «Lo que hizo Koe» of one engine (the Mac's `AutonomyLogView`), opened from that engine's Koe band:
 * what its Koe did on its own, newest first and by day, read by pages of `autonomy_log.list` («Ver más» asks for the
 * page before the oldest item shown), with a filter by project. What to look at first is marked («Revisar»). Each
 * item opens to its detail: the message Koe sent and its reason, the user's answer, a project's context changed by its
 * main session as the lines it removed and added. Its actions: go to its session and tell Koe you disagree
 * (`autonomy_log.disagree`). Opened from the menu of Koe's band. Only this engine's Koe: every
 * call goes to `engineId` (one Koe per engine).
 */
import type { EngineId } from "@koe/koewire-client";
import { Button, Dialog, Icon, ListRow, Select, TextArea, useApp, useCanCall, useClientState } from "@koe/shell";
import { sessionRef } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { type AutonomyLogItem, RpcMethods } from "@koecode/koewire";
import { useCallback, useEffect, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import {
  type ContextChange,
  contextChange,
  dayTitle,
  logDays,
  logOrigin,
  logOutcome,
  logProjects,
  logText,
  logTitle,
  mergePages,
  nextBefore,
} from "./autonomyLog";

/** The pages read of the log. */
interface LogPages {
  readonly items: readonly AutonomyLogItem[];
  readonly hasMore: boolean;
  /** A page is on its way. */
  readonly loading: boolean;
  /** Why the last page could not be read, as the person is told; null when it was read. */
  readonly error: string | null;
}

const FIRST: LogPages = { items: [], hasMore: false, loading: true, error: null };

export function KoeLogDialog({ engineId, onClose }: { engineId: EngineId; onClose(): void }) {
  const app = useApp();
  const t = useText();
  const { language } = useTexts();
  const canCall = useCanCall();
  const state = useClientState();
  const problemText = useActionProblemText();
  const [pages, setPages] = useState<LogPages>(FIRST);
  const [project, setProject] = useState<string>("");
  const [open, setOpen] = useState<ReadonlySet<string>>(new Set());
  const [disagreeing, setDisagreeing] = useState<AutonomyLogItem | null>(null);
  const mounted = useRef(true);
  const items = useRef<readonly AutonomyLogItem[]>([]);
  items.current = pages.items;

  /** Reads a page: the first one, or the one before the oldest item shown. */
  const load = useCallback(
    async (more: boolean) => {
      setPages((current) => ({ ...current, loading: true, error: null }));
      const before = more ? nextBefore(items.current) : undefined;
      const result = await app.dispatcher.request(engineId, RpcMethods.AutonomyLogList, before === undefined ? {} : { before });
      if (!mounted.current) return;
      if (result.kind === "done") {
        const page = result.value;
        setPages((current) => ({ items: mergePages(more ? current.items : [], page.items), hasMore: page.hasMore, loading: false, error: null }));
      } else {
        // As on the Mac, the reason itself: there is no line of its own for a log that could not be read.
        const error = problemText(result) ?? "";
        setPages((current) => ({ ...current, loading: false, error }));
      }
    },
    [app, engineId, problemText],
  );

  useEffect(() => {
    mounted.current = true;
    void load(false);
    return () => {
      mounted.current = false;
    };
  }, [load]);

  // Escape first gives up an answer being written, then closes the log.
  const cancel = () => {
    if (disagreeing !== null) setDisagreeing(null);
    else onClose();
  };

  const projects = logProjects(pages.items, language);
  // The project chosen, while some item is still about it.
  const filter = projects.some((p) => p.id === project) ? project : "";
  const shown = filter === "" ? pages.items : pages.items.filter((item) => item.projectId === filter);
  const canDisagree = canCall(engineId, RpcMethods.AutonomyLogDisagree.name);

  const toggle = (id: string) =>
    setOpen((current) => {
      const next = new Set(current);
      if (!next.delete(id)) next.add(id);
      return next;
    });

  const goToSession = (sessionId: string) => {
    onClose();
    app.navigate({ kind: "session", ref: sessionRef(engineId, sessionId) });
  };

  return (
    <Dialog
      open
      className="koe-koe-log"
      title={t("autonomy_log_title")}
      data-engine={engineId}
      width={LOG_WIDTH}
      primary={{ label: t("close"), onAction: onClose }}
      cancel={{ onAction: cancel, buttonless: true }}
    >
      {projects.length > 1 && (
        <label className="koe-log-filter">
          <span>{t("autonomy_log_project")}</span>
          <Select
            size="sm"
            value={filter}
            options={[{ value: "", label: t("autonomy_log_all_projects") }, ...projects.map((p) => ({ value: p.id, label: p.name }))]}
            onChange={setProject}
          />
        </label>
      )}
      {pages.error !== null && (
        <p className="koe-log-error" role="alert" data-note="list-failed">
          {pages.error}
        </p>
      )}
      {shown.length === 0 && !pages.loading && pages.error === null && <p className="koe-log-empty">{t("autonomy_log_empty")}</p>}
      <div className="koe-log-days">
        {logDays(shown).map((day) => (
          <section key={day.day} className="koe-log-day" aria-label={dayTitle(day.day, language)}>
            <h3 className="koe-log-day-title">{dayTitle(day.day, language)}</h3>
            <ul className="koe-log-items">
              {day.items.map((item) => {
                const isOpen = open.has(item.id);
                const known = item.sessionId !== undefined && state.session(sessionRef(engineId, item.sessionId)) !== undefined;
                return (
                  <li
                    key={item.id}
                    className="koe-log-item"
                    data-item-id={item.id}
                    data-kind={item.kind}
                    data-needs-look={item.needsLook ? "true" : "false"}
                    data-outcome={item.outcome}
                  >
                    <ListRow
                      className="koe-log-item-head"
                      aria-expanded={isOpen}
                      onSelect={() => toggle(item.id)}
                      title={<span className="koe-log-title">{logTitle(item, t)}</span>}
                      subtitle={
                        <span className="koe-log-meta">
                          {item.needsLook && <span className="koe-log-look">{t("autonomy_log_look")}</span>}
                          <span className="koe-log-origin">{logOrigin(item, language)}</span>
                        </span>
                      }
                      accessory={<Icon name={isOpen ? "chevron.down" : "chevron.right"} size={DISCLOSURE_ICON_SIZE} className="koe-log-chevron" />}
                    />
                    {isOpen && (
                      <div className="koe-log-detail">
                        {logOutcome(item, t) !== undefined && <p className="koe-log-outcome">{logOutcome(item, t)}</p>}
                        {logText(item) !== undefined && <p className="koe-log-text">{logText(item)}</p>}
                        {contextChange(item) !== undefined && <ContextChangeView change={contextChange(item)!} />}
                        {item.reason !== undefined && item.reason !== "" && <p className="koe-log-reason">{t("autonomy_log_reason", item.reason)}</p>}
                        {item.answer !== undefined && <p className="koe-log-answer">{t("autonomy_log_answer", item.answer)}</p>}
                        {item.wakeSessions !== undefined && item.wakeSessions.length > 0 && <p className="koe-log-wake-sessions">{item.wakeSessions.join(", ")}</p>}
                        <div className="koe-log-actions">
                          {known && item.sessionId !== undefined && (
                            <Button size="sm" data-action="go-to-session" onClick={() => goToSession(item.sessionId!)}>
                              {t("autonomy_log_go_to_session")}
                            </Button>
                          )}
                          {item.kind !== "pause" && canDisagree && (
                            <Button size="sm" data-action="disagree" onClick={() => setDisagreeing(item)}>
                              {t("autonomy_log_disagree")}
                            </Button>
                          )}
                        </div>
                        {disagreeing?.id === item.id && (
                          <DisagreeForm
                            engineId={engineId}
                            item={item}
                            onDone={() => setDisagreeing(null)}
                            onCancel={() => setDisagreeing(null)}
                          />
                        )}
                      </div>
                    )}
                  </li>
                );
              })}
            </ul>
          </section>
        ))}
      </div>
      {pages.loading ? (
        <p className="koe-log-loading">{t("loading")}</p>
      ) : (
        (pages.hasMore || pages.error !== null) && (
          <Button className="koe-log-more" data-action="load-more" onClick={() => void load(pages.items.length > 0)}>
            {t(pages.error !== null ? "retry" : "autonomy_log_load_more")}
          </Button>
        )
      )}
    </Dialog>
  );
}

/** The log is wider than a sheet: the Mac's `AutonomyLogView` list. */
const LOG_WIDTH = 520;

/** The px size of an item's disclosure chevron. */
const DISCLOSURE_ICON_SIZE = 12;

/**
 * What a project's main session changed in its context: the lines removed and added, with the kept ones around them
 * and the rest folded («Show it all» unfolds them). A context that was empty, or that was cleared, says so.
 */
function ContextChangeView({ change }: { change: ContextChange }) {
  const t = useText();
  const [whole, setWhole] = useState(false);
  const lines = whole ? change.allLines : change.lines;
  const folded = !whole && change.lines.some((line) => line.kind === "skip");
  const note = change.wasEmpty && change.cleared ? "autonomy_log_context_unchanged" : change.wasEmpty ? "autonomy_log_context_was_empty" : change.cleared ? "autonomy_log_context_cleared" : undefined;
  return (
    <div className="koe-log-context">
      {note !== undefined && <p className="koe-log-context-note">{t(note)}</p>}
      {lines.length > 0 && (
        <ol className="koe-log-context-lines" aria-label={t("autonomy_log_context_changes")}>
          {lines.map((line, index) =>
            line.kind === "skip" ? (
              <li key={index} className="koe-log-context-line" data-line="skip">
                {t("autonomy_log_context_folded", line.count)}
              </li>
            ) : (
              <li key={index} className="koe-log-context-line" data-line={line.kind}>
                <span className="koe-log-context-mark" aria-label={line.kind === "same" ? undefined : t(line.kind === "added" ? "autonomy_log_context_added" : "autonomy_log_context_removed")}>
                  {line.kind === "added" ? "+" : line.kind === "removed" ? "\u2212" : ""}
                </span>
                <span className="koe-log-context-text">{line.text === "" ? "\u00a0" : line.text}</span>
              </li>
            ),
          )}
        </ol>
      )}
      {folded && (
        <Button size="sm" className="koe-log-context-all" data-action="context-all" onClick={() => setWhole(true)}>
          {t("autonomy_log_context_show_all")}
        </Button>
      )}
    </div>
  );
}

/** «No estaba de acuerdo»: what the user would have done, sent to Koe. A refusal is said and the text kept. */
function DisagreeForm({ engineId, item, onDone, onCancel }: { engineId: EngineId; item: AutonomyLogItem; onDone(): void; onCancel(): void }) {
  const app = useApp();
  const t = useText();
  const problemText = useActionProblemText();
  const [comment, setComment] = useState("");
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const field = useRef<HTMLTextAreaElement>(null);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    field.current?.focus();
    return () => {
      mounted.current = false;
    };
  }, []);
  const trimmed = comment.trim();
  const send = async () => {
    if (trimmed === "") return;
    setSending(true);
    setError(null);
    const result = await app.dispatcher.request(engineId, RpcMethods.AutonomyLogDisagree, { itemId: item.id, comment: trimmed });
    if (!mounted.current) return;
    setSending(false);
    if (result.kind === "done") onDone();
    else setError(problemText(result));
  };
  return (
    <form
      className="koe-log-disagree"
      aria-label={t("autonomy_log_disagree_title")}
      onSubmit={(event) => {
        event.preventDefault();
        void send();
      }}
    >
      <h4 className="koe-log-disagree-title">{t("autonomy_log_disagree_title")}</h4>
      <p className="koe-log-disagree-message">{t("autonomy_log_disagree_message")}</p>
      <TextArea ref={field} value={comment} placeholder={t("autonomy_log_disagree_placeholder")} aria-label={t("autonomy_log_disagree_placeholder")} rows={3} onChange={setComment} />
      {error !== null && (
        <p className="koe-log-error" role="alert">
          {error}
        </p>
      )}
      <div className="koe-log-disagree-actions">
        <Button size="sm" data-action="cancel-disagree" onClick={onCancel}>
          {t("cancel")}
        </Button>
        <Button size="sm" type="submit" variant="primary" data-action="send-disagree" disabled={trimmed === "" || sending}>
          {t("autonomy_log_disagree_send")}
        </Button>
      </div>
    </form>
  );
}
