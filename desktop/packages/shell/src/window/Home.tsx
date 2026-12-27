/*
 * The empty home: the window's centre once the engines said there is no session yet (`noSessionPlaceholder`). Koe
 * greets waving, with a short title and one line; under them the ways in, as cards side by side (one per row, with
 * the compact drawing, in a narrow window), each contributed by the feature it belongs to (`window.homeCards`), and
 * under the cards what else there is (`window.homeFoot`). Every card is a {@link HomeCard}, and every drawing comes
 * from the monorepo's one source of them, assets/home (its README), read where it is and never copied. The reference
 * declares Vite's glob import for every package that compiles this one.
 */
/// <reference path="../css.d.ts" />
import { useText } from "@koe/texts";
import { type ReactNode, useId } from "react";
import { Icon } from "../icons/Icon";
import type { IconName } from "../icons/symbols";
import { Button } from "../ui/Button";
import { KoeFox } from "../ui/KoeFox";
import { Slot } from "./Slot";
import "./Home.css";

/** The px of an art pixel of the greeting fox: 80 px across. */
const HOME_FOX_SCALE = 5;

/** The drawing of each way in: `<name>-*.svg` in assets/home. */
export type HomeArtName = "project" | "voice" | "phone";

/** The two sizes of every drawing: the full one, and the simpler one a narrow window shows. */
type HomeArtSize = "full" | "compact";

/** The size of each, in CSS px: the drawings' viewBox, shown at 1:1 (assets/home/README.md). */
export const HOME_ART_SIZE: Readonly<Record<HomeArtSize, { readonly width: number; readonly height: number }>> = {
  full: { width: 240, height: 128 },
  compact: { width: 120, height: 64 },
};

const SOURCE = "../../../../../assets/home/";
const files: Readonly<Record<string, string>> = import.meta.glob<string>("../../../../../assets/home/*.svg", { import: "default", eager: true });

/** The URL of a drawing in one size and appearance, from the source; a missing one fails at once, naming the file. */
function artFile(name: HomeArtName, size: HomeArtSize, theme: "light" | "dark"): string {
  const file = `${name}${size === "compact" ? "-compact" : ""}-${theme}.svg`;
  const url = files[SOURCE + file];
  if (url === undefined) throw new Error(`assets/home has no ${file}`);
  return url;
}

/** Every drawing's URLs, by name, size and appearance. */
export const HOME_ART: Readonly<Record<HomeArtName, Readonly<Record<HomeArtSize, { readonly light: string; readonly dark: string }>>>> = Object.fromEntries(
  (["project", "voice", "phone"] as const).map((name) => [
    name,
    Object.fromEntries((["full", "compact"] as const).map((size) => [size, { light: artFile(name, size, "light"), dark: artFile(name, size, "dark") }])),
  ]),
) as Record<HomeArtName, Record<HomeArtSize, { light: string; dark: string }>>;

/**
 * A way in's drawing, decorative: both sizes and both appearances, of which the style sheet shows the one of the
 * window's width and the theme the page shows (the light and dark switch of `SourceIcon`).
 */
export function HomeArt({ name }: { name: HomeArtName }): ReactNode {
  return (
    <span className="koe-home-art" aria-hidden="true">
      {(["full", "compact"] as const).map((size) => {
        const { width, height } = HOME_ART_SIZE[size];
        const art = HOME_ART[name][size];
        return (
          <span key={size} className="koe-icon-themed koe-home-art-image" data-size={size}>
            <img className="koe-icon-image koe-icon-light" src={art.light} width={width} height={height} alt="" draggable={false} />
            <img className="koe-icon-image koe-icon-dark" src={art.dark} width={width} height={height} alt="" draggable={false} />
          </span>
        );
      })}
    </span>
  );
}

/** The px of the done mark before a card's title. */
const HOME_DONE_ICON_SIZE = 16;

/** A card's button. */
export interface HomeCardAction {
  readonly label: string;
  readonly icon: IconName;
  readonly onClick: () => void;
  /** The filled, accent button of the main way in; the bordered one otherwise. */
  readonly primary?: boolean;
}

export interface HomeCardProps {
  /** Which way in it is (`data-card`). */
  readonly id: string;
  readonly art: HomeArtName;
  readonly title: string;
  /**
   * A name within the title (a device's), the one part of it cut short with an ellipsis when the title does not fit:
   * what comes before and after it («and 2 more») stays whole.
   */
  readonly titleName?: string;
  /** What the way in is, in one or two short lines. */
  readonly text: ReactNode;
  readonly action: HomeCardAction;
  /** The main way in: its edge and its drawing's ground in the accent. */
  readonly main?: boolean;
  /** Done: a green mark before the title (a phone already paired). */
  readonly done?: boolean;
  /** What the card paints after it, out of its area: the dialog its button opens, where nothing else paints it. */
  readonly children?: ReactNode;
}

/**
 * One way in of the empty home: its drawing, its title, its line and its button, which pressing anywhere on the
 * card presses too. For the keyboard and screen readers the button is the card's one stop, named by its label and
 * described by the card's title and line; the card is a group named by its title.
 */
export function HomeCard({ id, art, title, titleName, text, action, main = false, done = false, children }: HomeCardProps): ReactNode {
  const titleId = useId();
  const textId = useId();
  return (
    <>
      <section
        className="koe-home-card"
        data-card={id}
        data-main={main || undefined}
        role="group"
        aria-labelledby={titleId}
        // A press on the card is a press on its button. The button's own and any other control's are their own, and
        // so is one in what the card paints elsewhere (a dialog's), which reaches here through React, not the page.
        onClick={(event) => {
          const target = event.target as HTMLElement;
          if (event.currentTarget.contains(target) && target.closest("button, a, input") === null) action.onClick();
        }}
      >
        <div className="koe-home-card-art">
          <HomeArt name={art} />
        </div>
        <div className="koe-home-card-text">
          {/* Named by the title as it reads, whatever boxes its parts are drawn in. */}
          <h2 id={titleId} className="koe-home-card-title" aria-label={title}>
            {done && <Icon name="checkmark.circle.fill" size={HOME_DONE_ICON_SIZE} className="koe-home-card-done" />}
            <HomeCardTitle title={title} name={titleName} />
          </h2>
          <p id={textId} className="koe-home-card-line">
            {text}
          </p>
          <Button variant={action.primary ? "primary" : "default"} icon={action.icon} aria-describedby={`${titleId} ${textId}`} data-action={`home-${id}`} onClick={action.onClick}>
            {action.label}
          </Button>
        </div>
      </section>
      {children}
    </>
  );
}

/**
 * A card's title, cut short with an ellipsis where it does not fit: only in `name` when it has it. The parts beside
 * the name are boxes of their own, which would drop a space at their edge, so that space is a no-break one.
 */
function HomeCardTitle({ title, name }: { title: string; name: string | undefined }): ReactNode {
  const at = name === undefined || name === "" ? -1 : title.indexOf(name);
  if (name === undefined || at < 0) return <span>{title}</span>;
  const before = title.slice(0, at).replace(/ $/, "\u00a0");
  const after = title.slice(at + name.length).replace(/^ /, "\u00a0");
  return (
    <span data-name="">
      {before !== "" && <span>{before}</span>}
      <span className="koe-home-card-title-name">{name}</span>
      {after !== "" && <span>{after}</span>}
    </span>
  );
}

/** The px of the glyph of a {@link HomeTextSymbol}. */
const HOME_TEXT_SYMBOL_SIZE = 12;

/**
 * A button of the window drawn in a line of a card's text as it looks where it is, in a circle (the voice button,
 * the round wave of a session's chat bar), named for screen readers.
 */
export function HomeTextSymbol({ icon, label }: { icon: IconName; label: string }): ReactNode {
  return (
    <span className="koe-home-text-symbol" role="img" aria-label={label}>
      <Icon name={icon} size={HOME_TEXT_SYMBOL_SIZE} />
    </span>
  );
}

/** The empty home. */
export function HomeView(): ReactNode {
  const t = useText();
  return (
    <div className="koe-home" data-view="home">
      <div className="koe-home-page">
        <div className="koe-home-hero">
          <KoeFox scale={HOME_FOX_SCALE} paws wave className="koe-home-fox" />
          <h1 className="koe-home-title">{t("home_title")}</h1>
          <p className="koe-home-lede">{t("home_subtitle")}</p>
        </div>
        <Slot id="window.homeCards" ctx={{}} />
        <Slot id="window.homeFoot" ctx={{}} />
      </div>
    </div>
  );
}
