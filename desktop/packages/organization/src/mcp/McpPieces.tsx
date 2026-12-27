import { Button, Icon, IconButton, Menu, Notice, Pill, Popover, type Tint } from "@koe/shell";
import { useText } from "@koe/texts";
import type { McpServer, Session } from "@koecode/koewire";
import { type ReactNode, useRef, useState } from "react";
import { BUILT_IN_SERVER_NAME, isUrlTransport, summaryOf, transportKey } from "./McpFacts";

/*
 * What the project's MCP tab and the user's servers in Settings › Agente share (the Mac's
 * `MCPServerRowViews.swift`: `MCPScopeBadge`, `MCPTransportIcon`, `MCPBuiltInServerRow` and `MCPRestartBanner`).
 */

/** The colour of each origin (MCPServerRowViews.swift): user blue, project green, local orange, KoeCode's the accent. */
const ORIGIN_TINTS: Readonly<Partial<Record<string, Tint>>> = {
  user: "blue",
  project: "green",
  local: "orange",
  built_in: "var(--koe-accent)",
};

/** Where a server comes from, as a pill in the origin's colour. */
export function OriginPill({ origin, children }: { origin: string; children: ReactNode }) {
  return (
    <Pill data-origin={origin} tint={ORIGIN_TINTS[origin] ?? "var(--koe-text-secondary)"}>
      {children}
    </Pill>
  );
}

/** The transport's symbol in the row's 20 px leading column (the Mac's `MCPTransportIcon`). */
export function TransportIcon({ type }: { type: McpServer["definition"]["type"] }) {
  const t = useText();
  return (
    <span className="koe-mcp-transport" title={t(transportKey(type))}>
      <Icon name={isUrlTransport(type) ? "globe" : "terminal"} />
    </span>
  );
}

/** The line a server runs: its command and arguments, or its URL, in the mono caption, cut in the middle. */
export function ServerSummary({ server }: { server: McpServer }) {
  return <code className="koe-mcp-summary">{summaryOf(server.definition)}</code>;
}

/**
 * The line of a server row, shared by the project's MCP tab and Settings › Agente: the transport's symbol, the text
 * (`children`), and the trailing `controls` (the switch, then «…») in one group centred on the text's lines, 10
 * apart as the Mac's row (ProjectMCPView.swift, `HStack(spacing: 10)`).
 */
export function ServerLine({ type, controls, children }: { type: McpServer["definition"]["type"]; controls?: ReactNode; children: ReactNode }) {
  return (
    <div className="koe-mcp-server-line">
      <TransportIcon type={type} />
      <div className="koe-mcp-server-text">{children}</div>
      {controls !== undefined && controls !== null && controls !== false && <div className="koe-mcp-controls">{controls}</div>}
    </div>
  );
}

/** KoeCode's own server, which every session gets and nobody edits (the Mac's `MCPBuiltInServerRow`). */
export function BuiltInServerRow() {
  const t = useText();
  return (
    <li className="koe-mcp-server" data-built-in="true">
      <span className="koe-mcp-transport" aria-hidden="true">
        <Icon name="lock" />
      </span>
      <div className="koe-mcp-server-text">
        <div className="koe-mcp-server-title">
          <span className="koe-mcp-name">{BUILT_IN_SERVER_NAME}</span>
          <OriginPill origin="built_in">{t("mcp_scope_built_in")}</OriginPill>
        </div>
        <p className="koe-mcp-note">{t("mcp_built_in_description")}</p>
      </div>
    </li>
  );
}

/**
 * A server's actions: the Mac's borderless `Menu` labelled `ellipsis.circle` (ProjectMCPView.swift). The
 * items are `MenuItem`s; «Eliminar» is destructive.
 */
export function ServerActions({ children }: { children: ReactNode }) {
  const t = useText();
  const [open, setOpen] = useState(false);
  const trigger = useRef<HTMLButtonElement>(null);
  return (
    <div className="koe-mcp-actions">
      <IconButton ref={trigger} icon="ellipsis.circle" label={t("mcp_actions")} aria-haspopup="menu" aria-expanded={open} onClick={() => setOpen(!open)} />
      <Menu open={open} onClose={() => setOpen(false)} anchor={trigger} label={t("mcp_actions")} data-menu="mcp-server">
        {children}
      </Menu>
    </div>
  );
}

/** The «i» beside a group's title (the Mac's `MCPInfoButton`): its explanation, in a popover, whenever it is wanted. */
export function McpInfoButton({ text }: { text: string }) {
  const t = useText();
  const anchor = useRef<HTMLButtonElement>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <IconButton ref={anchor} icon="info.circle" size="sm" label={t("mcp_more_info")} className="koe-mcp-info" aria-expanded={open} onClick={() => setOpen(!open)} />
      <Popover open={open} onClose={() => setOpen(false)} anchor={anchor} label={t("mcp_more_info")} width={300} className="koe-mcp-info-popover">
        <p>{text}</p>
      </Popover>
    </>
  );
}

/** Why the last change did not happen (the Mac's red `exclamationmark.triangle.fill` label), until it is closed. */
export function McpProblemNotice({ text, onClose }: { text: string; onClose: () => void }) {
  const t = useText();
  return (
    <Notice
      tone="error"
      icon="exclamationmark.triangle.fill"
      actions={
        <Button variant="link" size="sm" onClick={onClose}>
          {t("close")}
        </Button>
      }
    >
      {text}
    </Notice>
  );
}

/**
 * After a change: the running sessions get it when they start again (the Mac's `MCPRestartBanner`,
 * MCPServerRowViews.swift): orange at 10 %, led by `arrow.clockwise.circle.fill`, «Reiniciar» the primary
 * button and «Más tarde» a link.
 */
export function RestartBanner(props: { running: readonly Session[]; skipped: readonly string[]; restarting: boolean; canRestart: boolean; onRestart: () => void; onLater: () => void }) {
  const { running, skipped, restarting } = props;
  const t = useText();
  return (
    <Notice
      tone="warning"
      icon="arrow.clockwise.circle.fill"
      role="status"
      className="koe-mcp-restart"
      title={t("mcp_restart_needed")}
      actions={
        <>
          <Button variant="primary" size="sm" {...(restarting ? { icon: "hourglass" as const } : {})} disabled={restarting || running.length === 0 || !props.canRestart} onClick={props.onRestart}>
            {t(restarting ? "mcp_restarting" : "mcp_restart_sessions")}
          </Button>
          <Button variant="link" size="sm" onClick={props.onLater}>
            {t("mcp_restart_later")}
          </Button>
        </>
      }
    >
      {running.length > 0 && <p className="koe-mcp-restart-running">{t("mcp_restart_running", running.map((s) => s.name).join(", "))}</p>}
      {skipped.length > 0 && <p className="koe-mcp-restart-skipped">{t("mcp_restart_skipped", skipped.join(", "))}</p>}
    </Notice>
  );
}
