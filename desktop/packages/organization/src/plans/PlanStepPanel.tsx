/*
 * The detail of a step (the Mac's `PlanStepDetailView.swift` and `PlanStopViews.swift`), from top to bottom: what it is
 * and where, its facts, its stop and the answers to it, what followed a review that did not pass, its contract, verdict,
 * handoff and brief in tabs, and what it spent. A panel beside the table or, where there is no room for both, over the
 * tab. The step's state and its stop are the plan's; the rest is read with `plan.step` (useStepReading.ts). Nothing of
 * the step is edited here: the only things sent are the answer to its stop and giving it up (PlanStepAnswers.ts).
 */
import { AGENT_CATALOG, agentCatalogs, shownAgent } from "@koe/sessions";
import { Button, Icon, IconButton, type IconName, KoeFox, Menu, MenuItem, Notice, Pill, Segmented, Spinner, TextArea, engineText, useHeldList, useStateValue } from "@koe/shell";
import { useText, useTexts } from "@koe/texts";
import { type Plan, type PlanContract, type PlanFindingKind, type PlanHandoff, type PlanStep, type PlanStepVerdict, type PlanStop, RpcMethods } from "@koecode/koewire";
import { type ReactNode, useRef, useState } from "react";
import { Markdown } from "../common/Markdown";
import { problemText } from "../common/problems";
import { useByWidth } from "../common/useNarrow";
import { holdsFolders } from "./PlanFacts";
import { EMPTY_FORM, type PlanStepAnswers, canSend, canSkipNow, canWrite, isWriting, offerOf } from "./PlanStepAnswers";
import { type StepTab, criteriaMet, criteriaToRead, findingsByKind, offersSkip, reviewSequel, stepAbsence, stepAfterContract, stepPath, stepTabs, stepTimes } from "./PlanStepDetail";
import { PlanDataRows } from "./PlanStepOverview";
import { stepAgent, stepDuration } from "./PlanStepRows";
import { StepAgentIcon } from "./PlanStepTable";
import { type StepNode, type StepTree, type StepType, approvesContract, stepTitle } from "./PlanSteps";
import { ConfirmDialog, ProblemNotice, useNow } from "./planPieces";
import {
  absenceText,
  addedByText,
  approvalText,
  counted,
  detailTitle,
  findingKindText,
  momentText,
  plainAnswerText,
  sequelText,
  spendRows,
  stepAgentText,
  stepBadge,
  stepReference,
  stepTabText,
  stopReasonText,
  verdictPieces,
} from "./planStepTexts";
import { type StepReading, useStepReading } from "./useStepReading";
import "./planStepPanel.css";

/** The panel's width, and what the page keeps beside it: under that the table's titles have no room. */
const PANEL_PX = 360;
const PAGE_MIN_PX = 420;

/** Where the detail opens in a tab `width` px wide: beside the page, or over it. One not measured yet is wide. */
export function panelPlacement(width: number): "beside" | "over" {
  return width === 0 || width >= PAGE_MIN_PX + PANEL_PX ? "beside" : "over";
}

/** The tab's page and, when a step is open, its detail (`panel`) where there is room for it. */
export function WithStepPanel({ panel, children }: { panel: ReactNode; children: ReactNode }) {
  const frame = useRef<HTMLDivElement>(null);
  const placement = useByWidth(frame, panelPlacement);
  const covered = panel !== null && placement === "over";
  return (
    <div ref={frame} className="koe-plan-split" data-panel={panel === null ? undefined : placement}>
      <div className="koe-plan-page" inert={covered}>
        {children}
      </div>
      {panel}
    </div>
  );
}

/** How often the times of the detail are written again. */
const TIMES_EVERY_MS = 30_000;

/** The px size of a fact's symbol in callout text. */
const FACT_ICON_SIZE = 13;

const TYPE_ICONS: Readonly<Partial<Record<string, IconName>>> = {
  contract: "list.bullet.clipboard",
  build: "hammer",
  review: "checkmark.seal",
  fix: "arrow.triangle.2.circlepath",
  planner: "text.badge.plus",
  parallel: "rectangle.split.3x1",
  block: "square.stack",
};

const typeIcon = (type: StepType): IconName => TYPE_ICONS[type] ?? "wrench";

interface PanelProps {
  readonly engineId: string;
  readonly plan: Plan;
  readonly tree: StepTree;
  readonly stepId: string;
  readonly answers: PlanStepAnswers;
  readonly connected: boolean;
  readonly can: (method: string) => boolean;
  readonly onClose: () => void;
}

/** The detail of the step `stepId`; mounted anew for each step, whose tab and reading are its own. */
export function PlanStepPanel(props: PanelProps) {
  const { tree, stepId, onClose } = props;
  const t = useText();
  const node = tree.node(stepId);
  return (
    <aside
      className="koe-plan-step-panel"
      aria-label={node === undefined ? t("plan_step_gone") : detailTitle(t, node)}
      onKeyDown={(event) => {
        // Not what a menu or a dialog of it, which are elsewhere in the page, closes with the same key.
        if (event.key === "Escape" && !event.defaultPrevented && event.currentTarget.contains(event.target as Node)) onClose();
      }}
    >
      <div className="koe-plan-step-panel-bar">
        {node !== undefined && (
          <span className="koe-plan-step-panel-kind">
            <Icon name={typeIcon(node.type)} size={FACT_ICON_SIZE} />
            {detailTitle(t, node)}
          </span>
        )}
        <span className="koe-plan-spacer" />
        {node !== undefined && <StepMenu {...props} node={node} />}
        <IconButton icon="xmark" size="sm" label={t("close")} data-action="close-step" onClick={onClose} />
      </div>
      {node === undefined ? <p className="koe-plan-muted koe-plan-step-gone">{t("plan_step_gone")}</p> : <StepPage {...props} node={node} />}
    </aside>
  );
}

/** What is seldom done to a step, and final: giving it up, after confirming it. Nothing when the plan cannot go on without it. */
function StepMenu({ plan, node, answers, can }: PanelProps & { node: StepNode }) {
  const t = useText();
  const trigger = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const form = useStateValue(answers.forms).get(node.step.id) ?? EMPTY_FORM;
  if (!offersSkip(node, holdsFolders(plan.status)) || !can(RpcMethods.PlanSkipStep.name)) return null;
  return (
    <>
      <IconButton ref={trigger} icon="ellipsis" size="sm" label={t("project_more")} data-action="step-actions" aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)} />
      <Menu open={open} onClose={() => setOpen(false)} anchor={trigger} label={t("project_more")} data-menu="step-actions">
        <MenuItem label={t("plan_step_skip")} icon="forward.end" destructive disabled={!canSkipNow(form, node.step)} data={{ "data-action": "skip-step" }} onSelect={() => setConfirming(true)} />
      </Menu>
      {confirming && (
        <ConfirmDialog
          message={t("plan_step_skip_title", node.step.number)}
          detail={t("plan_step_skip_message")}
          action={t("plan_step_skip")}
          onCancel={() => setConfirming(false)}
          onConfirm={() => {
            setConfirming(false);
            void answers.skip(plan.id, node.step);
          }}
        />
      )}
    </>
  );
}

function StepPage({ engineId, plan, tree, node, answers, connected, can }: PanelProps & { node: StepNode }) {
  const texts = useTexts();
  const { t, language } = texts;
  const { step } = node;
  const [reading, readAgain] = useStepReading(engineId, plan.id, step.id, tree, connected);
  const problem = useStateValue(answers.problem);
  const read = reading.kind === "read" ? reading : undefined;
  const sequel = reviewSequel(tree, step, read?.nextVerdict);
  const path = stepPath(tree, node);
  return (
    <div className="koe-plan-step-page">
      <div className="koe-plan-step-heading">
        <h3 className="koe-plan-step-panel-title">{stepTitle(step, language)}</h3>
        {path.length > 0 && <span className="koe-plan-step-path">{path.map((holder) => stepTitle(holder, language)).join(" · ")}</span>}
        <StepFacts engineId={engineId} plan={plan} tree={tree} node={node} />
      </div>
      {problem?.stepId === step.id && <ProblemNotice text={problemText(texts, problem.problem)} onClose={() => answers.dismissProblem()} />}
      {step.stop !== undefined && <StopBox plan={plan} tree={tree} node={node} stop={step.stop} contract={read?.contract} answers={answers} canAnswer={can(RpcMethods.PlanAnswerStep.name)} />}
      {/* Its label says «En pausa»: it is the plan that is, and it says how it goes on. */}
      {node.state === "paused" && <p className="koe-plan-step-box koe-plan-muted">{t("plan_step_on_hold", t("plan_resume"))}</p>}
      {sequel !== undefined && (
        <p className="koe-plan-step-box" data-sequel={sequel.passed ? "passed" : "going"}>
          <Icon name="arrow.triangle.2.circlepath" size={FACT_ICON_SIZE} />
          <span>{sequelText(t, sequel)}</span>
        </p>
      )}
      <StepReader tree={tree} node={node} reading={reading} onRetry={readAgain} />
      <StepSpend node={node} engineId={engineId} />
    </div>
  );
}

/** Its label, its time, its round, who did it and who added it. */
function StepFacts({ engineId, plan, tree, node }: { engineId: string; plan: Plan; tree: StepTree; node: StepNode }) {
  const t = useText();
  const { language } = useTexts();
  const now = useNow(holdsFolders(plan.status) ? TIMES_EVERY_MS : null);
  const catalog = useHeldList(engineId, agentCatalogs, AGENT_CATALOG);
  const { step } = node;
  const badge = stepBadge(t, node);
  const { spent, waiting } = stepTimes(node, now);
  const dates = [
    ...(step.startedAt === undefined ? [] : [t("plan_step_started", momentText(language, step.startedAt, now))]),
    ...(step.finishedAt === undefined ? [] : [t("plan_step_finished", momentText(language, step.finishedAt, now))]),
  ].join(" · ");
  const round = node.type === "review" ? step.metrics?.round : undefined;
  const agent = stepAgent(node, catalog);
  const shown = agent?.id === undefined ? undefined : shownAgent(agent.id, catalog);
  const agentName = shown && (shown.name ?? t(shown.nameKey ?? "agent"));
  const addedBy = addedByText(t, step, tree);
  return (
    <div className="koe-plan-step-facts">
      <Pill tint={badge.tint} data-step-badge="" data-ready-reason={step.readyReason}>
        {badge.text}
      </Pill>
      {spent !== undefined ? (
        <span className="koe-plan-total" data-fact="elapsed" title={dates}>
          <Icon name="clock" size={FACT_ICON_SIZE} />
          {t(spent.says === "took" ? "plan_elapsed_took" : "plan_elapsed_going", stepDuration(t, spent.ms))}
        </span>
      ) : (
        step.skippedAt !== undefined && (
          <span className="koe-plan-total" data-fact="elapsed">
            <Icon name="clock" size={FACT_ICON_SIZE} />
            {t("plan_step_skipped_at", momentText(language, step.skippedAt, now))}
          </span>
        )
      )}
      {waiting !== undefined && (
        <span className={node.waitsFor === "person" ? "koe-plan-waits" : undefined} data-fact="waiting">
          {t("plan_waiting_since", stepDuration(t, waiting))}
        </span>
      )}
      {round !== undefined && (
        <span className="koe-plan-total" data-fact="round">
          <Icon name="arrow.triangle.2.circlepath" size={FACT_ICON_SIZE} />
          {t("plan_step_round", round)}
        </span>
      )}
      {agent !== undefined && (
        <span className="koe-plan-total" data-fact="agent">
          <StepAgentIcon catalog={catalog} agent={agent} size={14} />
          {stepAgentText(t, agent, agentName)}
        </span>
      )}
      {addedBy !== undefined && (
        <span className="koe-plan-total" data-fact="added-by">
          <Icon name="text.badge.plus" size={FACT_ICON_SIZE} />
          {addedBy}
        </span>
      )}
    </div>
  );
}

// --------------------------------------------------------------------------------------------- its stop

/** What the step waits for and why, with its answers. Orange when it waits for the person; grey, with the fox, when for Koe. */
function StopBox(props: { plan: Plan; tree: StepTree; node: StepNode; stop: PlanStop; contract: PlanContract | undefined; answers: PlanStepAnswers; canAnswer: boolean }) {
  const { plan, tree, node, stop, contract, answers, canAnswer } = props;
  const t = useText();
  const { language } = useTexts();
  const asks = approvesContract(stop);
  const next = stepAfterContract(tree, node.step);
  // A contract is asked about, with what approving it does, once it is read; anything else is said in the engine's words.
  const says = !asks ? engineText(stop.text, language) : contract === undefined ? undefined : approvalText(t, stop, contract.criteria.length, next === undefined ? undefined : stepTitle(next, language));
  return (
    <section className="koe-plan-stop" data-waits={node.waitsFor} aria-label={asks ? t("plan_step_approve_question") : stopReasonText(t, stop)}>
      <span className="koe-plan-stop-title">
        {node.waitsFor === "koe" ? <KoeFox still className="koe-plan-step-fox" /> : <Icon name="pause.circle.fill" size={16} />}
        {asks ? t("plan_step_approve_question") : stopReasonText(t, stop)}
      </span>
      {says !== undefined && <p className="koe-plan-stop-says">{says}</p>}
      {canAnswer && <StopAnswers plan={plan} node={node} stop={stop} contract={contract} answers={answers} />}
    </section>
  );
}

/**
 * The buttons of a stop or, once the one that takes a text is pressed, the field to write it in. A button is enabled
 * when it sends something now: none is while an answer is on its way, once the engine took one, or before a contract
 * is shown.
 */
function StopAnswers({ plan, node, stop, contract, answers }: { plan: Plan; node: StepNode; stop: PlanStop; contract: PlanContract | undefined; answers: PlanStepAnswers }) {
  const t = useText();
  const { step } = node;
  const form = useStateValue(answers.forms).get(step.id) ?? EMPTY_FORM;
  const { plain, text } = offerOf(stop);
  if (plain === undefined && !text) return null;
  const asks = approvesContract(stop);
  const busy = form.inFlight && <Spinner />;
  const send = (answer: "as_is" | "text") => void answers.answer(plan.id, step, answer, contract);

  if (isWriting(form, stop)) {
    const hint = t(asks ? "plan_step_contract_placeholder" : "plan_step_answer_placeholder");
    return (
      <div className="koe-plan-stop-form">
        {/* Opened to write in it. */}
        <TextArea autoFocus rows={4} value={form.draft} placeholder={hint} aria-label={hint} disabled={form.inFlight} onChange={(draft) => answers.draft(step.id, draft)} />
        <span className="koe-plan-muted koe-plan-stop-hint">{t(asks ? "plan_step_changes_hint" : "plan_step_answer_hint")}</span>
        <div className="koe-plan-stop-buttons">
          <Button variant="primary" data-answer="text" disabled={!canSend(form, "text", stop, contract)} onClick={() => send("text")}>
            {t(asks ? "plan_step_send_changes" : "plan_answer_send")}
          </Button>
          <Button data-answer="cancel" disabled={form.inFlight} onClick={() => answers.stopWriting(step.id)}>
            {t("cancel")}
          </Button>
          {busy}
        </div>
      </div>
    );
  }
  // What a person is asked is answered with a text first; the rest goes on with a click.
  const textFirst = plain === undefined || plain === "retry_unanswered";
  const plainButton = plain !== undefined && (
    <Button key="plain" variant={textFirst ? "default" : "primary"} {...(textFirst || plain === "retry" ? {} : { icon: "checkmark" as const })} data-answer="as_is" disabled={!canSend(form, "as_is", stop, contract)} onClick={() => send("as_is")}>
      {plainAnswerText(t, plain)}
    </Button>
  );
  const textButton = text && (
    <Button key="text" variant={textFirst ? "primary" : "default"} data-answer="write" disabled={!canWrite(form, stop, contract)} onClick={() => answers.write(step, contract)}>
      {t(asks ? "plan_step_request_changes" : "plan_step_card_answer")}
    </Button>
  );
  return (
    <div className="koe-plan-stop-buttons">
      {textFirst ? [textButton, plainButton] : [plainButton, textButton]}
      {busy}
    </div>
  );
}

// ---------------------------------------------------------------------------------------- what there is to read

function StepReader({ tree, node, reading, onRetry }: { tree: StepTree; node: StepNode; reading: StepReading; onRetry: () => void }) {
  const texts = useTexts();
  const { t } = texts;
  const tabs = stepTabs(node);
  const [chosen, setChosen] = useState<StepTab | null>(null);
  const tab = chosen !== null && tabs.includes(chosen) ? chosen : tabs[0]!;
  const contract = reading.kind === "read" ? reading.contract : undefined;
  return (
    <div className="koe-plan-step-reader">
      {tabs.length > 1 && (
        <Segmented
          size="sm"
          aria-label={detailTitle(t, node)}
          value={tab}
          onChange={setChosen}
          items={tabs.map((value) => ({ value, label: stepTabText(t, value, contract), attributes: { "data-tab": value } }))}
        />
      )}
      {reading.kind === "failed" ? (
        <Notice
          tone="warning"
          data-notice="step-failed"
          title={t("plan_step_load_failed")}
          actions={
            <Button size="sm" data-action="read-step" onClick={onRetry}>
              {t("retry")}
            </Button>
          }
        >
          {problemText(texts, reading.problem)}
        </Notice>
      ) : reading.kind === "reading" ? (
        <span className="koe-plan-muted" data-state="reading">
          {t("loading")}
        </span>
      ) : (
        <div data-reads={tab}>
          <TabContent tab={tab} tree={tree} node={node} step={reading.step} contract={contract} />
        </div>
      )}
    </div>
  );
}

function TabContent({ tab, tree, node, step, contract }: { tab: StepTab; tree: StepTree; node: StepNode; step: PlanStep; contract: PlanContract | undefined }) {
  const t = useText();
  const absence = <p className="koe-plan-muted">{absenceText(t, stepAbsence(node), tab)}</p>;
  switch (tab) {
    case "contract":
      return contract === undefined || contract.criteria.length === 0 ? absence : <Criteria contract={contract} />;
    case "verdict":
      return step.verdict === undefined ? absence : <Verdict verdict={step.verdict} contract={contract} />;
    case "handoff":
      return step.handoff === undefined ? absence : <Handoff handoff={step.handoff} />;
    case "brief":
      return <Brief step={step} tree={tree} absence={absence} />;
  }
}

/** A part of what is read: its symbol and its title, and what it says. */
function Part({ icon, title, tint, children }: { icon: IconName; title: string; tint?: "red"; children: ReactNode }) {
  return (
    <section className="koe-plan-part" aria-label={title}>
      <h4 className="koe-plan-part-title" data-tint={tint}>
        <Icon name={icon} size={FACT_ICON_SIZE} />
        {title}
      </h4>
      {children}
    </section>
  );
}

/** The criteria of a contract, each with how it is checked. */
function Criteria({ contract }: { contract: PlanContract }) {
  const t = useText();
  return (
    <ol className="koe-plan-criteria">
      {contract.criteria.map((criterion, index) => (
        <li key={index}>
          <span className="koe-plan-criterion-number">{index + 1}</span>
          <span className="koe-plan-criterion">
            <span>{criterion.text}</span>
            {criterion.check !== "" && <span className="koe-plan-criterion-check">{t("plan_step_criterion_check", criterion.check)}</span>}
          </span>
        </li>
      ))}
    </ol>
  );
}

const FINDING_ICONS: Readonly<Partial<Record<string, IconName>>> = { blocking: "exclamationmark.octagon", preexisting: "clock.arrow.circlepath" };
const findingIcon = (kind: PlanFindingKind): IconName => FINDING_ICONS[kind] ?? "note";

/**
 * What a review found: whether it passed, its findings by kind, the blocking ones first, and each criterion of the
 * contract it judged, those not met first. An outdated verdict covers nothing: it says so first, and what it judged
 * follows without the colours of a pass or a failure.
 */
function Verdict({ verdict, contract }: { verdict: PlanStepVerdict; contract: PlanContract | undefined }) {
  const t = useText();
  const outdated = verdict.outdated === true;
  const { done, total } = criteriaMet(verdict);
  return (
    <div className="koe-plan-verdict" data-outdated={outdated ? "true" : undefined}>
      {outdated && (
        <div className="koe-plan-step-box" data-verdict="outdated">
          <Icon name="clock.arrow.circlepath" size={FACT_ICON_SIZE} />
          <span>
            <strong>{t("plan_step_verdict_outdated_title")}</strong> {t("plan_step_verdict_outdated")}
          </span>
        </div>
      )}
      <p className="koe-plan-step-says koe-plan-verdict-says">
        {verdictPieces(t, verdict).map((piece, index) => (
          <span key={index} data-tone={piece.tone}>
            {index > 0 && " · "}
            <span>{piece.text}</span>
          </span>
        ))}
      </p>
      {verdict.findings.length === 0 && <p className="koe-plan-muted">{t("plan_step_no_findings")}</p>}
      {findingsByKind(verdict).map(({ kind, texts }) => {
        const blocks = kind === "blocking" && !outdated;
        return (
          <Part key={kind} icon={findingIcon(kind)} title={counted(findingKindText(t, kind), texts.length)} {...(blocks ? { tint: "red" as const } : {})}>
            {texts.map((text, index) => (
              <p key={index} className="koe-plan-finding" data-finding={kind} data-blocks={blocks ? "true" : undefined}>
                {text}
              </p>
            ))}
          </Part>
        );
      })}
      {total > 0 && (
        <Part icon="checkmark.seal" title={outdated ? t("plan_criteria_title") : counted(t("plan_criteria_title"), t("thread_plan_progress", done, total))}>
          <ul className="koe-plan-criteria">
            {criteriaToRead(verdict, contract).map((criterion) => (
              <li key={criterion.index} data-met={criterion.met}>
                <span className="koe-plan-criterion-number">{criterion.index + 1}</span>
                <span className="koe-plan-criterion-mark" role="img" aria-label={t(criterion.met ? "plan_step_criterion_met" : "plan_step_criterion_not_met")}>
                  <Icon name={criterion.met ? "checkmark" : "xmark"} size={12} />
                </span>
                <span className="koe-plan-criterion">
                  <span>{criterion.text ?? t("plan_step_criterion_number", criterion.index + 1)}</span>
                  {criterion.evidence !== "" && <span className={criterion.met ? "koe-plan-criterion-check" : "koe-plan-criterion-check koe-plan-finding"}>{criterion.evidence}</span>}
                </span>
              </li>
            ))}
          </ul>
        </Part>
      )}
    </div>
  );
}

function Handoff({ handoff }: { handoff: PlanHandoff }) {
  const t = useText();
  const parts = [
    ["checkmark", t("plan_step_handoff_done"), handoff.done],
    ["arrowshape.turn.up.right", t("plan_step_handoff_deviations"), handoff.deviations],
    ["questionmark.circle", t("plan_step_handoff_doubts"), handoff.doubts],
    ["chevron.right", t("plan_step_handoff_next"), handoff.next],
  ] as const;
  return parts
    .filter(([, , text]) => text !== "")
    .map(([icon, title, text]) => (
      <Part key={title} icon={icon} title={title}>
        <Markdown text={text} />
      </Part>
    ));
}

function Brief({ step, tree, absence }: { step: PlanStep; tree: StepTree; absence: ReactNode }) {
  const t = useText();
  const { language } = useTexts();
  const { brief = "", deliverable = "" } = step;
  const dependencies = step.dependsOn.flatMap((id) => tree.node(id)?.step ?? []).sort((a, b) => a.number - b.number);
  return (
    <>
      {brief === "" && deliverable === "" && absence}
      {brief !== "" && (
        <Part icon="doc.text" title={t("plan_step_brief")}>
          <Markdown text={brief} />
        </Part>
      )}
      {deliverable !== "" && (
        <Part icon="checkmark" title={t("plan_step_deliverable")}>
          <Markdown text={deliverable} />
        </Part>
      )}
      {dependencies.length > 0 && <p className="koe-plan-muted koe-plan-step-depends">{t("plan_depends_on", dependencies.map((other) => stepReference(other, language)).join(", "))}</p>}
    </>
  );
}

// --------------------------------------------------------------------------------------------- what it spent

function StepSpend({ node, engineId }: { node: StepNode; engineId: string }) {
  const catalog = useHeldList(engineId, agentCatalogs, AGENT_CATALOG);
  const t = useText();
  const { language } = useTexts();
  const rows = spendRows(t, language, node.step, catalog);
  if (rows.length === 0 && node.state !== "working") return null;
  return (
    <div className="koe-plan-step-spend">
      <Part icon="gauge.with.dots.needle.33percent" title={t("plan_step_took")}>
        {rows.length === 0 ? <p className="koe-plan-muted">{t("plan_step_spend_later")}</p> : <PlanDataRows rows={rows} />}
        {node.step.relaunched === true && <p className="koe-plan-muted">{t("plan_step_relaunched")}</p>}
      </Part>
    </div>
  );
}
