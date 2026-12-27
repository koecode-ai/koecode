import { Button, Dialog, Notice, Pill, type Tint, tintValue } from "@koe/shell";
import { type TextKey, useText } from "@koe/texts";
import type { PlanStatus } from "@koecode/koewire";
import { type CSSProperties, useEffect, useState } from "react";

/** The colour of each plan status: secondary unless said. Orange is what waits for the person, and nothing else. */
const PLAN_STATUS_TINTS: Readonly<Partial<Record<string, Tint>>> = {
  running: "blue",
  needs_attention: "orange",
  completed: "green",
  merged: "purple",
};

/** `forKoe`: what the plan needs, it needs of Koe (`needsKoe`), so it does not stand out. */
export function planStatusTint(status: PlanStatus, forKoe = false): Tint {
  return (forKoe ? undefined : PLAN_STATUS_TINTS[status]) ?? "var(--koe-text-secondary)";
}

/** The step icon uses its default tint unless its state supplies one. */
export function planTintStyle(tint: Tint | undefined): CSSProperties | undefined {
  return tint === undefined ? undefined : { ["--koe-plan-tint" as string]: tintValue(tint) };
}

/** A plan's status as a pill in its colour (apple/Shared/Views/Plans/PlanTabView.swift). */
export function StatusBadge({ status, forKoe = false }: { status: PlanStatus; forKoe?: boolean }) {
  const t = useText();
  return (
    <Pill tint={planStatusTint(status, forKoe)} data-plan-status={status}>
      {t(statusKey(status))}
    </Pill>
  );
}

/**
 * Asks before a destructive action: the shared alert with `message` as its title (and `detail` under it, when
 * given), «Cancelar» and the destructive `action` as its default button. Enter confirms and Escape cancels.
 */
export function ConfirmDialog(props: { message: string; detail?: string; action: string; /** The cancel button's text: «Cancelar» unless said. */ cancel?: string; onCancel: () => void; onConfirm: () => void }) {
  const { message, detail, action, cancel, onCancel, onConfirm } = props;
  return (
    <Dialog open title={message} role="alertdialog" primary={{ label: action, onAction: onConfirm, destructive: true }} cancel={{ onAction: onCancel, label: cancel }}>
      {detail !== undefined && <p className="koe-plan-confirm-detail">{detail}</p>}
    </Dialog>
  );
}

/** An action the engine refused: an error notice with its reason and «Cerrar». */
export function ProblemNotice({ text, onClose }: { text: string; onClose: () => void }) {
  const t = useText();
  return (
    <Notice
      tone="error"
      data-problem=""
      title={t("plan_action_failed")}
      actions={
        <Button variant="link" size="sm" onClick={onClose}>
          {t("close")}
        </Button>
      }
    >
      <span data-problem-text="">{text}</span>
    </Notice>
  );
}

/** The time now, again every `every` ms (null: once). */
export function useNow(every: number | null): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (every === null) return undefined;
    const timer = setInterval(() => setNow(Date.now()), every);
    return () => clearInterval(timer);
  }, [every]);
  return now;
}

const PLAN_STATUS_KEYS: Readonly<Record<string, TextKey>> = {
  drafting: "plan_status_drafting",
  running: "plan_status_running",
  paused: "plan_status_paused",
  needs_attention: "plan_status_needs_attention",
  completed: "plan_status_completed",
  merged: "plan_status_merged",
  aborted: "plan_status_aborted",
  archived: "plan_status_archived",
};

/** The text key of a plan's status; an unknown status shows as being defined. */
export function statusKey(status: PlanStatus): TextKey {
  return PLAN_STATUS_KEYS[status] ?? "plan_status_drafting";
}
