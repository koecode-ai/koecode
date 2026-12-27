import { formatBytes } from "@koe/shell";
import type { Translate } from "@koe/texts";
import type { PlanDisk, PlanStatus } from "@koecode/koewire";

/** Open: being defined or carried out (the Mac's `PlanStatus.isOpen`). */
export function isOpen(status: PlanStatus): boolean {
  return status === "drafting" || status === "running" || status === "paused" || status === "needs_attention";
}

/** Launched and holding worktrees: its folders are taken. */
export function holdsFolders(status: PlanStatus): boolean {
  return status === "running" || status === "paused" || status === "needs_attention";
}

/**
 * The plan was paused for lack of disk (the Mac's `Disk.pausedForDisk`): a paused plan whose disk still records the
 * estimate that did not fit, with no step waiting.
 */
export function pausedForDisk(status: PlanStatus, disk: PlanDisk): boolean {
  return status === "paused" && disk.waiting !== true && disk.needBytes !== undefined;
}

/**
 * The line about the disk for a plan whose disk records an estimate: a ready step waiting for another build to end
 * (`disk_waiting`), or the plan paused because not even one fits (`disk_paused`). The Plan tab and its notification
 * both say it.
 */
export function diskNoticeText(kind: "disk_waiting" | "disk_paused", disk: PlanDisk & { needBytes: number }, t: Translate, language: string): string {
  const bytes = (value: number) => formatBytes(value, language);
  return kind === "disk_waiting"
    ? t("plan_disk_waiting", bytes(disk.needBytes), bytes(disk.freeBytes), bytes(disk.minFreeBytes))
    : t("plan_disk_paused", bytes(disk.freeBytes), bytes(disk.needBytes), bytes(disk.minFreeBytes));
}

/** Order of the open plans, the one most in need of the user first (the Mac's `openRank`). */
function openRank(status: PlanStatus): number {
  switch (status) {
    case "needs_attention":
      return 0;
    case "running":
      return 1;
    case "paused":
      return 2;
    default:
      return 3;
  }
}

/** The open plans, the one most in need of the user first: needing attention, running, paused, drafting; newest first within each. */
export function openByUrgency<P extends { readonly status: PlanStatus; readonly number: number }>(plans: readonly P[]): P[] {
  return plans.filter((plan) => isOpen(plan.status)).sort((a, b) => openRank(a.status) - openRank(b.status) || b.number - a.number);
}

/** The controls a plan in `status` offers beside its title: only those of its status. */
export type PlanControl = "start" | "pause" | "resume" | "abort" | "integrate";

/** Archiving and deleting wait while the plan runs or is paused. */
export function canArchiveOrDelete(status: PlanStatus): boolean {
  return status !== "running" && status !== "paused";
}
