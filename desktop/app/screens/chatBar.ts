/*
 * The screens of the session's chat bar, on «orbit main»: in the chat with its field
 * empty, with text, in a turn and with a long text; in voice mode while the user speaks (with the live transcript and
 * without it), while it is decoded, once sent, and while a reply is read; with the engine down and a message waiting
 * «En cola»; and on the Git tab, where the bar keeps its field, at rest, with the engine down and with voice on. The
 * project bar shows over it in each.
 */
import { RpcMethods } from "@koecode/koewire";
import { KoeWire } from "@koe/testing";
import { minutesAgo } from "./clock";
import { chatDrafts } from "@koe/sessions";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { type SessionRef, refKey } from "@koe/state";
import { VoiceState, type VoiceUiState, voiceBehaviorOf } from "@koe/voice";
import type { ScreenContext } from "./harness";
import { ORBIT_MAIN, type SampleWorld } from "./sample";
import type { ScreenEntry } from "./screens";
import { showVoice } from "./voice";

const ORBIT: SessionRef = { engineId: OWN_ENGINE_ID, sessionId: ORBIT_MAIN };
const BAR = `.koe-chat-bar[data-ref="${refKey(ORBIT)}"]`;
/** Its notes, at the foot of the session's panels. */

/** «orbit main» resting: no turn, so the bar has no stop. */
function idle(world: SampleWorld): void {
  world.sessions = world.sessions.map((s) => (s.id === ORBIT_MAIN ? { ...s, activity: "idle" } : s));
}

/** The Agent tab of «orbit main» on its chat (the user's Chat), its bar with the field. */
async function chat(ctx: ScreenContext): Promise<void> {
  ctx.app.dispatcher.chooseAgentTerminal(ORBIT, false);
  await ctx.openSession(ORBIT_MAIN, "agent");
  await ctx.waitFor(".koe-chat-entry");
  await ctx.waitFor(`${BAR}[data-shows="field"]`);
}

/** The Git tab of «orbit main», its bar with the field as in the chat. */
async function git(ctx: ScreenContext): Promise<void> {
  await ctx.openSession(ORBIT_MAIN, "git");
  await ctx.waitFor(".koe-git-row");
  await ctx.waitFor(`${BAR}[data-shows="field"]`);
}

/** Types `value` into the bar's field, as the user does. */
async function type(ctx: ScreenContext, value: string): Promise<void> {
  const input = await ctx.waitFor(`${BAR} .koe-chat-input`);
  Object.getOwnPropertyDescriptor(HTMLTextAreaElement.prototype, "value")?.set?.call(input, value);
  input.dispatchEvent(new Event("input", { bubbles: true }));
  await ctx.settle();
}

/** Voice on in «orbit main» with `changes`. */
async function voice(ctx: ScreenContext, changes: Partial<VoiceUiState>, ready: string): Promise<void> {
  showVoice(ORBIT, changes);
  await ctx.settle();
  await ctx.waitFor(`${BAR}[data-shows="voice"]`);
  await ctx.waitFor(ready);
}

/** The words recognized so far of what the user is saying (a long dictation's decoded part, on the desktop). */
const HEARD = "Add a test for two edits made while offline";

/** What the user said, as it is sent once decoded. */
const SAID = "Add a test for two edits made while offline, and run the sync tests.";
const LONG = [
  "Before you change the queue, check these:",
  "1. Two edits to the same note while offline keep their order.",
  "2. An edit and a delete of the same note: the delete wins.",
  "3. A conflict with the server keeps both versions.",
  "4. The retry backs off up to a minute.",
  "5. Nothing is sent twice after a reconnect.",
  "6. The tests run under a second.",
  "7. Keep the public API as it is.",
].join("\n");

export function imageScreen(name: string, count: number, configure?: ScreenEntry["sample"]): ScreenEntry {
  return {
    name: "chat-image-" + name,
    sample(world) {
      idle(world);
      configure?.(world);
      world.sessions = world.sessions.map(s => s.id === ORBIT_MAIN ? {...s, imageInput: true} : s);
      if (count < 0) {
        const item = KoeWire.userItem("images", minutesAgo(0), name === "sent" ? "¿Qué ves en esta imagen?" : "", {sessionId: ORBIT_MAIN});
        world.chat.push({...item, user:{...item.user!, images:[{id:"sample", mimeType:"image/png", size:1024}]}});
      }
    },
    async open(ctx) {
      const canvas = document.createElement("canvas");
      const painter = canvas.getContext("2d")!;
      const files = new DataTransfer();
      for (let n = 0; n < Math.max(1, count); n++) {
        painter.fillStyle = ["#19558f","#8c3657","#226758"][n]!;
        painter.fillRect(0,0,300,150);
        painter.fillStyle = "#ffda85";
        painter.beginPath();
        painter.arc(210,52,27,0,Math.PI*2);
        painter.fill();
        painter.fillStyle = "#11253b";
        painter.beginPath();
        painter.moveTo(0,150);
        painter.lineTo(110,38);
        painter.lineTo(180,120);
        painter.lineTo(300,88);
        painter.lineTo(300,150);
        painter.fill();
        const blob = await new Promise<Blob>(resolve => canvas.toBlob(b => resolve(b!)));
        files.items.add(new File([blob],"sample.png",{type:"image/png"}));
      }
      const data = new Uint8Array(await files.files[0]!.arrayBuffer());
      ctx.engine.handle(RpcMethods.ChatImage, () => ({data: count === -2 ? new Uint8Array() : data, expired: count === -2}));
      if (count > 0) chatDrafts(ctx.app.dispatcher).files.set(refKey(ORBIT), Array.from(files.files));
      await chat(ctx);
      if (count > 0) {
        const picture = await ctx.waitFor(".koe-chat-attachments img");
        const field = await ctx.waitFor(".koe-chat-bar-frame");
        const bounds = field.getBoundingClientRect();
        const thumb = picture.getBoundingClientRect();
        const input = await ctx.waitFor(".koe-chat-input");
        const start = input.getBoundingClientRect().left + parseFloat(getComputedStyle(input).paddingLeft);
        const overlay = picture.closest(".koe-chat-attachments")!;
        const hit = (x: number) => document.elementFromPoint(x, thumb.top + thumb.height / 2);
        if (thumb.bottom > bounds.top || Math.abs(thumb.left - start) > 1 || thumb.width !== thumb.height ||
            field.parentElement!.getBoundingClientRect().height !== bounds.height ||
            hit(thumb.left + thumb.width / 2) !== picture || overlay.contains(hit(thumb.right + 4)))
          throw Error("Only draft thumbnails should intercept clicks above the unchanged field");
      }
      if (count < 0) {
        const image = await ctx.waitFor(count === -1 ? '[data-entry="images"] img' : '[data-entry="images"] [data-expired]');
        if (getComputedStyle(image).borderTopLeftRadius !== "6px") throw Error("Missing thumbnail radius");
        if (image.closest(".koe-chat-bubble")) throw Error("Images must sit outside the text bubble");
        if (count === -1) {
          const caption = await ctx.waitFor('[data-entry="images"] .koe-chat-bubble');
          if (caption.getBoundingClientRect().top < image.getBoundingClientRect().bottom) throw Error("Overlapping caption");
        }
      }
    },
  };
}

export const CHAT_BAR_SCREENS: readonly ScreenEntry[] = [
  // The chat: the field empty, the wave as its main button.
  imageScreen("one", 1),
  imageScreen("many", 3),
  imageScreen("sent", -1),
  imageScreen("expired", -2),
  { name: "chat-bar-empty", sample: idle, open: chat },
  // Text in the field: send in the wave's place.
  {
    name: "chat-bar-text",
    sample: idle,
    open: async (ctx) => {
      await chat(ctx);
      await type(ctx, "Run the sync tests again and tell me which ones fail.");
      await ctx.waitFor(`${BAR} [data-action="send"]:not(:disabled)`);
    },
  },
  // The agent in a turn: the stop beside the main button.
  {
    name: "chat-bar-turn",
    open: async (ctx) => {
      await chat(ctx);
      await ctx.waitFor(`${BAR} [data-action="stop"]`);
    },
  },
  // A long text: the field grows to six lines and scrolls; the buttons stay by its last line.
  {
    name: "chat-bar-long",
    sample: idle,
    open: async (ctx) => {
      await chat(ctx);
      // The field fits its text as it renders it.
      await type(ctx, LONG);
    },
  },
  // Voice, the user speaking with words recognized: the provisional message with them, and nothing else (the Mac's).
  {
    name: "chat-bar-voice",
    sample: idle,
    open: async (ctx) => {
      await chat(ctx);
      await voice(ctx, { state: VoiceState.Capturing, level: 0.7, partial: HEARD }, '.koe-chat-list .koe-voice-provisional[data-provisional="speaking"]');
    },
  },
  // Parakeet returns only the final transcript.
  ...([VoiceState.Capturing, VoiceState.Transcribing] as const).map((state) => ({
    name: state === VoiceState.Capturing ? "chat-bar-voice-no-words" : "chat-bar-voice-decoding-no-words",
    sample: idle,
    open: async (ctx: ScreenContext) => {
      await chat(ctx);
      const capturing = state === VoiceState.Capturing;
      await voice(ctx, {
        state, level: capturing ? 0.7 : 0,
        recognizer: { recognizer: "parakeet", resolution: { kind: "Use", recognizer: "parakeet", isFallback: false } },
      }, `[data-tone="${capturing ? "hearing" : "busy"}"]`);
    },
  })),
  // Voice, the user speaking with «Mostrar la transcripción mientras hablo» off: no provisional message, only voice's row.
  {
    name: "chat-bar-voice-no-transcript",
    sample: idle,
    open: async (ctx) => {
      voiceBehaviorOf(ctx.app.context).update({ showLiveTranscript: false });
      await chat(ctx);
      await voice(ctx, { state: VoiceState.Capturing, level: 0.7, partial: HEARD }, `${BAR}[data-shows="voice"]`);
      if (document.querySelector(".koe-voice-provisional") !== null) throw new Error("the provisional message shows with the live transcript off");
    },
  },
  // Voice, finishing what was said: its words, and «Transcribiendo…» where the time goes.
  {
    name: "chat-bar-voice-decoding",
    sample: idle,
    open: async (ctx) => {
      await chat(ctx);
      await voice(ctx, { state: VoiceState.Capturing, level: 0.7, partial: HEARD }, ".koe-voice-provisional");
      showVoice(ORBIT, { state: VoiceState.Transcribing, level: 0, partial: HEARD });
      await ctx.waitFor('.koe-voice-provisional[data-provisional="transcribing"]');
    },
  },
  // Voice, sent: the text whole as the user's message, the agent working on it, the stop in voice's row.
  {
    name: "chat-bar-voice-sent",
    open: async (ctx) => {
      await chat(ctx);
      ctx.app.dispatcher.send(ORBIT, SAID);
      await ctx.waitUntil(() => [...document.querySelectorAll(".koe-chat-entry[data-kind='user']")].some((entry) => entry.textContent?.includes(SAID) === true), "the said message");
      await voice(ctx, { state: VoiceState.WaitingForAgent }, `${BAR} [data-action="stop"]`);
    },
  },
  // Voice, reading the reply: «Leyendo» and «Saltar».
  {
    name: "chat-bar-voice-reading",
    sample: idle,
    open: async (ctx) => {
      await chat(ctx);
      await voice(ctx, { state: VoiceState.Speaking }, `${BAR} [data-action="skip"]`);
    },
  },
  // The engine down: the field's offline glyph and hint, nothing above the bar, and a message sent then waiting «En cola».
  {
    name: "chat-bar-offline",
    sample: idle,
    open: async (ctx) => {
      await chat(ctx);
      await ctx.offline();
      await type(ctx, "Also cover a delete made while offline.");
      (await ctx.waitFor(`${BAR} [data-action="send"]:not(:disabled)`)).click();
      await ctx.waitFor('.koe-chat-entry[data-delivery="queued"] .koe-chat-delivery');
      await ctx.waitFor(`${BAR} .koe-chat-bar-frame > [data-field="offline"]`);
    },
  },
  // Away from the chat (Git), at rest: the field as in the chat, the wave at the right.
  { name: "chat-bar-other-tab", sample: idle, open: git },
  // Git with the engine away: the field's offline glyph and hint, as in the chat.
  {
    name: "chat-bar-other-tab-offline",
    sample: idle,
    open: async (ctx) => {
      await git(ctx);
      await ctx.offline();
      await ctx.waitFor(`${BAR} .koe-chat-bar-frame > [data-field="offline"]`);
    },
  },
  // Git with voice on, the user speaking: voice's row, and the provisional message floating just above the bar.
  {
    name: "chat-bar-other-tab-voice",
    sample: idle,
    open: async (ctx) => {
      await git(ctx);
      await voice(ctx, { state: VoiceState.Capturing, level: 0.7, partial: HEARD }, '.koe-voice-floating .koe-voice-provisional[data-provisional="speaking"]');
    },
  },
];
