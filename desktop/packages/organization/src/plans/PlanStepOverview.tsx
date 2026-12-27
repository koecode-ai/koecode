/*
 * What the Plan tab draws around the table of steps (the Mac's `PlanOverviewViews.swift`; what it says is
 * PlanOverview.ts'): the facts of the header, the orange cards of what waits for the person, the goal in two lines and
 * «Más datos del plan», folded under the steps. Nothing here spins, and only what waits for the person is orange.
 */
import { Button, Icon, Progress, type Tint, engineText } from "@koe/shell";
import { type Translate, useText, useTexts } from "@koe/texts";
import type { Plan, PlanStop } from "@koecode/koewire";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { Markdown } from "../common/Markdown";
import { holdsFolders } from "./PlanFacts";
import { type PlanDatum, type WaitingCard, correctionRounds, moreData } from "./PlanOverview";
import { planElapsed, stepDuration, stepElapsed } from "./PlanStepRows";
import { type StepNode, type StepPulse, type StepTree, approvesContract, stepPulse, stepTitle } from "./PlanSteps";
import { midLine, stepReference, stopReasonText } from "./planStepTexts";
import { useNow } from "./planPieces";
import "./planSteps.css";

/** How often the times of what is in course and of what waits are written again. */
const TIMES_EVERY_MS = 30_000;

/** The px size of a fact's symbol in callout text. */
const FACT_ICON_SIZE = 13;

/** The steps settled of all of them, the plan's time, who works, what waits, and that all is reviewed; on the next line when they do not fit. */
export function StepPlanFacts({ plan, tree, tint }: { plan: Plan; tree: StepTree; tint: Tint }) {
  const t = useText();
  const now = useNow(holdsFolders(plan.status) ? TIMES_EVERY_MS : null);
  const pulse = stepPulse(tree);
  const elapsed = planElapsed(plan, now);
  const rounds = correctionRounds(plan, tree);
  return (
    <>
      <div className="koe-plan-facts koe-plan-muted">
        {pulse.total > 0 && (
          <span className="koe-plan-progress" data-fact="steps">
            <Progress className="koe-plan-progress-bar" value={pulse.done} total={pulse.total} tint={tint} />
            {t("plan_steps_settled", pulse.done, pulse.total)}
          </span>
        )}
        {elapsed !== undefined && (
          <span className="koe-plan-total" data-fact="elapsed" title={t("plan_total_elapsed_help")}>
            <Icon name="clock" size={FACT_ICON_SIZE} />
            {t(elapsed.says === "took" ? "plan_elapsed_took" : "plan_elapsed_going", stepDuration(t, elapsed.ms))}
          </span>
        )}
        <StepPulseLabels pulse={pulse} />
        {rounds !== undefined && (
          <span className="koe-plan-total koe-plan-all-reviewed" data-fact="reviewed">
            <Icon name="checkmark.seal" size={FACT_ICON_SIZE} />
            {[t("plan_all_reviewed"), ...(rounds > 0 ? [t("plan_correction_rounds", rounds)] : [])].join(" · ")}
          </span>
        )}
      </div>
      {plan.sleepMs !== undefined && plan.sleepMs >= 60_000 && (
        <span className="koe-plan-facts koe-plan-muted" data-fact="slept">
          {t("plan_mac_slept", stepDuration(t, plan.sleepMs))}
        </span>
      )}
    </>
  );
}

/** Agents at work, with a dot that does not turn, and steps that wait for the person; nothing when all is quiet. */
export function StepPulseLabels({ pulse }: { pulse: StepPulse }) {
  const t = useText();
  return (
    <>
      {pulse.working > 0 && (
        <span className="koe-plan-total" data-fact="working">
          <span className="koe-plan-working-dot" aria-hidden="true" />
          {t("plan_working_count", pulse.working)}
        </span>
      )}
      {pulse.waiting > 0 && (
        <span className="koe-plan-total koe-plan-waits" data-fact="waiting">
          <Icon name="pause.circle.fill" size={FACT_ICON_SIZE} />
          {t("plan_waits_person_count", pulse.waiting)}
        </span>
      )}
    </>
  );
}

/** The button of a stop's card, which opens the step: what there is to do in it. */
function stopButtonText(t: Translate, stop: PlanStop): string {
  if (approvesContract(stop)) return t("plan_step_card_contract");
  return t(stop.reason === "question" ? "plan_step_card_answer" : "plan_step_card_review");
}

/** What waits for the person, each thing in its card: a stopped step opens, and a completed plan is integrated with `integrate`. */
export function WaitingCards({ plan, cards, integrate, onOpen }: { plan: Plan; cards: readonly WaitingCard[]; integrate: ReactNode; onOpen: (stepId: string) => void }) {
  const t = useText();
  if (cards.length === 0) return null;
  return (
    <div className="koe-plan-waiting-cards">
      {cards.map((card) =>
        card.kind === "stop" ? (
          <StopCard key={card.node.step.id} node={card.node} block={card.block} stop={card.node.step.stop!} onOpen={onOpen} />
        ) : (
          <Card key="integrate" kind="integrate" icon="arrow.triangle.merge" title={t(card.reviewed ? "plan_to_integrate_title" : "plan_to_integrate_unreviewed_title")} action={integrate}>
            {!card.reviewed && <span>{t("plan_unreviewed_help")}</span>}
            {plan.run !== undefined && plan.run.branch !== "" && <span>{t("plan_to_integrate_detail", plan.run.branch)}</span>}
          </Card>
        ),
      )}
    </div>
  );
}

/** A stopped step: its block and why it waits, the engine's words, since when, and the way to it. */
function StopCard({ node, block, stop, onOpen }: { node: StepNode; block: StepNode | undefined; stop: PlanStop; onOpen: (stepId: string) => void }) {
  const t = useText();
  const { language } = useTexts();
  const now = useNow(TIMES_EVERY_MS);
  const elapsed = stepElapsed(node, now);
  const reference = stepReference(node.step, language);
  return (
    <Card
      kind="stop"
      icon="pause.circle.fill"
      title={`${block === undefined ? reference : stepTitle(block.step, language)}: ${midLine(stopReasonText(t, stop))}`}
      help={reference}
      action={
        <Button variant="primary" size="sm" data-action="open-stop" onClick={() => onOpen(node.step.id)}>
          {stopButtonText(t, stop)}
        </Button>
      }
    >
      <span className="koe-plan-waiting-says">{engineText(stop.text, language)}</span>
      {elapsed?.says === "waiting" && <span className="koe-plan-waits koe-plan-waiting-since">{t("plan_waiting_since", stepDuration(t, elapsed.ms))}</span>}
    </Card>
  );
}

function Card(props: { kind: WaitingCard["kind"]; icon: "pause.circle.fill" | "arrow.triangle.merge"; title: string; help?: string; action: ReactNode; children: ReactNode }) {
  const { kind, icon, title, help, action, children } = props;
  return (
    <section className="koe-plan-waiting-card" data-card={kind} aria-label={title} title={help}>
      <Icon name={icon} size={18} className="koe-plan-waiting-icon" />
      <div className="koe-plan-waiting-body">
        <span className="koe-plan-waiting-title">{title}</span>
        {children}
      </div>
      <div className="koe-plan-waiting-action">{action}</div>
    </section>
  );
}

/** The goal in two lines, its paragraphs one after another, and all of it with «Ver todo» when it does not fit. */
export function ClampedGoal({ text }: { text: string }) {
  const t = useText();
  const whole = text.trim();
  const cut = useRef<HTMLParagraphElement>(null);
  const [expanded, setExpanded] = useState(false);
  const [overflows, setOverflows] = useState(false);
  useEffect(() => {
    const element = cut.current;
    if (element === null) return undefined;
    const measure = () => setOverflows(element.scrollHeight > element.clientHeight + 1);
    measure();
    if (typeof ResizeObserver === "undefined") return undefined;
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    return () => observer.disconnect();
  }, [expanded, whole]);
  return (
    <div className="koe-plan-goal" data-expanded={expanded}>
      {expanded ? (
        <Markdown className="koe-plan-goal-text" text={whole} />
      ) : (
        <p ref={cut} className="koe-plan-goal-text">
          {whole.split(/\s*\n\s*/).join(" ")}
        </p>
      )}
      {(expanded || overflows) && (
        <Button variant="link" size="sm" icon={expanded ? "chevron.up" : "chevron.down"} aria-expanded={expanded} onClick={() => setExpanded(!expanded)}>
          {t(expanded ? "plan_show_less" : "plan_show_more")}
        </Button>
      )}
    </div>
  );
}

/** The plan's branch, worktrees, agents and cost, folded: what is seldom looked for. Nothing when the engine gave none. */
export function PlanMoreData({ plan }: { plan: Plan }) {
  const t = useText();
  const { language } = useTexts();
  const [unfolded, setUnfolded] = useState(false);
  const rows = moreData(t, language, plan);
  if (rows.length === 0) return null;
  return (
    <section className="koe-plan-more" aria-label={t("plan_more_data")}>
      <button type="button" className="koe-plan-more-toggle" data-action="more-data" aria-expanded={unfolded} onClick={() => setUnfolded(!unfolded)}>
        <Icon name="chevron.right" size={11} />
        {t("plan_more_data")}
      </button>
      {unfolded && <PlanDataRows rows={rows} />}
    </section>
  );
}

/** Rows of a label and its value, in two columns. */
export function PlanDataRows({ rows }: { rows: readonly PlanDatum[] }) {
  return (
    <dl className="koe-plan-data">
      {rows.map((row) => (
        <div key={row.kind} data-datum={row.kind}>
          <dt>{row.label}</dt>
          <dd title={row.help}>{row.value}</dd>
        </div>
      ))}
    </dl>
  );
}
