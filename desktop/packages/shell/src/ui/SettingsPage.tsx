import type { ComponentPropsWithRef, ReactNode } from "react";
import { classes } from "./types";
import "./SettingsPage.css";

export interface SettingsPageProps extends ComponentPropsWithRef<"div"> {
  /** The groups of the page, usually `FormGroup`s. */
  children?: ReactNode;
}

/**
 * A settings page (apple/macOS/Views/Settings/SettingsView.swift): a scroll area holding one column centred at
 * most 550 px wide (`--koe-settings-w`) with the Mac's default 20 px padding around it. The groups stack 20 px apart.
 *
 * `className`, the other attributes and `ref` go on the root, which is the scroll area.
 */
export function SettingsPage({ className, children, ...rest }: SettingsPageProps) {
  return (
    <div {...rest} className={classes("koe-ui-settings-page", className)}>
      <div className="koe-ui-settings-page-column">{children}</div>
    </div>
  );
}
