/*
 * The gallery of Koe's pixel fox in each phase of its life (the Mac's `KoePixelView`), each drawn still in that pose:
 * at rest, the greeting's ears up, a blink and each ear flicked, at the sizes the app draws it at. A grid: one column
 * per phase, one row per size, so the phases line up. The harness runs with reduced motion, so the fox of the window's
 * screens is always at rest; this page shows the poses the animation goes through. Its screens take it at scale 2, 1
 * and 1.5, where every art pixel is rounded to whole screen pixels. Then the empty home's greeting: the wave's two
 * frames, in the box a waving fox is drawn in. Its labels are development-only literals.
 */
import { KOE_FOX_AT_REST, KoeFox, type KoeFoxPose } from "@koe/shell";
import { Fragment } from "react";
import { type GallerySection, sample } from "./gallery";
import "./koeFox.css";

const PHASES: readonly { id: string; caption: string; pose: KoeFoxPose }[] = [
  { id: "rest", caption: "At rest", pose: KOE_FOX_AT_REST },
  { id: "ears-up", caption: "Greeting: ears up (1.2 s)", pose: { ...KOE_FOX_AT_REST, earsUp: true } },
  { id: "blink", caption: "Blink (0.12 s)", pose: { ...KOE_FOX_AT_REST, eyesClosed: true } },
  { id: "left-flick", caption: "Left ear flick (0.15 s)", pose: { ...KOE_FOX_AT_REST, leftEarFlick: true } },
  { id: "right-flick", caption: "Right ear flick (0.15 s)", pose: { ...KOE_FOX_AT_REST, rightEarFlick: true } },
];

/** The sizes the app draws it at: «About Koe», the welcome's tile, the sidebar's band and Koe's title. */
const SIZES: readonly { label: string; scale: number }[] = [
  { label: "About Koe (6 px)", scale: 6 },
  { label: "Welcome (4 px)", scale: 4 },
  { label: "Sidebar, title (1 px)", scale: 1 },
];

const phases: GallerySection = {
  id: "koe-fox",
  title: "Koe's phases",
  wide: true,
  render: () => (
    <>
      <p className="koe-fox-gallery-screen">Screen at {window.devicePixelRatio}×: art pixels rounded to whole screen pixels</p>
      <div className="koe-fox-gallery">
        <span />
        {PHASES.map((phase) => (
          <span key={phase.id} className="koe-fox-gallery-phase">
            {phase.caption}
          </span>
        ))}
        {SIZES.map((size) => (
          <Fragment key={size.scale}>
            <span className="koe-gallery-label">{size.label}</span>
            {PHASES.map((phase) => (
              <span key={phase.id} className="koe-fox-gallery-cell" {...sample("koe-fox", `${phase.id}-${size.scale}`)}>
                <KoeFox paws scale={size.scale} pose={phase.pose} />
              </span>
            ))}
          </Fragment>
        ))}
      </div>
    </>
  ),
};

/** The empty home's greeting (5 px): at rest in the wave's wider box, then each frame of the swing, ears up. */
const WAVE: readonly { id: string; caption: string; pose: KoeFoxPose }[] = [
  { id: "wave-rest", caption: "At rest", pose: KOE_FOX_AT_REST },
  { id: "wave-a", caption: "Wave, paw low (0.32 s)", pose: { ...KOE_FOX_AT_REST, earsUp: true, wave: 0 } },
  { id: "wave-b", caption: "Wave, paw high (0.32 s)", pose: { ...KOE_FOX_AT_REST, earsUp: true, wave: 1 } },
];

const wave: GallerySection = {
  id: "koe-fox-wave",
  title: "The empty home's greeting",
  wide: true,
  render: () => (
    <div className="koe-fox-gallery" data-phases={WAVE.length}>
      <span />
      {WAVE.map((phase) => (
        <span key={phase.id} className="koe-fox-gallery-phase">
          {phase.caption}
        </span>
      ))}
      <span className="koe-gallery-label">Home (5 px)</span>
      {WAVE.map((phase) => (
        <span key={phase.id} className="koe-fox-gallery-cell" {...sample("koe-fox", phase.id)}>
          <KoeFox paws wave scale={5} pose={phase.pose} />
        </span>
      ))}
    </div>
  ),
};

export const KOE_FOX_SECTIONS: readonly GallerySection[] = [phases, wave];
