import type { ComponentPropsWithRef, ReactNode } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { classes } from "./types";
import "./EmptyState.css";

/** `panel` fills its parent and centres itself in it; `compact` is the inbox's short block. */
export type EmptyStateSize = "panel" | "compact";

/** The px size of the symbol in each size: --koe-empty-symbol for a panel, the .title2 text size for compact. */
export const EMPTY_STATE_SYMBOL_SIZE: Readonly<Record<EmptyStateSize, number>> = { panel: 40, compact: 17 };

export interface EmptyStateProps extends Omit<ComponentPropsWithRef<"div">, "children"> {
  /** The symbol above the headline. */
  symbol: IconName;
  /** What is empty, in one line. */
  headline: ReactNode;
  /** A secondary line or two under the headline. */
  footer?: ReactNode;
  /** A button or a group of them at the bottom. */
  action?: ReactNode;
  /** `panel` by default. */
  size?: EmptyStateSize | undefined;
}

const present = (node: ReactNode) => node !== undefined && node !== null && node !== false;

/**
 * What a panel shows when it has nothing: a symbol in the tertiary colour, a headline, a secondary footer and an
 * optional action, centred both ways (apple/Shared/Knowledge/KnowledgeBrowserView.swift). The `compact` size
 * is for «Lo que te espera» (apple/Shared/Views/WaitingViews.swift): a smaller secondary symbol and headline that
 * take the width but not the height.
 *
 * `className`, the other attributes and `ref` go on the `<div>`.
 */
export function EmptyState({ symbol, headline, footer, action, size = "panel", className, ...rest }: EmptyStateProps) {
  return (
    <div {...rest} className={classes("koe-ui-empty-state", className)} data-size={size}>
      <Icon name={symbol} size={EMPTY_STATE_SYMBOL_SIZE[size]} className="koe-ui-empty-state-symbol" />
      <div className="koe-ui-empty-state-headline">{headline}</div>
      {present(footer) ? <div className="koe-ui-empty-state-footer">{footer}</div> : null}
      {present(action) ? <div className="koe-ui-empty-state-action">{action}</div> : null}
    </div>
  );
}
