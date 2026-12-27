/*
 * Reordering an engine's projects by dragging (the Mac's `moveProjects`, MacProjectActions.swift):
 * the new order shows at once and goes to the engine as the whole list (`project.reorder`). The engine's
 * `project.upsert`s confirm it; when it refuses (another client created a project meanwhile, the connection
 * dropped), the engine's order shows again and a notice says so.
 */
import type { EngineId } from "@koe/koewire-client";
import { type AppContext, userOrdersOf } from "@koe/shell";
import { RpcMethods } from "@koecode/koewire";
import { noticesOf } from "../notices/Notices";

/** Puts engine `engineId`'s projects in order `ids` (every project's id); `failed` is the notice when it cannot. */
export async function reorderProjects(app: Pick<AppContext, "client" | "store" | "dispatcher">, engineId: EngineId, ids: readonly string[], failed: string): Promise<boolean> {
  const orders = userOrdersOf(app);
  orders.holdProjects(engineId, ids);
  const result = await app.dispatcher.request(engineId, RpcMethods.ProjectReorder, { projectIds: [...ids] });
  orders.settleProjects(engineId, ids);
  if (result.kind === "done") return true;
  noticesOf(app.client).show(failed, "error");
  return false;
}
