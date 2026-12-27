import type { ComponentPropsWithRef, ReactNode } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { type Tint, classes, tintStyle } from "./types";
import "./Onboarding.css";

const present = (node: ReactNode) => node !== undefined && node !== null && node !== false;

/** The px size of the symbol over an onboarding page (--koe-onboarding-symbol). */
export const ONBOARDING_SYMBOL_SIZE = 70;

/** Which way the pages moved last: the new page slides in from that side. */
export type OnboardingDirection = "forward" | "back";

export interface OnboardingFrameProps extends ComponentPropsWithRef<"div"> {
  /** The page on screen; give it a `key` per page so it slides in when it changes. */
  children?: ReactNode;
  /** The navigation pinned at the bottom, an {@link OnboardingBar}. */
  bar: ReactNode;
  /** Which way the last change went; none on the first page shown, which then does not move. */
  direction?: OnboardingDirection | undefined;
}

/**
 * The window of a first launch (apple/macOS/Views/OnboardingView.swift): the current page, which takes the
 * height and scrolls when it does not fit, over the navigation bar pinned at the bottom. A new page slides in from
 * the side it came from (`.easeInOut(duration: 0.3)`), and with reduced motion it just appears.
 *
 * `className`, the other attributes and `ref` go on the frame's `<div>`.
 */
export function OnboardingFrame({ children, bar, direction, className, ...rest }: OnboardingFrameProps) {
  return (
    <div {...rest} className={classes("koe-ui-onboarding", className)}>
      <div className="koe-ui-onboarding-content" data-direction={direction}>
        {children}
      </div>
      {bar}
    </div>
  );
}

export interface OnboardingBarProps extends Omit<ComponentPropsWithRef<"div">, "children"> {
  /** How many pages there are: one dot each. */
  pages: number;
  /** The page on screen, from 0. */
  current: number;
  /** What the dots say to a screen reader, such as «Página 2 de 5». */
  pageLabel: string;
  /** The way back at the leading edge, a default `Button`; none on the first page. */
  previous?: ReactNode;
  /** The page's way forward at the trailing edge, a primary `Button`. */
  forward: ReactNode;
}

/**
 * The welcome's navigation (OnboardingView.swift): [Previous] at the leading edge, one 8 px dot per page
 * in the centre, 8 apart (the current one in the accent, the others secondary at 30 %), and the page's forward
 * action at the trailing edge, with 40 px at the sides and 30 px below. Both ends take the same width, so the dots
 * stay centred whether [Previous] is there or not.
 *
 * `className`, the other attributes and `ref` go on the bar's `<div>`.
 */
export function OnboardingBar({ pages, current, pageLabel, previous, forward, className, ...rest }: OnboardingBarProps) {
  return (
    <div {...rest} className={classes("koe-ui-onboarding-bar", className)}>
      <div className="koe-ui-onboarding-bar-start">{previous}</div>
      <div className="koe-ui-onboarding-dots" role="img" aria-label={pageLabel}>
        {Array.from({ length: pages }, (_, i) => (
          <span key={i} className="koe-ui-onboarding-dot" data-current={i === current ? "true" : undefined} />
        ))}
      </div>
      <div className="koe-ui-onboarding-bar-end">{forward}</div>
    </div>
  );
}

/** `page` fills the welcome's page with 40 px around it; `inset` sits in a dialog's body, with no padding of its own. */
export type OnboardingPageInset = "page" | "inset";

export interface OnboardingPageProps extends Omit<ComponentPropsWithRef<"div">, "title"> {
  /** `page` unless said. */
  place?: OnboardingPageInset | undefined;
  /** A large symbol over the title, 70 px. */
  symbol?: IconName | undefined;
  /** Art over the title in place of a symbol: the welcome's first page shows the app icon with Koe. */
  art?: ReactNode;
  /** The symbol's colour; the accent unless said. */
  symbolTint?: Tint | undefined;
  /** The page's title, an `h1` at the onboarding title size (38 px bold); none in a dialog, which has its own. */
  title?: ReactNode;
  /** A line under the title, title2 in secondary text. */
  subtitle?: ReactNode;
  /** The rest of the page, under the subtitle. */
  children?: ReactNode;
}

/**
 * A page of the welcome or the voice test (OnboardingView.swift; apple/Shared/Views/VoiceTestView.swift):
 * a column centred both ways with 40 px around it, 16 apart: the symbol, the title, the subtitle and the content.
 *
 * `className`, the other attributes and `ref` go on the page's `<div>`.
 */
export function OnboardingPage({ place = "page", art, symbol, symbolTint, title, subtitle, children, className, style, ...rest }: OnboardingPageProps) {
  return (
    <div {...rest} className={classes("koe-ui-onboarding-page", className)} data-place={place} style={tintStyle(symbolTint, style)}>
      {art ?? null}
      {symbol === undefined ? null : <Icon name={symbol} size={ONBOARDING_SYMBOL_SIZE} className="koe-ui-onboarding-symbol" />}
      {present(title) ? <h1 className="koe-ui-onboarding-title">{title}</h1> : null}
      {present(subtitle) ? <p className="koe-ui-onboarding-subtitle">{subtitle}</p> : null}
      {children}
    </div>
  );
}
