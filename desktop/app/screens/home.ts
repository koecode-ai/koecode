/*
 * The screens of the empty home, the window before there is any session (window/Home.tsx and the cards the features
 * put in it): with no device paired and with some, at the harness's window and at a narrow one where the cards go one
 * per row, at scale 1 where the drawings must keep to the pixel grid, with the keyboard's focus on a card, and each
 * card's dialog open. The Mac has no empty home yet to compare it with.
 */
import { fixedPairingWindow } from "./enginesVoice";
import type { ScreenContext } from "./harness";
import { SAMS_TABLET, type SampleWorld } from "./sample";
import type { ScreenEntry } from "./screens";

/** A narrow window: the centre under the width of three cards side by side. */
const HOME_NARROW_WINDOW = { width: 760, height: 780 } as const;

/** The harness's window (1280×800) at scale 1, Linux's and Windows' at 100 %. */
const HOME_1X_WINDOW = { width: 1280, height: 800, scale: 1 } as const;

/** Nothing yet: no project, no session but Koe's, nothing selected. The phone paired unless `devices` says. */
function emptyWorld(world: SampleWorld, devices: "none" | "one" | "two" = "one"): void {
  world.projects = [];
  world.sessions = world.sessions.filter((session) => session.role === "orchestrator");
  world.chat = [];
  world.waiting = [];
  world.stores["shell"] = { ...world.stores["shell"], selected: undefined };
  if (devices === "none") world.devices.devices.splice(0);
  if (devices === "two") world.devices.devices.push(SAMS_TABLET);
}

/** The home, once the phone card has its devices' answer (its button says which state it is in). */
async function home(ctx: ScreenContext, linked: boolean): Promise<void> {
  await ctx.waitFor(`.koe-session[data-empty="home"] .koe-home-card[data-card="phone"]${linked ? " .koe-home-card-done" : ""}`);
  await ctx.waitFor('.koe-home-card[data-card="project"] .koe-home-art img');
  await ctx.settle();
}

export const HOME_SCREENS: readonly ScreenEntry[] = [
  // No device paired: «Pair your phone» with «Show QR code».
  { name: "home", sample: (world) => emptyWorld(world, "none"), open: (ctx) => home(ctx, false) },
  // The phone paired: its name, done, «Paired…» and «Pair another device».
  { name: "home-linked", sample: (world) => emptyWorld(world), open: (ctx) => home(ctx, true) },
  // At scale 1: every drawing at 1:1 on whole pixels, whatever the cards' width.
  { name: "home-1x", window: HOME_1X_WINDOW, sample: (world) => emptyWorld(world, "none"), open: (ctx) => home(ctx, false) },
  // The keyboard's focus on a card: its button's ring, the card's one stop.
  { name: "home-focus", focus: '[data-action="home-voice"]', sample: (world) => emptyWorld(world, "none"), open: (ctx) => home(ctx, false) },
  // The narrow window: one card per row with the compact drawings; then with two devices, the connected one named
  // («Sam's phone and 1 more», as the sidebar's indicator).
  { name: "home-narrow", window: HOME_NARROW_WINDOW, sample: (world) => emptyWorld(world, "none"), open: (ctx) => home(ctx, false) },
  { name: "home-narrow-linked", window: HOME_NARROW_WINDOW, sample: (world) => emptyWorld(world, "two"), open: (ctx) => home(ctx, true) },
  // «New project…»: the form the sidebar's «+» opens.
  {
    name: "home-new-project",
    sample: (world) => emptyWorld(world, "none"),
    open: async (ctx) => {
      await home(ctx, false);
      await ctx.click('[data-action="home-project"]');
      await ctx.waitFor(".koe-new-project");
      await ctx.settle();
    },
  },
  // «How voice works»: the guide on «Talking to the agent».
  {
    name: "home-voice-guide",
    sample: (world) => emptyWorld(world, "none"),
    open: async (ctx) => {
      await home(ctx, false);
      await ctx.click('[data-action="home-voice"]');
      await ctx.waitFor('[data-dialog="guide"] [data-guide-shown="voice"]');
      await ctx.settle();
    },
  },
  // «Show QR code»: «Pair device» with its QR.
  {
    name: "home-link-phone",
    sample: (world) => {
      emptyWorld(world, "none");
      fixedPairingWindow(world);
    },
    open: async (ctx) => {
      await home(ctx, false);
      await ctx.click('[data-action="home-phone"]');
      await ctx.waitFor('.koe-link-device[data-phase="open"] svg, .koe-link-device[data-phase="open"] img, .koe-link-device[data-phase="open"] canvas');
      await ctx.settle();
    },
  },
];
