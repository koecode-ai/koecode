/*
 * The gallery of the shared controls: sections of labelled samples, drawn instead of the window by a harness screen.
 * Each sample carries `data-gallery-sample="<section>/<sample>"`, so a screen can focus one and a capture can be
 * measured against it. A development-only page: its labels are not app texts (it lives outside src/).
 *
 * A file of sections exports `GallerySection`s; a screen of screens.ts is `galleryScreen(name, sections, options)`.
 */
import { type ReactNode, createElement } from "react";
import type { ScreenEntry } from "../screens";
import "./gallery.css";

/** One section of the gallery: a titled group of samples. */
export interface GallerySection {
  /** kebab-case; the first part of its samples' `data-gallery-sample`. */
  readonly id: string;
  readonly title: string;
  readonly render: () => ReactNode;
  /** Spans the whole width instead of one column. */
  readonly wide?: boolean;
}

/** The attribute that names a sample of `section`; spread it on the primitive itself. */
export function sample(section: string, name: string): { "data-gallery-sample": string } {
  return { "data-gallery-sample": `${section}/${name}` };
}

/** The selector of the sample `name` of `section`. */
export function sampleSelector(section: string, name: string): string {
  return `[data-gallery-sample="${section}/${name}"]`;
}

/** A labelled row of samples. */
export function GalleryRow({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="koe-gallery-row">
      <span className="koe-gallery-label">{label}</span>
      <div className="koe-gallery-cells">{children}</div>
    </div>
  );
}

/**
 * One sample with a caption under it, for samples that show no text of their own (a dot, a count) or whose edge case
 * needs naming. `narrow` gives it a small fixed width, so a long label has to truncate.
 */
export function GalleryCell({ caption, narrow, children }: { caption?: string; narrow?: boolean; children: ReactNode }) {
  return (
    <span className="koe-gallery-cell" data-narrow={narrow === true ? "true" : undefined}>
      <span className="koe-gallery-cell-sample">{children}</span>
      {caption === undefined ? null : <span className="koe-gallery-caption">{caption}</span>}
    </span>
  );
}

/** A box with the content background, for samples that fill their parent (a panel's empty state). */
export function GalleryPanel({ children }: { children: ReactNode }) {
  return <div className="koe-gallery-panel">{children}</div>;
}

/** The sections, in a grid of columns over the window background. */
export function Gallery({ sections }: { sections: readonly GallerySection[] }) {
  return (
    <div className="koe-gallery">
      {sections.map((section) => (
        <section key={section.id} className="koe-gallery-section" data-gallery-section={section.id} data-wide={section.wide === true ? "true" : undefined}>
          <h2 className="koe-gallery-title">{section.title}</h2>
          {section.render()}
        </section>
      ))}
    </div>
  );
}

/**
 * A harness screen that draws `sections`, with `focus` focused and the pointer on `hover` before the shot (selectors,
 * usually `sampleSelector(…)`).
 */
export function galleryScreen(name: string, sections: readonly GallerySection[], options: { focus?: string; hover?: string } = {}): ScreenEntry {
  return {
    name,
    render: () => createElement(Gallery, { sections }),
    ...(options.focus === undefined ? {} : { focus: options.focus }),
    ...(options.hover === undefined ? {} : { hover: options.hover }),
  };
}
