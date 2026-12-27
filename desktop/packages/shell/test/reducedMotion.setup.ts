/*
 * The tests of the packages that draw Koe's fox run with reduced motion, as the screenshot harness does: the fox stays
 * at rest and starts no timer, so no test depends on the real clock through it (its ears up, a blink). jsdom has no
 * `matchMedia`; this one answers only the reduced-motion query, and no other query matches. A test of the animation
 * stubs `matchMedia` itself (KoeFox.test.tsx); `vi.unstubAllGlobals` brings this one back.
 *
 * Set up for shell, sessions, engines, project and the app (their vitest.config.ts).
 */
const REDUCED_MOTION = "(prefers-reduced-motion: reduce)";

// A test file in Node's environment (`@vitest-environment node`) has no window and draws nothing.
if (typeof window !== "undefined") {
  window.matchMedia = (query: string): MediaQueryList => ({
    matches: query === REDUCED_MOTION,
    media: query,
    onchange: null,
    addEventListener: () => {},
    removeEventListener: () => {},
    addListener: () => {},
    removeListener: () => {},
    dispatchEvent: () => false,
  });
}
