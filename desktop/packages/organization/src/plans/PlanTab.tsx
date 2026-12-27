import { Button, Icon, IconButton, type IconName, Menu, MenuItem, Notice, Pill, Progress, ScreenHeader, Spinner, type Tint, engineText, useAppContext, useStateValue } from "@koe/shell";
import { type SessionRef, refKey } from "@koe/state";
import { type TextKey, type Translate, useText, useTexts } from "@koe/texts";
import { argString } from "@koecode/koewire";
import type { Plan, PlanStatus, PlanSummary } from "@koecode/koewire";
import { Fragment, type ReactNode, useEffect, useMemo, useRef, useState } from "react";
import { PLAN_GUIDE_PAGE } from "../common/guidePages";
import { useByWidth } from "../common/useNarrow";
import { problemText } from "../common/problems";
import type { PlanDetail } from "./PlanDetail";
import {
  type PlanControl,
  canArchiveOrDelete,
  diskNoticeText,
  holdsFolders,
  isOpen,
  pausedForDisk,
} from "./PlanFacts";
import { type PlanBusy, type PlanProblem, PlanTabModel, type PlanView, controlMethod } from "./PlanTabModel";
import { PlanStepAnswers } from "./PlanStepAnswers";
import { PlanStepPanel, WithStepPanel } from "./PlanStepPanel";
import { PlanStepTable, stepTableLayout } from "./PlanStepTable";
import { type StepNode, type StepTree, answersTo, stepPulse, stepTree } from "./PlanSteps";
import { headerAction, needsKoe, waitingCards } from "./PlanOverview";
import { ClampedGoal, PlanMoreData, StepPlanFacts, StepPulseLabels, WaitingCards } from "./PlanStepOverview";
import { stepReference } from "./planStepTexts";
import { ConfirmDialog, ProblemNotice, StatusBadge, planStatusTint, statusKey } from "./planPieces";
import "../common/organization.css";
import "./plans.css";

/**
 * The Plan tab of a session of a project (the Mac's `PlanTabView`): a card per
 * open plan when there are several and the closed ones in a menu, the header of the plan shown with its
 * controls and notices, and its steps. Plans are created by asking an agent:
 * there is no form here.
 */
export function PlanTab({ sessionRef }: { sessionRef: SessionRef }) {
  const app = useAppContext();
  const [model, setModel] = useState<PlanTabModel | null>(null);
  const key = refKey(sessionRef);
  useEffect(() => {
    const created = new PlanTabModel(app.client, app.dispatcher, sessionRef);
    setModel(created);
    return () => created.dispose();
    // `key` stands for `sessionRef`.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [app, key]);
  return model === null ? null : <PlanScreen model={model} sessionRef={sessionRef} />;
}

/** The Plan tab's header (the project screens' own): its symbol, «Plan» and the guide's page on plans. */
function PlanScreenHeader() {
  const t = useText();
  return <ScreenHeader icon="point.3.connected.trianglepath.dotted" title={t("project_tab_plan")} guidePage={PLAN_GUIDE_PAGE} />;
}

/** What asks to be confirmed first: aborting and deleting. */
type Confirming = { readonly kind: "abort" | "delete"; readonly plan: PlanSummary } | null;

function PlanScreen({ model, sessionRef }: { model: PlanTabModel; sessionRef: SessionRef }) {
  const t = useText();
  const app = useAppContext();
  const view = useStateValue(model.view);
  const problem = useStateValue(model.problem);
  const busy = useStateValue(model.busy);
  const unreviewed = useStateValue(model.unreviewed);
  const failed = useStateValue(model.loadFailed);
  const [confirming, setConfirming] = useState<Confirming>(null);
  const [openStep, setOpenStep] = useState<{ readonly planId: string; readonly stepId: string } | null>(null);
  // It outlives each step's detail, and with it what is being written to each.
  const answers = useMemo(() => new PlanStepAnswers(app.dispatcher, sessionRef.engineId), [app, sessionRef.engineId]);
  const can = (method: string) => view.connected && app.canCall(sessionRef.engineId, method);

  // Built once for the header and the table.
  const shown = view.detail?.plan;
  const tree = useMemo(() => (shown === undefined ? undefined : stepTree(shown)), [shown]);

  if (!view.loaded) {
    return (
      <div className="koe-plan" data-state="loading">
        <PlanScreenHeader />
        <div className="koe-plan-state">
          {failed ? (
            <>
              <span>{t("plan_load_failed")}</span>
              <Button size="sm" onClick={() => model.retryLoad()}>
                {t("retry")}
              </Button>
            </>
          ) : (
            <span>{t("loading")}</span>
          )}
        </div>
      </div>
    );
  }

  const selected = view.selected;
  if (selected === undefined) {
    // No plans, only how to get one: no buttons (apple/Shared/Views/Plans/PlanTabView.swift).
    return (
      <div className="koe-plan" data-state="empty">
        <PlanScreenHeader />
        <div className="koe-plan-placeholder">
          <Icon name="calendar.day.timeline.left" size={PLACEHOLDER_SYMBOL_SIZE} className="koe-plan-placeholder-symbol" />
          <p>{t("project_plans_placeholder")}</p>
        </div>
      </div>
    );
  }

  const detail = view.detail?.plan.id === selected.id ? view.detail : undefined;
  const stepOpen = openStep?.planId === selected.id ? openStep.stepId : null;
  const open = (stepId: string) => setOpenStep({ planId: selected.id, stepId });
  // Another plan is shown: the step open was of the one before.
  if (openStep !== null && openStep.planId !== selected.id) setOpenStep(null);
  return (
    // The page scrolls inside the tab, beside a step's detail, and its title and «Close» stay in view.
    <div className="koe-plan" data-state="ready" data-connected={view.connected}>
      <WithStepPanel
        panel={
          stepOpen !== null && detail !== undefined && tree !== undefined ? (
            <PlanStepPanel
              key={stepOpen}
              engineId={sessionRef.engineId}
              plan={detail.plan}
              tree={tree}
              stepId={stepOpen}
              answers={answers}
              connected={view.connected}
              can={can}
              onClose={() => setOpenStep(null)}
            />
          ) : null
        }
      >
        <PlanScreenHeader />
        {view.plans.length > 1 && <PlanStrip view={view} current={selected} onSelect={(id) => model.select(id)} />}
        {problem !== null && <ProblemBanner problem={problem} onClose={() => model.dismissProblem()} />}
        <PlanHeader
          summary={selected}
          detail={detail}
          tree={tree}
          view={view}
          busy={busy}
          can={can}
          onControl={(control) => {
            if (control === "abort") setConfirming({ kind: "abort", plan: selected });
            else void model.control(selected.id, control);
          }}
          onArchive={() => void model.archive(selected.id)}
          onDelete={() => setConfirming({ kind: "delete", plan: selected })}
          onOpenStep={open}
          unreviewed={
            unreviewed === selected.id && detail !== undefined ? (
              <UnreviewedNotice
                steps={tree?.nodes.filter((node) => node.unreviewed) ?? []}
                busy={busy?.planId === selected.id}
                onCancel={() => model.dismissUnreviewed()}
                onAccept={() => void model.control(selected.id, "integrate", { acceptUnreviewed: true })}
              />
            ) : null
          }
        />
        {detail === undefined || tree === undefined ? (
          <p className="koe-plan-muted">{t("loading")}</p>
        ) : (
          <Fragment key={detail.plan.id}>
            <PlanStepsSection engineId={sessionRef.engineId} plan={detail.plan} tree={tree} selected={stepOpen} onOpen={open} />
            <PlanMoreData plan={detail.plan} />
          </Fragment>
        )}
      </WithStepPanel>
      {confirming !== null && (
        <ConfirmDialog
          message={t(confirming.kind === "abort" ? "plan_abort_confirm" : "plan_delete_confirm", confirming.plan.title)}
          action={t(confirming.kind === "abort" ? "plan_abort" : "delete")}
          onCancel={() => setConfirming(null)}
          onConfirm={() => {
            const { kind, plan } = confirming;
            setConfirming(null);
            if (kind === "abort") void model.control(plan.id, "abort");
            else void model.delete(plan.id);
          }}
        />
      )}
    </div>
  );
}

/** The empty state's symbol, `.font(.system(size: 28))` (apple/Shared/Views/Plans/PlanTabView.swift). */
const PLACEHOLDER_SYMBOL_SIZE = 28;

// ------------------------------------------------------------------------------------------------ strip

/**
 * Every open plan at a glance (the Mac's `planStrip`), the one most in need of the user first; a closed plan
 * being looked at gets a card too. The closed ones are a menu away.
 */
function PlanStrip({ view, current, onSelect }: { view: PlanView; current: PlanSummary; onSelect: (id: string) => void }) {
  const t = useText();
  const shown = isOpen(current.status) ? view.open : [...view.open, current];
  const title = view.open.length === 0 ? t("plan_no_open_plans") : t("plan_open_plans", view.open.length);
  return (
    <div className="koe-plan-strip">
      <div className="koe-plan-strip-header">
        <span className="koe-plan-strip-title">{title}</span>
        <span className="koe-plan-spacer" />
        {view.closed.length > 0 && <ClosedPlansMenu closed={view.closed} current={current} onSelect={onSelect} />}
      </div>
      <div className="koe-plan-cards" role="group" aria-label={title}>
        {shown.map((plan) => (
          <PlanCard key={plan.id} plan={plan} detail={view.details.get(plan.id)} selected={plan.id === current.id} onSelect={() => onSelect(plan.id)} />
        ))}
      </div>
    </div>
  );
}

/** One plan in the strip: what it is, how far it got and whether it needs someone (the Mac's `PlanCard`). */
function PlanCard({ plan, detail, selected, onSelect }: { plan: PlanSummary; detail: PlanDetail | undefined; selected: boolean; onSelect: () => void }) {
  const t = useText();
  const progress = cardProgress(t, plan, detail?.plan);
  const { done, total } = progress;
  const forKoe = detail !== undefined && needsKoe(detail.plan);
  return (
    <button type="button" className="koe-plan-card" data-plan-id={plan.id} data-status={plan.status} aria-pressed={selected} onClick={onSelect}>
      <span className="koe-plan-card-title-row">
        <span className="koe-plan-card-title">{plan.title}</span>
        <StatusBadge status={plan.status} forKoe={forKoe} />
      </span>
      {total > 0 && done !== undefined && (
        <span className="koe-plan-card-progress">
          <Progress className="koe-plan-card-bar" value={done} total={total} tint={progressTint(plan.status, forKoe)} data-drafting={plan.status === "drafting"} />
          <span className="koe-plan-card-count">{t("plan_card_progress", done, total)}</span>
        </span>
      )}
      <span className="koe-plan-card-foot">{progress.foot}</span>
    </button>
  );
}

/** How far a card's plan is, in its steps, and its last line: what needs someone or, when all is quiet, the same in words. */
function cardProgress(t: Translate, summary: PlanSummary, plan: Plan | undefined): { readonly done: number | undefined; readonly total: number; readonly foot: ReactNode } {
  const pulse = plan === undefined ? undefined : stepPulse(stepTree(plan));
  const done = pulse?.done ?? summary.doneStepCount ?? 0;
  const total = pulse?.total ?? summary.stepCount ?? 0;
  const acts = pulse !== undefined && (pulse.waiting > 0 || pulse.working > 0);
  return { done, total, foot: acts ? <StepPulseLabels pulse={pulse} /> : t("plan_steps_progress", done, total) };
}

/** «Cerrados (N)»: the closed plans with their status; the one shown is checked. */
function ClosedPlansMenu({ closed, current, onSelect }: { closed: readonly PlanSummary[]; current: PlanSummary; onSelect: (id: string) => void }) {
  const t = useText();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement | null>(null);
  return (
    <>
      <Button ref={trigger} variant="plain" size="sm" icon="archivebox" data-action="closed-plans" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)}>
        {t("plan_closed_plans_count", closed.length)}
      </Button>
      <Menu open={open} onClose={() => setOpen(false)} anchor={trigger} label={t("plan_closed_plans")} data-menu="closed-plans">
        {closed.map((plan) => (
          <MenuItem
            key={plan.id}
            label={t("plan_closed_item", plan.title, t(statusKey(plan.status)))}
            checked={plan.id === current.id}
            data={{ "data-plan-id": plan.id }}
            onSelect={() => onSelect(plan.id)}
          />
        ))}
      </Menu>
    </>
  );
}

// ----------------------------------------------------------------------------------------------- header

function PlanHeader(props: {
  summary: PlanSummary;
  detail: PlanDetail | undefined;
  /** Its steps, in a plan made of them that has come. */
  tree: StepTree | undefined;
  view: PlanView;
  busy: PlanBusy | null;
  can: (method: string) => boolean;
  onControl: (control: PlanControl) => void;
  onArchive: () => void;
  onDelete: () => void;
  onOpenStep: (stepId: string) => void;
  /** What it asks before integrating a plan with changes no review covers, while it asks for it. */
  unreviewed: ReactNode;
}) {
  const { summary, detail, tree, view, busy, can, onControl, onArchive, onDelete, onOpenStep, unreviewed } = props;
  const t = useText();
  const frame = useRef<HTMLElement>(null);
  const layout = useByWidth(frame, stepTableLayout);
  const plan = detail?.plan;
  const status = plan?.status ?? summary.status;
  const forKoe = plan !== undefined && needsKoe(plan);
  const waiting = busy !== null && busy.planId === summary.id ? busy.control : null;
  // A plan made of steps has one action beside its status, and aborting it is in «⋯».
  const action = headerAction(status, plan === undefined ? undefined : answersTo(plan));
  const controls = (action === undefined ? [] : [action]).filter((control) => can(controlMethod(control).name));
  const control = (kind: PlanControl) => {
    const issue = kind === "start" && detail !== undefined ? launchIssue(t, detail) : undefined;
    return (
      <Button
        key={kind}
        size="sm"
        variant={CONTROL_VARIANTS[kind]}
        {...iconOf(kind)}
        data-control={kind}
        disabled={waiting !== null || issue !== undefined}
        title={issue ?? (kind === "integrate" ? t("plan_integrate_help") : undefined)}
        onClick={() => onControl(kind)}
      >
        {t(CONTROL_TEXTS[kind])}
      </Button>
    );
  };
  // Over its table in the narrow layout, its state and its action go on a line of their own, under the title.
  const narrow = layout === "narrow";
  const state = (
    <>
      <StatusBadge status={status} forKoe={forKoe} />
      {plan?.unreviewed === true && (
        <Pill tint="orange" title={t("plan_unreviewed_help")} data-unreviewed="">
          {t("plan_unreviewed")}
        </Pill>
      )}
    </>
  );
  const actions = (
    <>
      {waiting !== null && (
        <Spinner className="koe-plan-busy" label={t("plan_control_busy")} />
      )}
      {controls.map(control)}
    </>
  );
  return (
    <header ref={frame} className="koe-plan-header" data-status={status} data-layout={layout}>
      <div className="koe-plan-title-row">
        <h2 className="koe-plan-title">{plan?.title ?? summary.title}</h2>
        {!narrow && state}
        <span className="koe-plan-spacer" />
        {!narrow && actions}
        <PlanActionsMenu status={status} can={can} onArchive={onArchive} onDelete={onDelete} {...(holdsFolders(status) && can(controlMethod("abort").name) ? { onAbort: () => onControl("abort") } : {})} />
      </div>
      {narrow && (
        <div className="koe-plan-state-row">
          {state}
          <span className="koe-plan-spacer" />
          {actions}
        </div>
      )}
      {plan !== undefined && plan.goal.trim() !== "" && <ClampedGoal key={plan.id} text={plan.goal} />}
      {plan !== undefined && tree !== undefined && (
        <>
          <StepPlanFacts plan={plan} tree={tree} tint={progressTint(status, forKoe)} />
          <WaitingCards plan={plan} cards={waitingCards(plan, tree)} integrate={can(controlMethod("integrate").name) ? control("integrate") : null} onOpen={onOpenStep} />
          {unreviewed}
        </>
      )}
      {detail !== undefined && <PlanNotices detail={detail} onBattery={view.onBattery} />}
    </header>
  );
}

/** Start and Integrate are the prominent buttons, Abort the destructive one (PlanTabView.swift). */
const CONTROL_VARIANTS: Readonly<Record<PlanControl, "primary" | "destructive" | "default">> = {
  start: "primary",
  pause: "default",
  resume: "default",
  abort: "destructive",
  integrate: "primary",
};

const CONTROL_ICONS: Readonly<Partial<Record<PlanControl, IconName>>> = {
  start: "play.fill",
  pause: "pause.fill",
  resume: "play.fill",
  integrate: "arrow.triangle.merge",
};

/** The `icon` prop of a control's button, when it has one. */
function iconOf(control: PlanControl): { icon?: IconName } {
  const icon = CONTROL_ICONS[control];
  return icon === undefined ? {} : { icon };
}

/** A plan's progress in its status colour, or secondary while it is defined (PlanTabView.swift). */
function progressTint(status: PlanStatus, forKoe = false): Tint {
  return status === "drafting" ? "var(--koe-text-secondary)" : planStatusTint(status, forKoe);
}

const CONTROL_TEXTS: Readonly<Record<PlanControl, TextKey>> = {
  start: "plan_start",
  pause: "plan_pause",
  resume: "plan_resume",
  abort: "plan_abort",
  integrate: "plan_integrate",
};

/** Why the plan cannot launch yet (the Mac's blocking reason); undefined when it can. */
function launchIssue(t: Translate, detail: PlanDetail): string | undefined {
  const plan = detail.plan;
  if ((plan.steps ?? []).length === 0) return t("plan_no_steps_to_launch");
  const blocking = detail.overlaps.find((overlap) => holdsFolders(overlap.status));
  return blocking === undefined ? undefined : t("plan_overlap_blocks_start", blocking.title, t(statusKey(blocking.status)), blocking.folders.join(", "));
}

/**
 * «…»: archive (not an archived plan) and delete, both waiting while the plan runs or is paused, after aborting it
 * where the header does not have it (`onAbort`).
 */
function PlanActionsMenu({ status, can, onAbort, onArchive, onDelete }: { status: PlanStatus; can: (method: string) => boolean; onAbort?: () => void; onArchive: () => void; onDelete: () => void }) {
  const t = useText();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement | null>(null);
  const archivable = status !== "archived" && can("plan.archive");
  const deletable = can("plan.delete");
  if (onAbort === undefined && !archivable && !deletable) return null;
  const allowed = canArchiveOrDelete(status);
  return (
    <>
      {/* The shared menu does not open without an enabled item: while the plan runs or is paused, its button is dimmed. */}
      <IconButton ref={trigger} icon="ellipsis.circle" label={t("project_more")} data-action="plan-actions" aria-haspopup="menu" aria-expanded={open} disabled={!allowed && onAbort === undefined} onClick={() => setOpen(!open)} />
      <Menu open={open} onClose={() => setOpen(false)} anchor={trigger} label={t("project_more")} data-menu="plan-actions">
        {onAbort !== undefined && <MenuItem label={t("plan_abort")} icon="stop.circle" destructive data={{ "data-action": "abort" }} onSelect={onAbort} />}
        {archivable && <MenuItem label={t("plan_archive")} icon="archivebox" disabled={!allowed} data={{ "data-action": "archive" }} onSelect={onArchive} />}
        {deletable && <MenuItem label={t("plan_delete")} icon="trash" destructive disabled={!allowed} data={{ "data-action": "delete" }} onSelect={onDelete} />}
      </Menu>
    </>
  );
}

/** The steps that left changes no review covers, before the person integrates the plan all the same: nothing is integrated until then. */
function UnreviewedNotice({ steps, busy, onCancel, onAccept }: { steps: readonly StepNode[]; busy: boolean; onCancel: () => void; onAccept: () => void }) {
  const t = useText();
  const { language } = useTexts();
  return (
    <Notice
      tone="warning"
      data-notice="unreviewed"
      title={t("plan_integrate_unreviewed_title")}
      actions={
        <>
          <Button size="sm" data-action="cancel-integrate" disabled={busy} onClick={onCancel}>
            {t("cancel")}
          </Button>
          <Button variant="link" size="sm" data-action="integrate-unreviewed" disabled={busy} onClick={onAccept}>
            {t("plan_integrate_unreviewed_accept")}
          </Button>
        </>
      }
    >
      {/* An engine may mark the plan and not tell which steps. */}
      {steps.length === 0 ? (
        t("plan_unreviewed_help")
      ) : (
        <>
          {t("plan_unreviewed_steps")}
          <ul className="koe-plan-unreviewed-steps">
            {steps.map((node) => (
              <li key={node.step.id}>{stepReference(node.step, language)}</li>
            ))}
          </ul>
        </>
      )}
    </Notice>
  );
}

/**
 * Only what can still change something (the Mac's `notices`): a plan being defined cannot launch over a
 * launched one; an open one may conflict with a completed one at integration; a launched one waits for disk or
 * was paused for lack of it; a launched one on a machine on battery stops if it sleeps.
 */
function PlanNotices({ detail, onBattery }: { detail: PlanDetail; onBattery: boolean }) {
  const t = useText();
  const plan = detail.plan;
  const { language } = useTexts();
  const notices: { key: string; kind: string; icon: "lock" | "arrow.triangle.merge" | "battery.50" | "internaldrive" | "exclamationmark.triangle"; text: string }[] = [];
  if (isOpen(plan.status)) {
    if (plan.status === "drafting") {
      for (const overlap of detail.overlaps.filter((item) => holdsFolders(item.status))) {
        notices.push({ key: `blocks:${overlap.planId}`, kind: "overlap", icon: "lock", text: t("plan_overlap_blocks_start", overlap.title, t(statusKey(overlap.status)), overlap.folders.join(", ")) });
      }
    }
    for (const overlap of detail.overlaps.filter((item) => item.status === "completed")) {
      notices.push({ key: `unintegrated:${overlap.planId}`, kind: "overlap", icon: "arrow.triangle.merge", text: t("plan_overlap_unintegrated", overlap.title, overlap.folders.join(", ")) });
    }
  }
  for (const hold of plan.run?.holds ?? []) {
    const text = hold.cause === "network" && hold.retryAt !== undefined
      ? t("plan_hold_network", argString(hold.text, "agent") ?? hold.agent,
          new Intl.DateTimeFormat(language, { timeStyle: "short" }).format(hold.retryAt))
      : engineText(hold.text, language);
    notices.push({ key: `hold:${hold.agent}`, kind: "hold", icon: "exclamationmark.triangle", text });
  }
  // The disk: a ready step waiting for another build to end, or the plan paused because not even one fits.
  const disk = plan.run?.disk;
  const needBytes = disk?.needBytes;
  if (disk !== undefined && needBytes !== undefined) {
    if (disk.waiting === true && (plan.status === "running" || plan.status === "needs_attention")) {
      notices.push({ key: "disk", kind: "disk_waiting", icon: "internaldrive", text: diskNoticeText("disk_waiting", { ...disk, needBytes }, t, language) });
    } else if (pausedForDisk(plan.status, disk)) {
      notices.push({ key: "disk", kind: "disk_paused", icon: "exclamationmark.triangle", text: diskNoticeText("disk_paused", { ...disk, needBytes }, t, language) });
    }
  }
  if ((plan.status === "running" || plan.status === "needs_attention") && onBattery) notices.push({ key: "battery", kind: "battery", icon: "battery.50", text: t("plan_on_battery_engine") });
  if (notices.length === 0) return null;
  return (
    <div className="koe-plan-notices">
      {notices.map((notice) => (
        <Notice key={notice.key} tone="warning" icon={notice.icon} data-notice={notice.kind}>
          {notice.text}
        </Notice>
      ))}
    </div>
  );
}

// ------------------------------------------------------------------------------------------------ steps

/** The steps of a plan made of them; one that is still empty says how it gets them. */
function PlanStepsSection({ engineId, plan, tree, selected, onOpen }: { engineId: string; plan: Plan; tree: StepTree; selected: string | null; onOpen: (stepId: string) => void }) {
  const t = useText();
  if (tree.nodes.length === 0) return <p className="koe-plan-muted koe-plan-empty-table">{t("plan_no_steps")}</p>;
  return <PlanStepTable engineId={engineId} plan={plan} tree={tree} selected={selected} onOpen={onOpen} />;
}

function ProblemBanner({ problem, onClose }: { problem: PlanProblem; onClose: () => void }) {
  const t = useText();
  const texts = useTexts();
  const blocking = problem.blocking;
  const text =
    blocking === undefined ? problemText(texts, problem.problem) : t("plan_overlap_blocks_start", blocking.title, t(statusKey(blocking.status)), blocking.folders.join(", "));
  return <ProblemNotice text={text} onClose={onClose} />;
}
