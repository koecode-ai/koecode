/*
 * The screens of Settings, the welcome, pairing and voice (the engines and voice packages): the Settings categories
 * with their grouped forms, the session's chat bar in each voice state, every welcome page, the pairing dialogs and
 * the voice test. Each is compared with the Mac in The voice screens show the whole session as
 * ventana-completa-mac.png: the Agent tab on its terminal under its status bar («Listo», «Modo voz») and the bar.
 */
import type { SettingsCategory } from "@koe/shell";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey } from "@koe/state";
import { engineServices, linkDeviceFor } from "@koe/engines";
import { FakeEngineSettings, FakeLocalNetwork, FakeRemoteAccess } from "@koe/engines/testing";
import { FakeRpcError, fakeMethod } from "@koe/testing";
import { type CatalogAgent, type PairingOpenResult, RpcMethods } from "@koecode/koewire";
import { type MissingModel, VoiceError, VoiceState, type VoiceUiState } from "@koe/voice";
import { SAMPLE_NOW } from "./clock";
import type { ScreenContext } from "./harness";
import { ORBIT_MAIN, REMOTE_ENGINE_ID, SAMS_PHONE, SAMS_TABLET, type SampleWorld, remoteWorld } from "./sample";
import type { ScreenEntry } from "./screens";
import { harnessVoice, showModelsNeeded, showVoice } from "./voice";
import { agentsDomain, sampleAgentSettings } from "./agents";

/** The session whose bar the voice screens show. */
const ORBIT_MAIN_REF: SessionRef = { engineId: OWN_ENGINE_ID, sessionId: ORBIT_MAIN };

/**
 * The world of Settings › Devices: the own engine, «build-box» connected, «media-server» that nothing answers,
 * «old-laptop» (or `forgottenName`) that forgot this computer, and two paired devices, the phone connected and the
 * tablet not.
 */
export function devicesWorld(world: SampleWorld, forgottenName = "old-laptop"): void {
  world.remote = remoteWorld();
  world.offlineEngines.push({ engineId: "5a3e1c7d-4d6b-4a8c-9e0f-2b3c4d5e6f70", engineName: "media-server", hosts: ["192.0.2.30"], port: 7443, spkiPin: "cd".repeat(32) });
  world.stores["engines"] = {
    forgotten: [{ id: "5a3e1c7d-5e7c-4b9d-8f1a-3c4d5e6f7081", name: forgottenName, hosts: ["192.0.2.40"], port: 8765, spkiPin: "ef".repeat(32), addedAt: SAMPLE_NOW - 40 * 86_400_000 }],
  };
  world.devices.devices.push(SAMS_TABLET);
}

/**
 * The sidebar's group of the engine that forgot this computer, once its header reads: the name is cut only when it
 * alone is wider than the header, and the state is never cut. It fails naming what it found otherwise.
 */
async function forgottenGroup(ctx: ScreenContext): Promise<void> {
  const header = await ctx.waitFor(".koe-sidebar .koe-engine-forgotten .koe-engine-header");
  await document.fonts.ready;
  await ctx.settle();
  const name = header.querySelector<HTMLElement>(".koe-engine-name")!;
  const status = header.querySelector<HTMLElement>(".koe-engine-status")!;
  const style = getComputedStyle(header);
  const line = header.clientWidth - parseFloat(style.paddingLeft) - parseFloat(style.paddingRight);
  if (name.scrollWidth > name.clientWidth && name.scrollWidth <= line) {
    throw new Error(`«${name.textContent}» is cut to ${name.clientWidth} px though its ${name.scrollWidth} px fit the header's ${line} px`);
  }
  if (status.scrollWidth > status.clientWidth || status.getBoundingClientRect().width > line + 0.5) {
    throw new Error(`«${status.textContent}» is cut or wider than the header's ${line} px`);
  }
}

/** The versions the welcome's installed agents declare; the engine reads no other's. */
const WELCOME_VERSIONS: Readonly<Record<string, string>> = { claude_code: "2.1.340", codex: "0.176.0", opencode: "2.5.1" };

/** The page the engine gives to install each agent it ships with (`install_url`). */
const INSTALL_PAGES: Readonly<Record<string, string>> = {
  claude_code: "https://code.claude.com/docs/en/setup",
  opencode: "https://opencode.ai/docs",
  codex: "https://github.com/openai/codex",
  gemini: "https://github.com/google-gemini/gemini-cli",
  antigravity: "https://antigravity.google/product/antigravity-cli/",
  copilot: "https://github.com/github/copilot-cli",
  grok: "https://x.ai/cli",
};

/** The own engine's whole catalogue, in its order, with `installed` the agents found on the computer. */
function welcomeCatalog(installed: readonly string[]): CatalogAgent[] {
  const names: readonly [string, string][] = [
    ["claude_code", "Claude Code"],
    ["opencode", "OpenCode"],
    ["codex", "Codex"],
    ["gemini", "Gemini CLI"],
    ["antigravity", "Antigravity CLI"],
    ["copilot", "GitHub Copilot"],
    ["grok", "Grok Build"],
    ["qwen", "Qwen Code"], ["kimi", "Kimi CLI"], ["mistral-vibe", "Mistral Vibe"], ["goose", "Goose"],
    ["cline", "Cline"], ["kiro", "Kiro CLI"], ["junie", "Junie"], ["auggie", "Auggie"],
  ];
  return names.map(([id, name]) => ({
    id,
    name,
    provider: id === "claude_code" || id === "opencode" || id === "codex" ? id : "acp",
    origin: "included",
    installed: installed.includes(id),
    ...(installed.includes(id) && WELCOME_VERSIONS[id] !== undefined ? { version: WELCOME_VERSIONS[id] } : {}),
    login: "unchecked",
    installUrl: INSTALL_PAGES[id] ?? `https://example.com/agents/${id}`,
  }));
}

/**
 * The welcome from its first page, on a computer that has not seen it: the own engine's catalogue with `installed`
 * found (Claude Code and Codex unless said), and its agent settings, whose default agent is the engine's own rule.
 */
export function welcomeWorld(world: SampleWorld, installed: readonly string[] = ["claude_code", "codex"]): void {
  world.stores["shell"] = {};
  const catalog = welcomeCatalog(installed);
  const sessionAgent = installed.includes("claude_code") ? "claude_code" : (installed[0] ?? "claude_code");
  world.extraDomains.push(agentsDomain(catalog, { ...sampleAgentSettings(), sessionAgent, planAgent: sessionAgent }));
}

/** The pairing window the own engine opens: always the same PIN and link, so captures do not change between runs. */
export function fixedPairingWindow(world: SampleWorld, tunnel = false, expired = false): void {
  const devices = world.devices;
  devices.methods[RpcMethods.PairingOpen.name] = fakeMethod(RpcMethods.PairingOpen, (): PairingOpenResult => ({
    relayState: tunnel ? "running" : "off",
    pin: "418093",
    link: `koecode://pair?${tunnel ? "tc=tcsample&" : ""}h=${devices.hosts.join(",")}&p=${devices.port}&fp=${"ab".repeat(32)}&t=5ca1ab1e0ddba11c0ffee0ddf00dcafe&n=sam-workstation`,
    expiresAt: expired ? SAMPLE_NOW - 1 : SAMPLE_NOW + 4 * 60_000 + 32_000,
  }));
}

/**
 * The own engine with its connections from the local network off, as it comes: no port, so its pairing window has no
 * PIN and its link no hosts (a fixed window, so the QR is the same on every run).
 */
function localNetworkOff(world: SampleWorld): void {
  const localNetwork = new FakeLocalNetwork();
  world.extraDomains.push(localNetwork);
  const devices = world.devices;
  devices.localNetwork = localNetwork;
  devices.methods[RpcMethods.PairingOpen.name] = fakeMethod(RpcMethods.PairingOpen, () => ({
    pin: localNetwork.listening ? "418093" : "",
    link: `koecode://pair?h=${localNetwork.listening ? devices.hosts.join(",") : ""}&tc=tcsample&p=${devices.port}&fp=${"ab".repeat(32)}&t=5ca1ab1e0ddba11c0ffee0ddf00dcafe&n=sam-workstation`,
    expiresAt: SAMPLE_NOW + 4 * 60_000 + 32_000,
  }));
}

/** «orbit main» resting: its agent is idle, so the bar shows no stop. */
function orbitIdle(world: SampleWorld): void {
  world.sessions = world.sessions.map((s) => (s.id === ORBIT_MAIN ? { ...s, activity: "idle" } : s));
}

/** Opens Settings on `category` and waits for its sections. */
async function settings(ctx: ScreenContext, category: SettingsCategory): Promise<void> {
  ctx.app.navigate({ kind: "settings", category });
  await ctx.waitFor(`main[data-category="${category}"] section[data-section]`);
}

/**
 * Opens the Agent tab of «orbit main» on its terminal, as the Mac's window opens (ventana-completa-mac.png), and waits
 * for its status bar, its terminal's last line and its bar.
 */
async function orbitBar(ctx: ScreenContext): Promise<void> {
  ctx.app.dispatcher.chooseAgentTerminal(ORBIT_MAIN_REF, true);
  await ctx.openSession(ORBIT_MAIN, "agent");
  await ctx.waitFor(`.koe-chat-bar[data-ref="${refKey(ORBIT_MAIN_REF)}"]`);
  await ctx.waitFor('.koe-agent-tab .koe-slot[data-slot="session.agentStatus"] .koe-status-bar-session');
  const rows = await ctx.waitFor('.koe-terminal[data-slot="agent"] .xterm-rows');
  await ctx.waitUntil(() => (rows.textContent ?? "").includes("1.19.5"), "the agent's terminal drawn");
}

/** A voice screen: «orbit main» with voice in `changes`, waiting for `ready` in its bar. */
function voiceScreen(name: string, changes: Partial<VoiceUiState> | null, ready: string, o: { busy?: boolean; models?: readonly MissingModel[] } = {}): ScreenEntry {
  return {
    name,
    ...(o.busy === true ? {} : { sample: orbitIdle }),
    open: async (ctx) => {
      await orbitBar(ctx);
      if (changes !== null) showVoice(ORBIT_MAIN_REF, changes);
      if (o.models !== undefined) showModelsNeeded(ORBIT_MAIN_REF, o.models);
      await ctx.settle();
      // The notes float at the foot of the session's panels, the rest is in the bar.
      await ctx.waitFor(`.koe-chat-bar ${ready}, .koe-chat-bar-notes ${ready}`);
    },
  };
}

/** Types `value` into the React-controlled `input`, as the user does. */
function type(input: HTMLInputElement, value: string): void {
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")?.set?.call(input, value);
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

/** Goes through the welcome until page `page` (the start page's «Empezar», then «Siguiente»). */
async function welcomePage(ctx: ScreenContext, page: string): Promise<void> {
  await ctx.waitFor('.koe-welcome-page[data-page="start"]');
  await ctx.click('.koe-welcome [data-action="start"]');
  while (document.querySelector(`.koe-welcome-page[data-page="${page}"]`) === null) {
    if (document.querySelector('.koe-welcome [data-action="next"]') === null) throw new Error(`no welcome page ${page}`);
    await ctx.waitUntil(() => document.querySelector<HTMLButtonElement>('.koe-welcome [data-action="next"]')?.disabled === false, "«Siguiente» enabled");
    await ctx.click('.koe-welcome [data-action="next"]');
  }
}

/** The models voice lacks in the note screen: the recognizer half downloaded, a voice not yet. */
const MISSING: readonly MissingModel[] = [
  {
    model: { id: "recognizer-sample", kind: "recognizer", downloadBytes: 480_000_000, installedBytes: 640_000_000, voices: [], state: { kind: "downloading", bytes: 212_000_000, totalBytes: 480_000_000 } },
    voiceName: null,
  },
  { model: { id: "voices-sample", kind: "voice", downloadBytes: 320_000_000, installedBytes: 350_000_000, voices: ["ava"], state: { kind: "absent" } }, voiceName: "Ava" },
];

export const ENGINES_VOICE_SCREENS: readonly ScreenEntry[] = [
  // Settings › Devices scrolled to the paired devices: the status row, the phone (connected) and the tablet.
  {
    name: "settings-devices",
    sample: devicesWorld,
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.waitUntil(() => document.querySelectorAll(".koe-device-row").length === 2, "two paired devices");
      document.querySelector('.koe-devices')?.scrollIntoView({ block: "start" });
      await ctx.settle();
    },
  },
  // Settings › Engines › Connections of an own engine with no device paired: on by default, it opens nothing until
  // a device pairs, so the card says off and why.
  {
    name: "settings-remote-access-waiting",
    sample: (world) => {
      world.devices.devices.splice(0);
      localNetworkOff(world);
      world.extraDomains.push(
        new FakeRemoteAccess({
          state: "off",
          reason: { code: "remote_waiting_for_device", text: "Remote access turns on when you pair a device." },
        }),
      );
    },
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.waitFor('[data-part="connections"] .koe-remote-access[data-remote-access-state="off"]');
      await ctx.waitFor('[data-part="connections"] [data-fact="reason"]');
      document.querySelector('[data-part="connections"]')?.scrollIntoView({ block: "start" });
      await ctx.settle();
    },
  },
  // Settings › Help and About: versions, updates, guide, release notes, licenses and audio diagnostics (each engine's settings are on its page in Settings › Engines).
  { name: "settings-help", open: (ctx) => settings(ctx, "help") },
  // The sidebar's group of «old-laptop», which no longer recognizes this computer: its name whole, as the other
  // engines' headers, its state after it or under it when both do not fit, then «Volver a emparejar» and «Quitar».
  { name: "sidebar-engine-forgotten", sample: devicesWorld, open: forgottenGroup },
  // The same with a name wider than the sidebar: the name cut at its end on its own line, its state whole under it.
  {
    name: "sidebar-engine-forgotten-long",
    sample: (world) => devicesWorld(world, "sams-old-laptop-in-the-design-studio-upstairs"),
    open: forgottenGroup,
  },

  // The bar of «orbit main» over its terminal in each voice state.
  voiceScreen("voice-off", null, '[data-action="activate-voice"]'),
  voiceScreen("voice-starting", { state: VoiceState.Initializing, claiming: true }, '[data-initializing="true"]'),
  voiceScreen("voice-ready", { state: VoiceState.ListeningReady }, '[data-tone="ready"]'),
  voiceScreen("voice-hearing", { state: VoiceState.Capturing, level: 0.7, partial: "Add a test for two edits made" }, '[data-tone="hearing"]'),
  // The agent works: the stop shows, and «Finalizar» is orange.
  voiceScreen("voice-busy", { state: VoiceState.WaitingForAgent }, '[data-action="stop"]', { busy: true }),
  // A reply read aloud: «Saltar» shows.
  voiceScreen("voice-speaking", { state: VoiceState.Speaking }, '[data-action="skip"]'),
  voiceScreen("voice-muted", { state: VoiceState.ListeningReady, micMuted: true, speakerMuted: true }, '[data-tone="off"]'),
  // Notes over the bar: the models voice lacks (one downloading) and a failure.
  voiceScreen("voice-note", { state: VoiceState.Error, running: false, error: VoiceError.message("The microphone stopped sending sound.") }, '[data-note="error"]', { models: MISSING }),

  // The welcome's pages after the first one, and the voice test in it. «Tus agentes»: Claude Code (the
  // default) and Codex installed; the same with «Ver otros agentes» open; nothing installed; the engine still
  // starting, and failed.
  { name: "welcome-agents", sample: (world) => welcomeWorld(world), open: (ctx) => welcomeAgents(ctx, "found") },
  {
    name: "welcome-agents-others",
    sample: (world) => welcomeWorld(world),
    open: async (ctx) => {
      await welcomeAgents(ctx, "found");
      await ctx.click('.koe-welcome-agents [data-action="other-agents"]');
      await ctx.waitFor('.koe-welcome-agents [data-list="others"] [data-agent="grok"]');
    },
  },
  { name: "welcome-agents-none", sample: (world) => welcomeWorld(world, []), open: (ctx) => welcomeAgents(ctx, "none") },
  {
    name: "welcome-agents-none-others",
    sample: (world) => welcomeWorld(world, []),
    open: async (ctx) => {
      await welcomeAgents(ctx, "none");
      await ctx.click("[data-action=other-agents]");
      await ctx.waitFor("[data-list=others] [data-agent=grok]");
    },
  },
  {
    name: "welcome-agents-searching",
    sample: (world) => {
      welcomeWorld(world);
      world.ownEngine = "starting";
    },
    open: (ctx) => welcomeAgents(ctx, "searching"),
  },
  {
    name: "welcome-agents-engine-failed",
    sample: (world) => {
      welcomeWorld(world);
      world.ownEngine = "failed";
    },
    open: (ctx) => welcomeAgents(ctx, "engine_failed"),
  },
  {
    name: "welcome-voice-test-loading",
    sample: (world) => {
      welcomeWorld(world);
      harnessVoice.holdLoad = true;
    },
    open: async (ctx) => {
      await welcomePage(ctx, "voice-test");
      await ctx.waitFor('.koe-voice-test[data-phase="Loading"] [role="progressbar"]');
    },
  },
  // The voice not downloaded yet: offered, downloading (both models on their way), installing, and its download cut.
  ...(["absent", "downloading", "installing", "failed"] as const).map((download) => ({
    name: download === "absent" ? "welcome-voice-test-download" : `welcome-voice-test-${download}`,
    sample: (world: SampleWorld) => {
      welcomeWorld(world);
      harnessVoice.download = download;
    },
    open: async (ctx: ScreenContext) => {
      await welcomePage(ctx, "voice-test");
      await ctx.waitFor(`.koe-voice-test[data-phase="NeedsModels"][data-download="${download}"]`);
    },
  })),
  {
    name: "welcome-voice-test-denied",
    sample: (world) => { welcomeWorld(world); harnessVoice.denied = true; },
    open: async (ctx) => {
      await welcomePage(ctx, "voice-test");
      await ctx.waitFor(".koe-voice-test[data-phase=MicDenied]");
    },
  },
  { name: "welcome-voice-test", sample: welcomeWorld, open: (ctx) => welcomeVoiceTest(ctx) },
  {
    name: "welcome-voice-test-listening",
    sample: (world) => {
      welcomeWorld(world);
      harnessVoice.holdCapture = true;
    },
    open: async (ctx) => {
      await welcomeVoiceTest(ctx);
      await ctx.click('[data-action="start-test"]');
      await ctx.waitFor('.koe-voice-test[data-phase="Listening"]');
    },
  },
  {
    name: "welcome-voice-test-completed",
    sample: welcomeWorld,
    open: async (ctx) => {
      await welcomeVoiceTest(ctx);
      await ctx.click('[data-action="start-test"]');
      await ctx.waitFor('.koe-voice-test[data-phase="Completed"]');
    },
  },
  {
    name: "welcome-link-phone",
    sample: welcomeWorld,
    open: async (ctx) => {
      await welcomePage(ctx, "engines.link-phone");
      await ctx.waitFor('[data-action="link-phone"]');
      await ctx.waitUntil(() => [...document.querySelectorAll<HTMLImageElement>(".koe-link-phone-stores img")].every((img) => img.complete && img.naturalWidth > 0), "the stores' badges loaded");
    },
  },
  {
    name: "welcome-pair",
    sample: (world) => { welcomeWorld(world); fixedPairingWindow(world, true); },
    open: async (ctx) => {
      await welcomePage(ctx, "engines.link-phone");
      await ctx.click("[data-action=link-phone]");
      await ctx.waitFor(".koe-link-device-pin");
    },
  },
  {
    name: "welcome-finish-no-agent",
    sample: (world) => {
      welcomeWorld(world, []);
      world.devices.devices.splice(0);
    },
    open: (ctx) => welcomePage(ctx, "finish"),
  },
  {
    name: "welcome-finish-no-voice",
    sample: (world) => {
      welcomeWorld(world);
      world.devices.devices.splice(0);
    },
    open: (ctx) => welcomePage(ctx, "finish"),
  },
  {
    name: "welcome-finish",
    sample: (world) => {
      welcomeWorld(world);
      world.devices.devices[0] = { ...SAMS_PHONE, client: { kind: "ios", deviceName: SAMS_PHONE.name, appVersion: "1.0" } };
    },
    open: async (ctx) => {
      await welcomeVoiceTest(ctx);
      await ctx.click("[data-action=start-test]");
      await ctx.waitFor(".koe-voice-test[data-phase=Completed]");
      await ctx.click(".koe-welcome [data-action=next]");
      await ctx.waitFor(".koe-link-phone-step");
      await ctx.click(".koe-welcome [data-action=next]");
      await ctx.waitFor('.koe-welcome [data-action="finish"]');
    },
  },

  // The pairing dialogs: «Añadir motor» on its link and PIN form, then its PIN step. Its entry is in Settings ›
  // Motores (the sidebar's foot holds only Koe, the devices and «Ajustes», as the Mac's).
  {
    name: "add-engine",
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click('.koe-engine-actions [data-action="add-engine"]');
      await ctx.waitFor('.koe-add-engine[data-step="choose"]');
    },
  },
  {
    name: "add-engine-pin",
    open: async (ctx) => {
      const services = engineServices.value;
      if (services === null) throw new Error("no engine services");
      // The other computer answers at once with its pairing open: the dialog asks for the PIN it shows. Only what the
      // dialog reads of a PIN pairing (PairingViewModel's PinSession) is there.
      (services.pairing as { startPin: (host: string, port: number) => Promise<unknown> }).startPin = (host, port) =>
        Promise.resolve({ host, port, engineName: "build-box", fingerprint: "1A2B 3C4D 5E6F 7A8B", alreadyPaired: false, claim: () => new Promise<never>(() => {}), close: () => {} });
      await settings(ctx, "engines");
      await ctx.click('.koe-engine-actions [data-action="add-engine"]');
      await ctx.click('.koe-add-engine [data-action="manual"]');
      type(await ctx.waitFor('.koe-add-engine input[name="host"]') as HTMLInputElement, "127.0.0.1");
      await ctx.settle();
      await ctx.click('.koe-add-engine .koe-ui-dialog-primary');
      await ctx.waitFor('.koe-add-engine[data-step="enter_pin"]');
    },
  },
  // Direct only: show the local network limitation.
  {
    name: "link-device",
    sample: fixedPairingWindow,
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.click('[data-action="link-device"]');
      await ctx.waitFor('.koe-link-device[data-phase="open"] svg, .koe-link-device[data-phase="open"] img, .koe-link-device[data-phase="open"] canvas');
    },
  },
  ...["paired", "expired", "failed"].map((phase): ScreenEntry => ({
    name: `link-device-${phase}`,
    sample: world => {
      fixedPairingWindow(world, true, phase === "expired");
      if (phase === "failed") {
        world.devices.methods[RpcMethods.PairingOpen.name] = fakeMethod(RpcMethods.PairingOpen, () => new FakeRpcError("internal"));
      }
    },
    open: async (ctx) => {
      const { model } = linkDeviceFor(ctx.app);
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.click('[data-action="link-device"]');
      if (phase !== "failed") {
        await ctx.waitFor(".koe-link-device-pin");
        if (phase === "paired") ctx.world.devices.devices.push({ ...SAMS_PHONE, deviceId: "test-phone", name: "iPhone", pairedAt: SAMPLE_NOW });
        await model.tick();
      }
      await ctx.waitFor(`.koe-link-device[data-phase="${phase}"]`);
    },
  })),
  // The same sheet with both paths available.
  {
    name: "link-device-code",
    sample: world => fixedPairingWindow(world, true),
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.click('[data-action="link-device"]');
      await ctx.waitFor(".koe-link-device-pin");
    },
  },
  {
    name: "add-engine-link",
    sample: devicesWorld,
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click('.koe-engine-actions [data-action="add-engine"]');
      const dialog = await ctx.waitFor('.koe-add-engine[data-step="choose"]');
      const clipboardData = new DataTransfer();
      clipboardData.setData("text/plain", `koecode://pair?h=&tc=tcsample&p=8765&fp=${"ab".repeat(32)}&t=5ca1ab1e0ddba11c0ffee0ddf00dcafe&n=sam-workstation`);
      dialog.dispatchEvent(new ClipboardEvent("paste", { bubbles: true, clipboardData }));
      await ctx.waitFor('.koe-add-engine[data-step="confirm_link"]');
    },
  },
  ...["single", "list", "free", "locked", "own", "remote", "history", "direct-off", "relay-off", "relay", "rotate", "unlink", "cut", "cut-tunnel", "restart", "revoke", "firewall"].map((stage): ScreenEntry => ({
    name: stage === "list" ? "settings-engines" : `settings-engine-${stage}`,
    window: { width: 1200, height: ["own", "remote", "direct-off", "relay-off"].includes(stage) ? 1480 : 880, scale: 1 },
    sample: world => {
      const addresses = [{ kind: "local_name" as const, host: "studio.local", port: 8765 }, { kind: "ip" as const, host: "192.0.2.22", port: 8765 }];
      const network = () => new FakeLocalNetwork({
        enabled: stage !== "direct-off" && stage !== "firewall",
        addresses,
      });
      const tunnel = () => new FakeRemoteAccess({ enabled: stage !== "relay-off",
        relay: stage === "relay" ? { kind: "own", url: "https://relay.example" } : { kind: "koecode" } });
      world.extraDomains.push(network(), tunnel());
      world.engineColor = "blue";
      if (stage === "single") return;
      devicesWorld(world);
      const remoteAccess = tunnel();
      world.remote = { ...remoteWorld(),
        ...(stage === "cut-tunnel" ? { hosts: addresses.map(row => row.host), port: 8765, forward: { address: remoteAccess.address } } : {}),
        engineColor: "purple",
        extraDomains: [network(), remoteAccess, new FakeEngineSettings({updateStatus:{ installed:"0.4.0", channel:"stable", available:"0.4.1" }})] };
    },
    open: async ctx => {
      if (stage === "own") {
        ctx.engine.handle(RpcMethods.EngineInfo, () => ({
          engine: ctx.engine.engine, capabilities: ctx.engine.capabilities, fingerprint: "ab".repeat(32),
        }));
      }
      if (stage === "free" || stage === "locked") engineServices.value!.registry.allowSeveral(false);
      await settings(ctx, "engines");
      await ctx.waitFor('[data-engines="list"]');
      if (["single","list","free"].includes(stage)) return;
      if (stage === "cut-tunnel") {
        await ctx.waitUntil(() => ctx.app.client.state.value.engine(OWN_ENGINE_ID)?.isConnected === true, "local forward provider");
        await ctx.waitUntil(() => ctx.app.client.state.value.engine(REMOTE_ENGINE_ID)?.isConnected === true, "forwarded connection");
      }
      const local = ["own","direct-off","relay-off","firewall","revoke","restart"].includes(stage);
      await ctx.click(`[data-navigates][data-engine-id="${local ? OWN_ENGINE_ID : REMOTE_ENGINE_ID}"]`);
      if (stage === "locked") { await ctx.waitFor('[data-kind="hidden"]'); return; }
      await ctx.waitFor('[data-setting="remote-access"] [role="switch"]');
      if (stage === "own") await ctx.waitFor(".koe-engine-fingerprint");
      if (stage === "history") {
        ctx.remote!.stop();
        await ctx.settle();
        ctx.booted.connections.get(REMOTE_ENGINE_ID)!.connect();
        await ctx.waitFor('[data-group="connection"] [data-state="failed"]');
        return;
      }
      if (stage === "relay") {
        await ctx.click('[data-part="connections"] [role="combobox"]');
        await ctx.click('[data-value="koecode"]');
        await ctx.waitFor('[data-confirm="relay"]');
      }
      if (stage === "cut-tunnel") {
        await ctx.click('[data-setting="remote-access"] [role="switch"]');
        await ctx.waitFor('[data-confirm="cut"]');
      }
      if (stage === "cut" || stage === "firewall") {
        await ctx.click('[data-setting="local-network"] [role="switch"]');
        await ctx.waitFor("[data-confirm]");
      }
      const action = { rotate:"rotate", unlink:"remove", restart:"restart", revoke:"unpair-all" }[stage];
      if (action) {
        await ctx.click(`.koe-engine-page [data-action="${action}"]`);
        await ctx.waitFor('[role="alertdialog"], [role="dialog"]');
      }
      await ctx.settle();
    },
  })),
  ...["connections", "connections-address", "connections-warning", "connections-local"].map((stage): ScreenEntry => ({
    name: `settings-${stage}`,
    sample: (world) => {
      devicesWorld(world);
      world.extraDomains.push(new FakeLocalNetwork({
        enabled: stage !== "connections-local",
        addresses: [{ kind: "local_name", host: "studio.local", port: 8765 }, { kind: "ip" as const, host: "192.0.2.22", port: 8765 }],
      }), new FakeRemoteAccess({ relay: { kind: stage === "connections" ? "koecode" : "none" } }));
    },
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      const part = await ctx.waitFor('[data-part="connections"]');
      await ctx.waitFor('[data-setting="remote-access"] [role="switch"]');
      const direct = '[data-group="local-network"]';
      await ctx.waitFor(direct + ' [role="switch"]');
      if (stage === "connections-address") {
        await ctx.click('[data-action="edit-address"]');
        type(await ctx.waitFor(direct + " .koe-engine-address-editor input:enabled") as HTMLInputElement, "studio.example");
        await ctx.click('[data-action="save-address"]:enabled');
        await ctx.waitUntil(() => ctx.app.client.store(OWN_ENGINE_ID)?.settings.state.value.direct?.additionalAddress === "studio.example", "confirmed additional address");
      }
      part.scrollIntoView({ block: "start" });
      await ctx.settle();
      if (stage === "connections-warning") {
        await ctx.click(direct + ' [role="switch"]');
        await ctx.waitFor('[data-confirm="local-only"]');
      }
    },
  })),
  // Tunnel only, with the link available immediately.
  {
    name: "link-device-pin-off",
    sample: localNetworkOff,
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.click('[data-action="link-device"]');
      await ctx.waitFor('.koe-link-device[data-phase="open"] [data-action="copy-code"]');
      if (document.querySelector('.koe-link-device-pin')) throw new Error("PIN with only a tunnel");
    },
  },
  // The own engine's page at «Red local»: the switch off, as it comes, with its explanation.
  {
    name: "settings-engine-local-network",
    sample: (world) => {
      devicesWorld(world);
      localNetworkOff(world);
      world.extraDomains.push(new FakeRemoteAccess());
    },
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      const part = await ctx.waitFor('[data-group="local-network"]');
      part.scrollIntoView({ block: "end" });
      await ctx.settle();
    },
  },
  // Turning it on from the page: on Windows (--os windows), the app's word on the firewall's question first; elsewhere
  // the switch on, with the port listening.
  {
    name: "local-network-turn-on",
    sample: (world) => {
      devicesWorld(world);
      localNetworkOff(world);
      world.extraDomains.push(new FakeRemoteAccess());
    },
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      const part = await ctx.waitFor('[data-group="local-network"]');
      part.scrollIntoView({ block: "end" });
      await ctx.click('[data-group="local-network"] [role="switch"]');
      if (ctx.app.windowChrome.os === "windows") await ctx.waitFor('[data-confirm="local-network-windows"]');
      else await ctx.waitFor('[data-group="local-network"][data-tcp="listening"]');
      await ctx.settle();
    },
  },
  // The destructive confirmation of unpairing a device.
  {
    name: "unpair-confirm",
    sample: devicesWorld,
    open: async (ctx) => {
      await settings(ctx, "engines");
      await ctx.click(`[data-navigates][data-engine-id="${OWN_ENGINE_ID}"]`);
      await ctx.click('.koe-device-row [data-action="unpair"]');
      await ctx.waitFor('[role="alertdialog"]');
    },
  },
  // The voice test opened from Settings › Conversation: loading, ready and completed.
  {
    name: "voice-test-dialog-loading",
    sample: () => {
      harnessVoice.holdLoad = true;
    },
    open: async (ctx) => {
      await openVoiceTestDialog(ctx);
      await ctx.waitFor('.koe-voice-test-dialog [data-phase="Loading"] [role="progressbar"]');
    },
  },
  {
    name: "voice-test-dialog",
    open: async (ctx) => {
      await openVoiceTestDialog(ctx);
      await ctx.waitFor('.koe-voice-test-dialog [data-phase="Ready"]');
    },
  },
  {
    name: "voice-test-dialog-completed",
    open: async (ctx) => {
      await openVoiceTestDialog(ctx);
      await ctx.click('.koe-voice-test-dialog [data-action="start-test"]');
      await ctx.waitFor('.koe-voice-test-dialog [data-phase="Completed"]');
    },
  },
];

/** «Tus agentes» once it shows `state` (`found`, `none`, `searching`, `engine_failed`), with its icons loaded. */
async function welcomeAgents(ctx: ScreenContext, state: string): Promise<void> {
  await welcomePage(ctx, "engines.agents");
  await ctx.waitFor(`.koe-welcome-agents[data-state="${state}"]`);
  await ctx.waitUntil(() => [...document.querySelectorAll<HTMLImageElement>(".koe-welcome-agents img")].every((img) => img.complete), "the agents' icons loaded");
}

/** The welcome's voice test, ready. */
async function welcomeVoiceTest(ctx: ScreenContext): Promise<void> {
  await welcomePage(ctx, "voice-test");
  await ctx.waitFor('.koe-voice-test[data-phase="Ready"]');
}

/** Settings › Conversation, then the microphone test. */
async function openVoiceTestDialog(ctx: ScreenContext): Promise<void> {
  await settings(ctx, "conversation");
  await ctx.click('[data-action="voice-test"]');
  await ctx.waitFor(".koe-voice-test-dialog");
}
