import { useText } from "@koe/texts";
import type { ReactNode } from "react";
import { GUIDE_TARGET_ID, type NavTarget } from "../feature";
import { useApp } from "../hooks";
import { type IconSource, SourceIcon } from "../icons/IconSource";
import { IconButton } from "../ui/IconButton";

/** The px size of the screen's symbol, in its 34 px frame (the Mac's `.font(.system(size: 24))`, `frame(34)`). */
const SYMBOL_SIZE = 24;

export interface ScreenHeaderProps {
  /** The screen's symbol: its tab's, its Settings category's. */
  readonly icon: IconSource;
  readonly title: string;
  /** The screen's one short line; the concepts are in the guide, behind the «?». */
  readonly subtitle?: ReactNode;
  /** The guide's page that explains the screen (`koe-guide:<page>`'s page); without it, no «?». */
  readonly guidePage?: string;
  /** The screen's own buttons, at the trailing end. */
  readonly actions?: ReactNode;
  readonly className?: string;
}

/**
 * The header of every main screen: the project's screens (Plan, Contexto, MCP, Tareas), Koe's Conocimiento, each
 * Settings pane and an engine's page. The Mac's `ProjectScreenHeader` (apple/Shared/Views/ProjectScreenHeader.swift):
 * the symbol in the accent, the title with a «?» after it that opens the guide on `guidePage`, the screen's short
 * line under it and its actions at the end. The «?» shows only with a page and while some feature opens the guide
 * (the target {@link GUIDE_TARGET_ID}).
 */
export function ScreenHeader({ icon, title, subtitle, guidePage, actions, className }: ScreenHeaderProps) {
  const t = useText();
  const app = useApp();
  const guide: NavTarget | null = guidePage === undefined ? null : { kind: "target", targetId: GUIDE_TARGET_ID, data: guidePage };
  const help = t("guide_open_page", title);
  return (
    <header className={className === undefined ? "koe-screen-header" : `koe-screen-header ${className}`} data-guide-page={guidePage}>
      <span className="koe-screen-header-symbol" aria-hidden="true">
        <SourceIcon source={icon} size={SYMBOL_SIZE} />
      </span>
      <div className="koe-screen-header-text">
        <div className="koe-screen-header-title">
          <h2>{title}</h2>
          {guide !== null && app.canNavigate(guide) && <IconButton icon="questionmark.circle" size="sm" label={help} data-action="open-guide-page" onClick={() => app.navigate(guide)} />}
        </div>
        {subtitle !== undefined && subtitle !== null && subtitle !== false && <p className="koe-screen-header-subtitle">{subtitle}</p>}
      </div>
      {actions !== undefined && actions !== null && actions !== false && <div className="koe-screen-header-actions">{actions}</div>}
    </header>
  );
}
