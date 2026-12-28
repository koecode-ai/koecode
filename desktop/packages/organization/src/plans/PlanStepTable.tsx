/*
 * The Plan tab's table of steps (the Mac's `PlanStepTable.swift`): a row per step, each under the one that holds it. A
 * block folds over its steps, with how many of them are done; a step shows who did it, where it is and how long it
 * took, and opens its detail. What each row is and says is the model's (PlanSteps.ts, PlanStepRows.ts,
 * planStepTexts.ts), common to every app; here it is only drawn, in one of three layouts by the width the table has.
 * Nothing but the row of a step an agent works on has an activity indicator, and nothing but what waits for the person
 * is orange.
 */
import { AGENT_CATALOG, type AgentCatalog, agentCatalogs, shownAgent } from "@koe/sessions";
import { type ContextMenuEntry, Icon, type IconName, KoeFox, Pill, Progress, SourceIcon, Spinner, type Tint, useContextMenu, useHeldList } from "@koe/shell";
import { useText, useTexts } from "@koe/texts";
import type { Plan } from "@koecode/koewire";
import { type CSSProperties, useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useByWidth } from "../common/useNarrow";
import { holdsFolders } from "./PlanFacts";
import { type StepAgent, type Unfolded, allUnfolded, revealed, stepAgent, stepElapsed, toggled, unfoldedAll, visibleRows } from "./PlanStepRows";
import { type StepNode, type StepTree, isSettled, sizeOf, stepTitle } from "./PlanSteps";
import { planTintStyle, useNow } from "./planPieces";
import { stepElapsedText, stepModelText, stepRowText, stepStateText, stepTypeText, stepsSizeText } from "./planStepTexts";
import "./planSteps.css";

/**
 * How the table lays its rows out, by its own width. `wide`: every column. `medium`: the type, the agent and the model
 * on a second line under the title. `narrow`: no columns, the state before the title and what it says on its own line.
 */
export type StepTableLayout = "wide" | "medium" | "narrow";

/** The layout for a table `width` px wide; one not measured yet is wide. */
export function stepTableLayout(width: number): StepTableLayout {
  return width === 0 || width >= 864 ? "wide" : width >= 560 ? "medium" : "narrow";
}

/** How often the times of what is in course and of what waits are written again. */
const TIMES_EVERY_MS = 30_000;

/** `tree`: the plan's steps, which whoever shows the plan builds once. `selected`: the step its detail shows. */
export function PlanStepTable(props: { engineId: string; plan: Plan; tree: StepTree; selected: string | null; onOpen: (stepId: string) => void }) {
  const { engineId, plan, tree, selected, onOpen } = props;
  const t = useText();
  const frame = useRef<HTMLElement>(null);
  const layout = useByWidth(frame, stepTableLayout);
  const catalog = useHeldList(engineId, agentCatalogs, AGENT_CATALOG);
  const now = useNow(holdsFolders(plan.status) ? TIMES_EVERY_MS : null);
  // Kept while the plan is on screen, by the steps' ids: a change of the plan folds and unfolds nothing.
  const [unfolded, setUnfolded] = useState<Unfolded>(() => new Set());
  const treeNow = useRef(tree);
  useEffect(() => {
    treeNow.current = tree;
  });
  // The detail opens a step: the blocks it is in unfold, so its row is on the table. Not on each change of the plan,
  // which would unfold again what the person folded.
  useLayoutEffect(() => {
    if (selected !== null) setUnfolded((current) => revealed(current, treeNow.current, selected));
  }, [selected]);
  const toggle = useCallback((node: StepNode) => setUnfolded((current) => toggled(current, node)), []);
  const all = allUnfolded(tree, unfolded);
  return (
    <section ref={frame} className="koe-plan-steps" data-layout={layout} aria-label={t("plan_steps_title")}>
      <div className="koe-plan-title-row">
        <h3 className="koe-plan-section-title">{t("plan_steps_title")}</h3>
        <span className="koe-plan-muted" data-steps-size="">
          {stepsSizeText(t, tree)}
        </span>
        <span className="koe-plan-spacer" />
        {sizeOf(tree).blocks > 0 && (
          <button type="button" className="koe-plan-steps-fold" data-action={all ? "fold-all" : "unfold-all"} onClick={() => setUnfolded(all ? new Set() : unfoldedAll(tree))}>
            {t(all ? "plan_steps_fold_all" : "plan_steps_unfold_all")}
          </button>
        )}
      </div>
      <div className="koe-plan-steps-table" role="table" aria-label={t("plan_steps_title")}>
        {layout !== "narrow" && (
          <div className="koe-plan-steps-columns" role="row">
            <span />
            <span role="columnheader">#</span>
            <span role="columnheader">{t("plan_column_step")}</span>
            {layout === "wide" && (
              <>
                <span role="columnheader">{t("plan_column_type")}</span>
                <span role="columnheader">{t("agent")}</span>
                <span role="columnheader">{t("usage_model")}</span>
              </>
            )}
            <span role="columnheader">{t("status")}</span>
            <span role="columnheader">{t("plan_column_time")}</span>
          </div>
        )}
        {visibleRows(tree, unfolded).map((node) => (
          <StepRow
            key={node.step.id}
            catalog={catalog}
            node={node}
            layout={layout}
            now={now}
            unfolded={unfolded.has(node.step.id)}
            selected={node.step.id === selected}
            inWorktrees={node.rowClass === "parallel" && tree.nodes.filter((other) => other.step.parentId === node.step.id).every((other) => other.step.workspace)}
            onToggle={toggle}
            onOpen={onOpen}
          />
        ))}
      </div>
    </section>
  );
}

/** Deeper steps stop moving right in the narrow table, so a title keeps its room. */
const NARROW_DEPTH = 3;

/** A step's row, in the layout the table has room for. `inWorktrees`: each step it runs at once has a working copy of its own. */
function StepRow(props: {
  catalog: AgentCatalog | undefined;
  node: StepNode;
  layout: StepTableLayout;
  now: number;
  unfolded: boolean;
  selected: boolean;
  inWorktrees: boolean;
  onToggle: (node: StepNode) => void;
  onOpen: (stepId: string) => void;
}) {
  const { catalog, node, layout, now, unfolded, selected, inWorktrees, onToggle, onOpen } = props;
  const t = useText();
  const { language } = useTexts();
  const { step, rowClass } = node;
  const isBlock = rowClass === "block";
  const isParallel = rowClass === "parallel";
  const open = () => onOpen(step.id);
  const toggle = () => onToggle(node);
  // A step opens its detail. A block folds, and a parallel step is a label; either opens when it has a stop of its own
  // to answer, and from its menu always.
  const act = (!isBlock && !isParallel) || step.stop !== undefined ? open : isBlock ? toggle : undefined;
  const menu = useContextMenu((): readonly ContextMenuEntry[] => [
    ...(isBlock ? [{ kind: "item" as const, id: "fold", text: t(unfolded ? "plan_block_fold" : "plan_block_unfold"), run: toggle }] : []),
    { kind: "item", id: "open", text: t("plan_step_open"), data: { "data-action": "open-step" }, run: open },
  ]);

  const title = stepTitle(step, language);
  const shown = isParallel ? `${t("plan_step_type_parallel")} · ${title}${inWorktrees ? ` · ${t("plan_parallel_worktrees")}` : ""}` : title;
  const agent = stepAgent(node, catalog);
  const state = stepRowText(t, node);
  const elapsed = stepElapsed(node, now);
  const narrow = layout === "narrow";

  const text = (
    <span className="koe-plan-step-title" title={shown}>
      {narrow && !isParallel && <span className="koe-plan-step-number">#{step.number} </span>}
      {shown}
    </span>
  );
  // The row takes the click; its title is what the keyboard and a screen reader reach.
  const name =
    act === undefined ? (
      text
    ) : (
      <button type="button" className="koe-plan-step-open" aria-expanded={act === toggle ? unfolded : undefined} onClick={(event) => (event.stopPropagation(), act())}>
        {text}
      </button>
    );
  const disclosure = isBlock ? (
    <button
      type="button"
      className="koe-plan-step-chevron"
      data-action="toggle-block"
      aria-expanded={unfolded}
      aria-label={t(unfolded ? "plan_block_fold" : "plan_block_unfold")}
      onClick={(event) => (event.stopPropagation(), toggle())}
    >
      <Icon name="chevron.right" size={11} />
    </button>
  ) : isParallel ? (
    <Icon name="rectangle.split.3x1" size={13} />
  ) : null;
  const unreviewed = node.unreviewed && (
    <Pill tint="orange" title={t("plan_unreviewed_help")}>
      {t("plan_unreviewed")}
    </Pill>
  );
  // Under the title, what the columns say in the layouts without them.
  const kind = layout !== "wide" && !isBlock && !isParallel && (
    <span className="koe-plan-step-kind">
      <span>{stepTypeText(t, node.type)}</span>
      {agent !== undefined && (
        <>
          <span>·</span>
          <StepAgentIcon catalog={catalog} agent={agent} size={13} />
          <StepModel agent={agent} />
        </>
      )}
    </span>
  );
  const says = (
    <span className="koe-plan-step-state" title={state.pieces.map((piece) => piece.text).join(" · ")}>
      {!isBlock && !isParallel && !narrow && <StepStateIcon node={node} />}
      {isBlock && node.count !== undefined && node.count.total > 0 && (
        <Progress className="koe-plan-step-bar" value={node.count.done} total={node.count.total} tint={barTint(node)} aria-hidden="true" />
      )}
      {/* A stop of Koe's own in a block or a parallel step, which have no icon of their own. */}
      {(isBlock || isParallel) && node.waitsFor === "koe" && <KoeFox still className="koe-plan-step-fox" />}
      <span className="koe-plan-step-says">
        {state.pieces.map((piece, index) => (
          <span key={index} data-tone={piece.tone}>
            {index > 0 && " · "}
            <span>{piece.text}</span>
          </span>
        ))}
      </span>
    </span>
  );
  const time = (
    <span className="koe-plan-step-time" data-waiting={elapsed?.says === "waiting" && node.waitsFor === "person" ? "true" : undefined}>
      {elapsed !== undefined && stepElapsedText(t, elapsed)}
    </span>
  );

  return (
    <div
      className="koe-plan-step-row"
      role="row"
      data-step={step.number}
      data-class={rowClass}
      data-state={node.state}
      data-waits={node.waitsFor}
      data-acts={act === undefined ? undefined : "true"}
      data-selected={selected ? "true" : undefined}
      aria-selected={selected}
      style={{ "--koe-plan-step-depth": narrow ? Math.min(node.depth, NARROW_DEPTH) : node.depth } as CSSProperties}
      onClick={act}
      {...(isBlock || isParallel ? menu : {})}
    >
      {narrow ? (
        <>
          <span className="koe-plan-step-disclosure">{disclosure ?? <StepStateIcon node={node} size={16} named />}</span>
          <span className="koe-plan-step-narrow" role="cell">
            <span className="koe-plan-step-first">
              {name}
              {time}
            </span>
            {kind}
            {!state.repeatsIcon && state.pieces.length > 0 && says}
            {unreviewed}
          </span>
        </>
      ) : (
        <>
          <span className="koe-plan-step-disclosure">{disclosure}</span>
          <span className="koe-plan-step-number" role="cell">
            {isParallel ? "" : step.number}
          </span>
          <span className="koe-plan-step-name" role="cell">
            <span className="koe-plan-step-first">
              {name}
              {unreviewed}
            </span>
            {kind}
          </span>
          {/* A parallel step is a label: its line has the room of the columns it says nothing in. */}
          {layout === "wide" && !isParallel && (
            <>
              <span className="koe-plan-step-cell" role="cell" data-column="type">
                {stepTypeText(t, node.type)}
              </span>
              <span className="koe-plan-step-cell" role="cell" data-column="agent">
                {agent !== undefined && <StepAgentIcon catalog={catalog} agent={agent} size={16} />}
              </span>
              <span className="koe-plan-step-cell" role="cell" data-column="model">
                {agent !== undefined && <StepModel agent={agent} />}
              </span>
            </>
          )}
          {(!isParallel || step.stop !== undefined) && (
            <span className="koe-plan-step-status" role="cell" data-column="status">
              {says}
            </span>
          )}
          <span className="koe-plan-step-last" role="cell" data-column="time">
            {time}
          </span>
        </>
      )}
    </div>
  );
}

/** A block's bar: done, waiting for the person, in course, or neither. */
function barTint(node: StepNode): Tint {
  if (node.state === "done") return "green";
  if (node.state === "stopped" && node.waitsFor === "person") return "orange";
  return node.state === "underway" ? "blue" : "var(--koe-text-secondary)";
}

/**
 * A step's model, in gray while no agent has said it, as the title of a step to come, when it is «Planned» under the
 * pointer and for who hears it.
 */
function StepModel({ agent }: { agent: StepAgent }) {
  const t = useText();
  const model = stepModelText(t, agent);
  if (model === undefined) return null;
  const said = agent.modelPlanned ? t("plan_step_planned", model) : model;
  return (
    <span className="koe-plan-step-model" data-planned={agent.modelPlanned || undefined} title={said} {...(agent.modelPlanned ? { role: "img", "aria-label": said } : {})}>
      {model}
    </span>
  );
}

/**
 * The icon of the agent that did a step, named under the pointer, with how many when there were several; faint for the one
 * that is to do it.
 */
export function StepAgentIcon({ catalog, agent, size }: { catalog: AgentCatalog | undefined; agent: StepAgent; size: number }) {
  const t = useText();
  if (agent.id === undefined) return null;
  const shown = shownAgent(agent.id, catalog);
  const several = agent.launched > 1;
  const name = shown.name ?? t(shown.nameKey ?? "agent");
  const said = [agent.planned ? t("plan_step_planned", name) : name, ...(several ? [t("plan_spend_agents", agent.launched)] : [])].join(" · ");
  return (
    <span className="koe-plan-step-agent" data-planned={agent.planned || undefined} role="img" title={said} aria-label={said}>
      <SourceIcon source={shown.icon} size={size} />
      {several && <span aria-hidden="true">×{agent.launched}</span>}
    </span>
  );
}

const STATE_ICONS: Readonly<Partial<Record<string, { readonly icon: IconName; readonly tint?: Tint }>>> = {
  done: { icon: "checkmark.circle.fill", tint: "green" },
  stopped: { icon: "pause.circle.fill", tint: "var(--koe-text-secondary)" },
  paused: { icon: "pause.circle.fill", tint: "var(--koe-text-secondary)" },
  ready: { icon: "circle.dotted", tint: "var(--koe-text-secondary)" },
  skipped: { icon: "forward.end.circle" },
};

/**
 * Where a step is, as its icon: the only place of the tab with an activity indicator, in the row of a step an agent
 * works on. `named`: nothing beside it says the state.
 */
function StepStateIcon({ node, size = 14, named = false }: { node: StepNode; size?: number; named?: boolean }) {
  const t = useText();
  const said = stepStateText(t, node.state, node.step.readyReason);
  // A split step is at work in its pieces: until it is done, its icon says only that it is not.
  const openSplit = node.rowClass === "split" && node.waitsFor === undefined && !isSettled(node.step);
  const { icon, tint }: { icon: IconName; tint?: Tint } = (openSplit ? undefined : STATE_ICONS[node.state]) ?? { icon: "circle" };
  const waits = node.waitsFor === "person";
  return (
    <span
      className="koe-plan-step-icon"
      style={planTintStyle(node.state === "working" ? "blue" : waits ? "orange" : tint)}
      {...(named ? { role: "img", "aria-label": said, title: said } : { "aria-hidden": true })}
    >
      {node.waitsFor === "koe" ? <KoeFox still className="koe-plan-step-fox" /> : node.state === "working" ? <Spinner /> : <Icon name={waits ? "pause.circle.fill" : icon} size={size} />}
    </span>
  );
}
