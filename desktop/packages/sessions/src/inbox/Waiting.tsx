/*
 * «Lo que te espera», the sidebar's third list: what waits for the user on every engine connected, as each engine
 * says it (`waiting.list` and `waiting.changed`, `@koe/state`'s `waitingItems`), newest first. The app adds, filters
 * and works out nothing: each row is one item of an engine's list, with its reason (a block with its reason), its
 * session, plan or escalation, its engine when the lists hold several and since when it waits.
 *
 * - A session's row opens the session; a permission or a question is answered under it, as on its chat.
 * - A plan's row opens the plan in its project.
 * - An escalation opens in a dialog to answer it as the engine says (`Decision.answer_kind`): with an option (Koe's
 *   pick marked) or in words, or «Hecho» (`decision.answer` on its engine); or to go to its session or its plan. A
 *   notification's click on an escalation opens it here.
 *
 * Everything is the engines' state: what another device answers or closes leaves by itself when its engine says so.
 */
import type { EngineId } from "@koe/koewire-client";
import { Button, Spinner, EmptyState, Dialog, Icon, type IconName, ListRow, type NavTarget, PLAN_TARGET_ID, type PlanTargetData, ProjectBadge, type SlotContribution, TextArea, engineName, slot, useApp, useClientState, useStateValue } from "@koe/shell";
import { BLOCK_REASONS, WAITING_LIST, type BlockReasonShown, type ClientState, type ClientStore, type PermissionDecision, type WaitingAlerts, type WaitingItem, refKey, sessionBlock, sessionRef, waitingItems, waitingSession } from "@koe/state";
import { useText, useTexts } from "@koe/texts";
import { RpcMethods, type Session } from "@koecode/koewire";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { useActionProblemText } from "../actionProblem";
import { noticesOf } from "../notices/Notices";
import { DECISION_INBOX } from "../koe/koeState";
import { escalationFocusOf } from "./escalationFocus";
import { ChatPrompts, useAnswering } from "../chat/PromptCards";
import { ChatPageModel } from "../chatModel";
import { useEngineText } from "../engineText";
import { isMainSession } from "../manage/sessionActions";
import { SessionDot } from "../SessionDot";
import { blockText, sessionStatus } from "../sessionStatus";
import { type InboxDecision, escalationOf, inboxAnswer, relativeAge } from "./inboxModel";
import "./inbox.css";

/** How often the ages are said again. */
export const AGE_TICK_MS = 30_000;

/** Now, again every `every` ms while mounted. */
export function useNow(every: number): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), every);
    return () => clearInterval(timer);
  }, [every]);
  return now;
}

/** The name of engine `engineId` when the lists hold several engines' things (`listsSeveralEngines`); undefined otherwise. */
function useEngineLabel(): (engineId: EngineId) => string | undefined {
  const state = useClientState();
  const t = useText();
  return (engineId) => {
    if (!state.listsSeveralEngines) return undefined;
    const engine = state.engine(engineId);
    return engine === undefined ? undefined : engineName(engine, t);
  };
}

/** The key of an item: its engine and its id. */
function itemKey(item: WaitingItem): string {
  return `${item.engineId}\n${item.alert.id}`;
}

/**
 * «Lo que te espera», the sidebar's third list: every item of the engines' lists in their order, newest first; the
 * Mac's empty state when nothing waits.
 */
export function WaitingView() {
  const app = useApp();
  const t = useText();
  const { language } = useTexts();
  const state = useClientState();
  const [open, setOpen] = useState<{ engineId: EngineId; id: string; snapshot?: { item: InboxDecision; waiting: WaitingAlerts | undefined } } | null>(null);
  const items = waitingItems(state);
  const engine = open && state.engine(open.engineId);
  const current = open && escalationOf(state, open.engineId, open.id, language);
  const waiting = engine?.isConnected ? engine.state.heldList(WAITING_LIST, null) : undefined;
  const inbox = engine?.isConnected ? engine.state.heldList(DECISION_INBOX, null) : undefined;
  // A notification can arrive ahead of the waiting list. Only a later list can close its dialog.
  const closed = open?.snapshot !== undefined && (
    (waiting !== open.snapshot.waiting && waiting?.alerts.some((alert) => alert.decisionId === open.id) === false) ||
    (inbox !== undefined && !current)
  );
  const opened = closed ? undefined : current ?? open?.snapshot?.item;
  useEffect(() => {
    if (closed) setOpen(null);
    else if (open && current && !open.snapshot) setOpen({ ...open, snapshot: { item: current, waiting } });
  }, [closed, current, open, waiting]);
  // A notification's click asks for an escalation: it opens here, once.
  const focus = useStateValue(escalationFocusOf(app.client));
  useEffect(() => {
    if (focus === null) return;
    escalationFocusOf(app.client).set(null);
    setOpen({ engineId: focus.engineId, id: focus.decisionId });
  }, [app, focus]);
  return (
    <section className="koe-waiting" aria-label={t("waiting_list")} data-count={items.length}>
      {items.length > 0 ? (
        <ul className="koe-inbox-list">
          {items.map((item) => (
            <li key={itemKey(item)}>
              <WaitingRow item={item} state={state} onOpenEscalation={(id) => setOpen({ engineId: item.engineId, id })} />
            </li>
          ))}
        </ul>
      ) : (
        <EmptyState className="koe-waiting-empty" size="compact" symbol="tray" headline={t("waiting_empty_title")} />
      )}
      {opened !== undefined && <DecisionDialog key={JSON.stringify([opened.engineId, opened.decision.id])} item={opened} available={inbox !== undefined && waiting !== undefined} onClose={() => setOpen(null)} />}
    </section>
  );
}

/** A row's symbol in its 20 × 20 box. */
function InboxIcon({ name }: { name: IconName }) {
  return (
    <span className="koe-inbox-icon" data-icon={name} aria-hidden="true">
      <Icon name={name} size={12} weight="semibold" />
    </span>
  );
}

/** An item's symbol: Koe's action or decision, or a kind this app does not know. */
function itemIcon(item: InboxDecision): IconName {
  switch (item.decision.kind) {
    case "action":
      return "hand.raised";
    case "decision":
      return "questionmark.bubble";
    default:
      return "tray.full";
  }
}

/**
 * The destination «plan» of an escalation about a plan, while it is there to go to (a plan that is gone, or a window
 * without plans, has none).
 */
function usePlanTarget(item: InboxDecision): NavTarget | undefined {
  const app = useApp();
  useClientState();
  const plan = item.plan;
  if (plan === undefined) return undefined;
  const target: NavTarget = { kind: "target", targetId: PLAN_TARGET_ID, data: { engineId: item.engineId, projectId: plan.projectId, planId: plan.planId } satisfies PlanTargetData };
  return app.canNavigate(target) ? target : undefined;
}

interface PendingAnswer {
  option: number | undefined;
  text: string | undefined;
  finish?: (success: boolean) => void;
}

// Navigation can unmount the entire waiting list. Keep only the outstanding calls on the client.
const answersByClient = new WeakMap<ClientStore, Map<string, PendingAnswer>>();

function pendingAnswers(client: ClientStore): Map<string, PendingAnswer> {
  let answers = answersByClient.get(client);
  if (!answers) {
    answers = new Map();
    answersByClient.set(client, answers);
  }
  return answers;
}

/**
 * An item open (the Mac's `EscalationDetailView`): its context, and the answer the engine asks for (`inboxAnswer`):
 * the options with Koe's pick and a free answer, or «Hecho»; the way to its session, and «Ver
 * plan» for one about a plan. A refusal is said here and the item stays as the engine has it.
 */
export function DecisionDialog({ item, available = true, onClose }: { item: InboxDecision; available?: boolean; onClose: () => void }) {
  const app = useApp();
  const t = useText();
  const engineLabel = useEngineLabel()(item.engineId);
  const planTarget = usePlanTarget(item);
  const how = inboxAnswer(item);
  const { decision } = item;
  const problemText = useActionProblemText();
  const answers = pendingAnswers(app.client);
  const key = JSON.stringify([item.engineId, decision.id]);
  const pending = answers.get(key);
  const [text, setText] = useState(pending?.text ?? "");
  const [attempt, setAttempt] = useState<{ option: number | undefined; failed: boolean } | null>(
    pending ? { option: pending.option, failed: false } : null,
  );
  const busy = attempt?.failed === false;
  const disabled = busy || !available;
  const status = useRef<HTMLSpanElement>(null);
  useEffect(() => {
    status.current?.scrollIntoView?.({ block: "nearest" });
  }, [attempt]);
  const feedback = (option: number | undefined) => attempt && attempt.option === option && (
    <span ref={status} className="koe-decision-feedback" role={busy ? "status" : "alert"}>
      {busy ? t("delivery_sending") : t("waiting_escalation_answer_failed")}
    </span>
  );
  const trimmed = text.trim();

  // Deliver the result to whichever dialog is showing this decision when the request settles.
  const finish = (success: boolean) => {
    if (success) onClose();
    else setAttempt((current) => current && { ...current, failed: true });
  };
  useLayoutEffect(() => {
    if (pending) pending.finish = finish;
    return () => {
      const active = answers.get(key);
      if (active?.finish === finish) delete active.finish;
    };
  });

  const answer = async (optionIndex: number | undefined, answerText: string | undefined) => {
    if (disabled || answers.has(key)) return;
    const call: PendingAnswer = { option: optionIndex, text: answerText, finish };
    answers.set(key, call);
    setAttempt({ option: optionIndex, failed: false });
    const result = await app.dispatcher.request(item.engineId, RpcMethods.DecisionAnswer, {
      decisionId: decision.id,
      ...(optionIndex === undefined ? {} : { optionIndex }),
      ...(answerText === undefined ? {} : { text: answerText }),
    });
    answers.delete(key);
    if (call.finish) call.finish(result.kind === "done");
    else {
      const problem = problemText(result);
      if (problem !== null) noticesOf(app.client).show(problem, "error");
    }
  };

  const sendText = () => {
    if (trimmed !== "") void answer(undefined, trimmed);
  };
  const goToSession = () => {
    if (item.session === undefined) return;
    onClose();
    app.navigation.select(item.session);
  };
  const viewPlan = () => {
    if (planTarget === undefined) return;
    onClose();
    app.navigate(planTarget);
  };
  const freeText = (
    <div className="koe-decision-free">
      <TextArea
        className="koe-decision-text"
        rows={2}
        value={text}
        placeholder={t("waiting_escalation_answer_placeholder")}
        aria-label={t("waiting_escalation_answer_placeholder")}
        disabled={disabled}
        onChange={setText}
        onKeyDown={(event) => {
          if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
            event.preventDefault();
            sendText();
          }
        }}
      />
      <Button variant="primary" data-action="send" disabled={disabled || trimmed === ""} onClick={sendText}>
        {t("waiting_escalation_send")}
      </Button>
    </div>
  );

  return (
    <Dialog
      open
      className="koe-decision"
      title={decision.title}
      data-engine={item.engineId}
      data-decision-id={decision.id}
      aria-busy={busy}
      cancel={{ onAction: onClose, label: t("close") }}
      footerStart={
        <>
          {planTarget !== undefined && (
            <Button variant="link" data-action="view-plan" onClick={viewPlan}>
              {t("decision_open_plan")}
            </Button>
          )}
          {item.session !== undefined && (
            <Button variant="link" data-action="go-to-session" onClick={goToSession}>
              {t("waiting_escalation_go_to_session")}
            </Button>
          )}
        </>
      }
    >
      <div className="koe-decision-body">
        {decision.urgency === "blocking" && <p className="koe-decision-blocking">{t("decision_blocking_detail")}</p>}
        {(item.origin !== undefined || engineLabel !== undefined) && (
          <p className="koe-decision-origin koe-inbox-meta">
            {item.origin !== undefined && <span>{item.origin}</span>}
            {engineLabel !== undefined && <span className="koe-inbox-engine">{engineLabel}</span>}
          </p>
        )}
        {decision.context !== "" && <p className="koe-decision-context">{decision.context}</p>}
        {how === "choose" && (
          <>
            <div className="koe-decision-options">
              {decision.options.map((option, index) => {
                const sending = busy && attempt?.option === index;
                const recommended = decision.recommendation === index;
                return (
                  <button
                    key={index}
                    type="button"
                    className="koe-decision-option"
                    data-option={index}
                    aria-pressed={attempt?.option === index}
                    data-recommended={recommended ? "true" : undefined}
                    disabled={disabled}
                    onClick={() => void answer(index, undefined)}
                  >
                    <span className="koe-decision-option-head">
                      <span className="koe-decision-option-label">{option.label}</span>
                      <span className="koe-decision-badges">
                        {recommended && <span aria-hidden={sending}>{t("inbox_answer_recommended")}</span>}
                        <span aria-hidden={!sending} role={sending ? "status" : undefined} ref={sending ? status : undefined}>
                          {sending ? <Spinner /> : <span className="koe-decision-placeholder" />}
                          {t("delivery_sending")}
                        </span>
                      </span>
                    </span>
                    {option.detail !== undefined && option.detail !== "" && <span className="koe-decision-option-detail">{option.detail}</span>}
                    {!busy && feedback(index)}
                  </button>
                );
              })}
            </div>
            {decision.recommendation !== undefined && decision.recommendationReason !== undefined && decision.recommendationReason !== "" && (
              <p className="koe-decision-reason">{t("decision_recommendation_reason", decision.recommendationReason)}</p>
            )}
            {freeText}
          </>
        )}
        {how === "done" && (
          <Button className="koe-decision-done" variant="primary" icon="checkmark.circle" data-action="done" disabled={disabled} onClick={() => void answer(undefined, undefined)}>
            {t("waiting_escalation_done")}
          </Button>
        )}
        {feedback(undefined)}
      </div>
    </Dialog>
  );
}

/**
 * Why `item` waits, in words: the reason (a block with its reason, and when the agent can be used again as its
 * session's `waiting_for` says), else the engine's body, which for an escalation says «Decide: …» or «Te toca: …» with
 * its question under its topic.
 */
function useReasonText(): (item: WaitingItem, session: Session | undefined) => string {
  const { t, language } = useTexts();
  const text = useEngineText();
  return (item, session) => {
    const { alert } = item;
    switch (alert.reason) {
      case "permission":
        return t("attention_permission");
      case "question":
        return t("attention_question");
      case "blocked": {
        const known = (BLOCK_REASONS as readonly string[]).includes(alert.blockReason ?? "");
        const retryAt = session === undefined ? undefined : (sessionBlock(session)?.retryAt ?? undefined);
        return blockText({ reason: known ? (alert.blockReason as BlockReasonShown) : null, retryAt }, t, language);
      }
      default:
        return text(alert.body);
    }
  };
}

/** A row's symbol when it has no project: by what waits. */
function reasonIcon(item: WaitingItem, escalation: InboxDecision | undefined): IconName {
  if (escalation !== undefined) return itemIcon(escalation);
  switch (item.alert.reason) {
    case "permission":
      return "hand.raised";
    case "question":
      return "questionmark.bubble";
    case "blocked":
      return "lock";
    case "plan_needs_you":
    case "plan_finished":
      return "list.bullet.rectangle";
    default:
      return item.alert.sessionId !== undefined ? "terminal" : "tray.full";
  }
}

/**
 * One item of «Lo que te espera»: its project's badge (or a symbol of what waits), its title (the session's or the
 * plan's name, or the escalation's topic), then why it waits, where it comes from, since when and its engine when there are
 * several. Pressing it opens its session, its plan, or its escalation in a dialog. A permission or a question of a
 * session is answered under it, as on its chat. A session's dot closes the row, as on the Mac.
 */
function WaitingRow({ item, state, onOpenEscalation }: { item: WaitingItem; state: ClientState; onOpenEscalation: (decisionId: string) => void }) {
  const app = useApp();
  const { t, language } = useTexts();
  const text = useEngineText();
  const now = useNow(AGE_TICK_MS);
  const engineLabel = useEngineLabel()(item.engineId);
  const reasonText = useReasonText();
  const { alert } = item;
  const engine = state.engine(item.engineId);
  const escalation = alert.decisionId === undefined ? undefined : escalationOf(state, item.engineId, alert.decisionId, language);
  const ref = waitingSession(item);
  const session = ref === undefined ? undefined : state.session(ref);
  const projectId = alert.projectId ?? session?.projectId;
  const project = projectId === undefined ? undefined : engine?.state.projects.get(projectId);
  const planTarget: NavTarget | undefined =
    alert.planId !== undefined && alert.projectId !== undefined
      ? { kind: "target", targetId: PLAN_TARGET_ID, data: { engineId: item.engineId, projectId: alert.projectId, planId: alert.planId } satisfies PlanTargetData }
      : undefined;
  // Where it comes from: the escalation's origin, the plan's or session's project (a main session's folder).
  const origin =
    escalation !== undefined
      ? escalation.origin
      : session !== undefined
        ? project !== undefined && !isMainSession(session, project)
          ? project.name
          : session.path
        : project?.name;
  const select = () => {
    if (alert.decisionId !== undefined && escalation !== undefined) onOpenEscalation(alert.decisionId);
    else if (ref !== undefined) app.navigation.select(ref);
    else if (planTarget !== undefined && app.canNavigate(planTarget)) app.navigate(planTarget);
    else if (alert.sessionId !== undefined) app.navigation.select(sessionRef(item.engineId, alert.sessionId));
  };
  const page = ref !== undefined && (alert.reason === "permission" || alert.reason === "question") ? ChatPageModel.of(state, ref) : null;
  const title = text(alert.title);
  // An escalation's tooltip is its whole title, «topic: question», which the row splits in two lines.
  const tooltip = escalation?.decision.title ?? title;
  return (
    <div
      className="koe-inbox-item"
      data-engine={item.engineId}
      data-alert-id={alert.id}
      data-reason={alert.reason}
      data-block={alert.reason === "blocked" ? (alert.blockReason ?? "blocked") : undefined}
      data-ref={ref === undefined ? undefined : refKey(ref)}
      data-decision-id={alert.decisionId}
      data-plan-id={alert.planId}
    >
      <ListRow
        className="koe-inbox-row"
        onSelect={select}
        tooltip={tooltip}
        leading={project !== undefined ? <ProjectBadge engineId={item.engineId} project={project} name={project.name} /> : <InboxIcon name={reasonIcon(item, escalation)} />}
        title={<span className="koe-inbox-title">{title}</span>}
        subtitle={
          <>
            <span className="koe-inbox-meta koe-inbox-why" data-reason={alert.reason}>
              {escalation?.decision.urgency === "blocking" && <span className="koe-inbox-blocking">{t("decision_blocking")}</span>}
              <span className="koe-inbox-reason" data-reason={alert.reason}>
                {reasonText(item, session)}
              </span>
            </span>
            <span className="koe-inbox-meta koe-inbox-where">
              {origin !== undefined && origin !== "" && <span className="koe-inbox-origin">{origin}</span>}
              <span className="koe-inbox-age">{relativeAge(alert.since, now, language)}</span>
              {engineLabel !== undefined && <span className="koe-inbox-engine">{engineLabel}</span>}
            </span>
          </>
        }
        accessory={
          session !== undefined ? <SessionDot engine={engine} className="koe-inbox-dot" color={sessionStatus(session).color} /> : undefined
        }
      />
      {page !== null && (
        <div className="koe-inbox-prompts">
          {page.permission !== null ? <InboxPermissionAnswer page={page} /> : <ChatPrompts page={page} terminal={false} density="compact" />}
        </div>
      )}
    </div>
  );
}

/**
 * A permission answered from the inbox: the tool in semibold and its command after it, then «Rechazar», «Aprobar» and, when the
 * engine offers it, «Siempre», side by side and as wide as each other. The same answer as the chat's card.
 */
function InboxPermissionAnswer({ page }: { page: ChatPageModel }) {
  const t = useText();
  const app = useApp();
  const text = useEngineText();
  const { answered, answer } = useAnswering();
  const card = page.permission;
  if (card === null) return null;
  const message = text(card.message).trim();
  const disabled = answered(card.requestId) || !card.canAnswer;
  const choice = (decision: PermissionDecision, label: string) => (
    <Button
      variant={decision === "allow" ? "primary" : "default"}
      size="sm"
      className="koe-inbox-answer-choice"
      data-decision={decision}
      disabled={disabled}
      onClick={() =>
        answer(card.requestId, { ref: page.ref, requestId: card.requestId, answer: { kind: "permission", granted: decision !== "deny" } }, () =>
          app.dispatcher.answerPermission(page.ref, card.requestId, decision),
        )
      }
    >
      {label}
    </Button>
  );
  return (
    <div
      className="koe-inbox-answer"
      data-prompt="permission"
      data-prompt-id={card.requestId}
      aria-busy={answered(card.requestId)}
    >
      <div className="koe-inbox-answer-subject">
        <span className="koe-inbox-answer-tool">{card.tool}</span>
        {message !== "" && message !== card.tool && <InboxAnswerCommand key={card.requestId} text={message} />}
      </div>
      <div className="koe-inbox-answer-buttons">
        {choice("deny", t("deny"))}
        {choice("allow", t("allow"))}
        {card.allowAlways && choice("allow_always", t("always"))}
      </div>
    </div>
  );
}

/** What the permission asks, in two lines, and all of it with «Ver más» when it does not fit: whoever approves it can read it whole. */
function InboxAnswerCommand({ text }: { text: string }) {
  const t = useText();
  const line = useRef<HTMLSpanElement>(null);
  const [expanded, setExpanded] = useState(false);
  const [overflows, setOverflows] = useState(false);
  useEffect(() => {
    const element = line.current;
    if (element === null || expanded) return undefined;
    const measure = () => setOverflows(element.scrollHeight > element.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [expanded, text]);
  return (
    <div className="koe-inbox-answer-detail">
      <span ref={line} className="koe-inbox-answer-command" data-expanded={expanded}>
        {text}
      </span>
      {(expanded || overflows) && (
        <Button variant="link" size="sm" icon={expanded ? "chevron.up" : "chevron.down"} data-action="toggle-command" aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {t(expanded ? "peer_message_show_less" : "peer_message_show_more")}
        </Button>
      )}
    </div>
  );
}

/** «Lo que te espera», the body of the sidebar's third list. */
export const waitingSlot: SlotContribution = slot("sidebar.inbox", { id: "waiting", order: 0, render: () => <WaitingView /> });
