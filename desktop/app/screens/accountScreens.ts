/*
 * The account's screens: Settings › KoeCode Pro signed out, waiting for the code,
 * without Pro and with it, «Añadir motor» refused without Pro, the engines kept out of view without Pro in Settings ›
 * Engines with the page of one, and the notice of engines out of view. Those marked `billing` run against
 * appsim (account.ts), which the runner starts for each capture with `--account`: the runner reads the sign-in code
 * from the simulated outbox and controls the subscription through the test endpoints.
 */
import { Account } from "@koe/account";
import { openAddEngine } from "@koe/engines";
import { BILLING_ORIGIN, HarnessAccountCore } from "./account";
import { devicesWorld } from "./enginesVoice";
import type { ScreenContext } from "./harness";
import type { ScreenEntry } from "./screens";

/** One of appsim's /_local/ calls, through the runner's route. */
async function control<T>(path: string, body: Record<string, unknown>): Promise<T> {
  const response = await fetch(`${BILLING_ORIGIN}${path}`, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });
  if (!response.ok) throw new Error(`${path}: ${response.status} ${await response.text()}`);
  return (await response.json()) as T;
}

/** Signs `account` in as `email`, with the code appsim mailed. */
async function signIn(account: Account, email: string): Promise<void> {
  await account.startSignIn(email);
  const { code } = await control<{ code: string }>("/_local/email/last", { email });
  await account.finishSignIn(code);
}

/** An account of `email` with Pro bought on the web; its id. */
async function bought(email: string): Promise<string> {
  return (await control<{ account_id: string }>("/_local/checkout", { plan: "yearly", email })).account_id;
}

async function accountSettings(ctx: ScreenContext, part: string): Promise<void> {
  ctx.app.navigate({ kind: "settings", category: "account" });
  await ctx.waitFor(`main[data-category="account"] .koe-account ${part}`);
  await ctx.settle();
}

/** Another app of the account: a phone signed in to it, so the list has more than this computer. */
async function phone(email: string): Promise<void> {
  const other = new Account({ core: new HarnessAccountCore("billing", "android"), label: "Pixel 8", locale: () => "en", openUrl: () => Promise.resolve() });
  await other.load();
  await signIn(other, email);
}

const signedOut = (world: { account: string }): void => {
  world.account = "signed_out";
};

export const ACCOUNT_SCREENS: readonly ScreenEntry[] = [
  ...["trial", "ending", "ended", "clock", "offline", "here", "other", "all", "sixth", "email", "waiting"].map((kind): ScreenEntry => ({
    name: "account-" + kind,
    billing: true,
    sample: (world) => {
      if (kind === "here" || kind === "all") devicesWorld(world);
      world.account = "billing";
    },
    open: async (ctx) => {
      const account = ctx.booted.account;
      const email = "ana@example.com";
      if (kind === "email") {
        await accountSettings(ctx, '[data-account="sign-in"]');
        document.querySelector<HTMLButtonElement>(".koe-account-actions button")!.click();
        await ctx.waitFor(".koe-account input[type=email]");
        return;
      }
      if (kind === "waiting") {
        await signIn(account, email);
        await accountSettings(ctx, '[data-account="get-pro"]');
        await ctx.waitFor(".koe-account [role=radio]");
        await account.getPro("yearly");
        await ctx.waitFor('[data-account="waiting"]');
        return;
      }
      const id = await bought(email);
      if (kind === "sixth") {
        for (const label of ["Pixel", "Tablet", "Estudio", "Portátil", "Pixel 8"]) {
          const other = new Account({
            core: new HarnessAccountCore("billing", label.startsWith("Pixel") ? "android" : label === "Tablet" ? "ipados" : "linux"),
            label,
            locale: () => "es",
            openUrl: async () => {},
          });
          await signIn(other, email);
        }
        await account.startSignIn(email);
        await accountSettings(ctx, '[data-account="code-sent"]');
        const { code } = await control<{ code: string }>("/_local/email/last", { email });
        const input = document.querySelector<HTMLInputElement>(".koe-code-input input")!;
        Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, code);
        input.dispatchEvent(new Event("input", { bubbles: true }));
        await ctx.waitFor("[role=dialog] input[type=radio]");
        return;
      }
      await phone(email);
      await control("/_local/subscription", { account_id: id, status: kind === "ended" ? "canceled" : kind === "trial" ? "trialing" : "active" });
      ctx.booted.hiddenEngines.dismiss();
      await signIn(account, email);
      if (kind === "clock" || kind === "offline") {
        const now = Date.now();
        Date.now = () => now + 4 * 86400000;
        await account.refresh();
      }
      await accountSettings(ctx, '[data-account="state"]');
      if (kind === "here" || kind === "all" || kind === "other") {
        const selector =
          kind === "all" ? '[data-account="devices"] .koe-account-actions button' : '[data-device="' + (kind === "here" ? "self" : "other") + '"] button';
        document.querySelector<HTMLButtonElement>(selector)!.click();
        await ctx.waitFor("[role=alertdialog]");
      }
    },
  })),
  // Signed out: the address first, «Send code», and what Pro is with the sign-in first.
  { name: "account-signed-out", sample: signedOut, open: (ctx) => accountSettings(ctx, '[data-account="sign-in"]') },
  // The code is on its way to the address: the field for it, «Sign In» and «Use another address».
  {
    name: "account-code",
    billing: true,
    sample: (world) => void (world.account = "billing"),
    open: async (ctx) => {
      await ctx.booted.account.startSignIn("sam@example.com");
      await accountSettings(ctx, '[data-account="code-sent"]');
    },
  },
  // Signed in to an account without Pro: «Get Pro», monthly or yearly, and the account's apps.
  {
    name: "account-no-pro",
    billing: true,
    sample: (world) => void (world.account = "billing"),
    open: async (ctx) => {
      await signIn(ctx.booted.account, "sam@example.com");
      await accountSettings(ctx, '[data-account="get-pro"]');
    },
  },
  // Signed in with Pro: renews on its date, «Manage Subscription», this computer and a phone.
  {
    name: "account-pro",
    billing: true,
    sample: (world) => void (world.account = "billing"),
    open: async (ctx) => {
      const id = await bought("sam@example.com");
      await control("/_local/subscription", { account_id: id, status: "active" });
      await phone("sam@example.com");
      await signIn(ctx.booted.account, "sam@example.com");
      await accountSettings(ctx, '[data-account="manage"]');
    },
  },
  // «Añadir motor» without Pro: several engines at once are Pro, and both ways lead to Settings › KoeCode Pro.
  {
    name: "account-pairing-refused",
    sample: signedOut,
    open: async (ctx) => {
      ctx.app.navigate({ kind: "settings", category: "engines" });
      await ctx.waitFor('main[data-category="engines"] section[data-section]');
      openAddEngine();
      await ctx.waitFor('.koe-add-engine[data-step="needs_pro"]');
    },
  },
  // Engines paired before, signed out: Settings › Engines lists them after the own one, «Needs Pro», never
  // connected (the notice they bring at launch, dismissed first; it has its own screen).
  {
    name: "engines-needs-pro",
    sample: (world) => {
      devicesWorld(world);
      signedOut(world);
    },
    open: async (ctx) => {
      await ctx.waitFor(".koe-hidden-engines");
      ctx.booted.hiddenEngines.dismiss();
      ctx.app.navigate({ kind: "settings", category: "engines" });
      await ctx.waitFor('main[data-category="engines"] [data-kind="hidden"]');
    },
  },
  // The page of one of them: why it is not used, «Iniciar sesión» and «Quitar».
  {
    name: "engine-page-needs-pro",
    sample: (world) => {
      devicesWorld(world);
      signedOut(world);
    },
    open: async (ctx) => {
      await ctx.waitFor(".koe-hidden-engines");
      ctx.booted.hiddenEngines.dismiss();
      const engine = ctx.booted.registry.hidden.value[0];
      if (engine === undefined) throw new Error("no engine is hidden");
      ctx.app.navigation.openEnginePage(engine.id);
      await ctx.waitFor('main[data-category="engines"] .koe-engine-page[data-kind="hidden"]');
    },
  },
  // Pro ended while engines were paired: the notice of engines out of view, over the window.
  {
    name: "account-pro-ended",
    billing: true,
    sample: (world) => {
      devicesWorld(world);
      world.account = "billing";
    },
    open: async (ctx) => {
      const id = await bought("sam@example.com");
      await signIn(ctx.booted.account, "sam@example.com");
      await control("/_local/subscription", { account_id: id, status: "canceled" });
      await ctx.booted.account.refresh();
      await ctx.waitFor(".koe-hidden-engines");
    },
  },
];
