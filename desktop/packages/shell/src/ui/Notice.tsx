import type { ComponentPropsWithRef, ReactNode } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { TONE_COLORS, type Tone, classes, tintStyle } from "./types";
import "./Notice.css";

/** What a notice means: every tone but `neutral`. */
export type NoticeTone = Exclude<Tone, "neutral">;

/** The symbol each tone shows unless the notice gives its own. */
export const NOTICE_ICONS: Readonly<Record<NoticeTone, IconName>> = {
  info: "info.circle",
  warning: "exclamationmark.triangle",
  error: "xmark.octagon",
  success: "checkmark.circle",
};

/** The px size of a notice's symbol (the Mac's .title3 symbol). */
export const NOTICE_ICON_SIZE = 16;

export interface NoticeProps extends Omit<ComponentPropsWithRef<"div">, "title"> {
  /** What it means, drawn in the tone's system colour. An error announces itself (`role="alert"`). */
  tone: NoticeTone;
  /** A first line in semibold, above the body. */
  title?: ReactNode;
  /** Buttons or links under the body. */
  actions?: ReactNode;
  /** A symbol instead of the tone's, or `false` for none. */
  icon?: IconName | false | undefined;
}

const present = (node: ReactNode) => node !== undefined && node !== null && node !== false;

/**
 * A tinted note: the Mac's notice panels (apple/macOS/Views/MCPServers/MCPServerMacViews.swift). The tone's symbol leads; the title, the body
 * (`children`) and the actions stack beside it, on the tone's colour at 10 % with no side bar.
 *
 * `className`, the other attributes and `ref` go on the `<div>`. `role` is the caller's, except that an error is
 * always an alert.
 */
export function Notice({ tone, title, actions, icon, className, style, children, ...rest }: NoticeProps) {
  const symbol = icon === false ? undefined : (icon ?? NOTICE_ICONS[tone]);
  return (
    <div
      {...rest}
      className={classes("koe-ui-notice", className)}
      data-tone={tone}
      role={tone === "error" ? "alert" : rest.role}
      style={tintStyle(TONE_COLORS[tone], style)}
    >
      {symbol ? <Icon name={symbol} size={NOTICE_ICON_SIZE} className="koe-ui-notice-icon" /> : null}
      <div className="koe-ui-notice-content">
        {present(title) ? <div className="koe-ui-notice-title">{title}</div> : null}
        {present(children) ? <div className="koe-ui-notice-body">{children}</div> : null}
        {present(actions) ? <div className="koe-ui-notice-actions">{actions}</div> : null}
      </div>
    </div>
  );
}
