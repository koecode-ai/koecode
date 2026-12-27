import { connectionLabel } from "@koe/shell";
export { connectionLabel };
import type { EnginePath, Failure, PathHistory, Presentation } from "@koe/state";
import { type Translate, connectionTexts, noticeActions, noticeAdvice, noticeDetail, noticeTitles } from "@koe/texts";

const remedies = {
  unreachable: { icon: "unplug", action: "retry" },
  pair_again: { icon: "link-2-off", action: "pair_again" },
  update_engine: { icon: "circle-arrow-up", action: "retry" },
  update_app: { icon: "circle-arrow-up", action: "update_app" },
  local_start_failed: { icon: "power", action: "retry" },
} as const satisfies Record<Failure["key"], { icon: string; action: keyof typeof noticeActions }>;

/** Work surfaces and the engine page use the same explanation. No route or diagnostic text here. */
export function explainConnection(engineId: string, name: string, value: Presentation, t: Translate) {
  if (value.state === "connected") return null;
  const key = value.state === "failed" ? value.key : value.state;
  const title = t(noticeTitles[key]);
  const detail = value.state === "failed" ? noticeDetail(t, value.detail) : undefined;
  const remedy = value.state === "failed" ? remedies[value.key] : undefined;
  return {
    engineId, name, title, detail, advice: t(noticeAdvice[key]),
    label: connectionLabel(name, value, t),
    icon: remedy?.icon,
    primary: remedy && { action: remedy.action, label: t(noticeActions[remedy.action]) },
    secondary: { action: "engine_details", label: t(noticeActions.engine_details) } as const,
    autoRetry: value.state === "failed" && value.autoRetry,
  };
}

function routeName(path: EnginePath, t: Translate): string {
  switch (path.transport) {
    case "unix": return t("engines_this_computer");
    case "tcp":
      if (path.network === "lan") return t("connection_path_lan");
      return path.network ? t("connection_path_vpn", path.network.vpn) : t("local_network_title");
    case "forward":
      if (path.peer === "direct") return t("connection_path_tailcat_direct");
      return path.peer === "relay" ? t("connection_path_tailcat_relay") : t("remote_access");
  }
}

/** Settings only. Read the clock on entry or refresh, never to decide whether a connection failed. */
export function connectionPath(history: PathHistory | undefined, t: Translate, now = Date.now()) {
  if (!history) return null;
  const route = routeName(history.path, t);
  if (history.lostAt === undefined) return { title: t("connection_path"), text: route };
  const seconds = Math.floor((now - history.lostAt) / 1000);
  const duration = seconds >= 86400 ? t("engine_duration_days", Math.floor(seconds / 86400))
    : seconds >= 3600 ? t("engine_duration_hours", Math.floor(seconds / 3600))
    : seconds >= 60 ? t("engine_duration_minutes", Math.floor(seconds / 60))
    : seconds >= 1 ? t("engine_duration_seconds", seconds) : undefined;
  return { title: t("engine_page_last_connected"), text: connectionTexts(t).last(route, duration) };
}
