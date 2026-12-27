/*
 * The symbol of each tool in the chat: the Mac's `ToolHelper.iconForTool` (apple/Shared/Utilities/ToolHelper.swift),
 * copied as data. MCP tools (`mcp__server__tool`) are the plug; a name the map does not know is the wrench.
 */
import type { SymbolName } from "@koe/shell";

/** The symbol of each tool the Mac names, by its lowercase name. */
export const TOOL_ICONS: Readonly<Record<string, SymbolName>> = Object.freeze({
  read: "doc.text",
  write: "doc.badge.plus",
  edit: "pencil",
  bash: "terminal",
  glob: "magnifyingglass",
  grep: "text.magnifyingglass",
  task: "person.2",
  agent: "person.2",
  webfetch: "globe",
  websearch: "magnifyingglass.circle",
  lsp: "chevron.left.forwardslash.chevron.right",
  notebookedit: "book",
  todoread: "checklist",
  todowrite: "checklist",
});

/** The symbol of an MCP tool. */
export const MCP_TOOL_ICON: SymbolName = "powerplug";

/** The symbol of a tool the map does not know. */
export const DEFAULT_TOOL_ICON: SymbolName = "wrench";

/** Whether `name` is an MCP server's tool (`mcp__server__tool`). */
export function isMcpTool(name: string): boolean {
  return name.startsWith("mcp__");
}

/** The SF Symbol of the tool called `name`, as the Mac draws it. */
export function iconForTool(name: string): SymbolName {
  if (isMcpTool(name)) return MCP_TOOL_ICON;
  return Object.hasOwn(TOOL_ICONS, name.toLowerCase()) ? (TOOL_ICONS[name.toLowerCase()] as SymbolName) : DEFAULT_TOOL_ICON;
}

export function displayName(name: string): string {
  return name.replace(/^mcp__(.+?)__(.+)$/, "$1 · $2");
}
