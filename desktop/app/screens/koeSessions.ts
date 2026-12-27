/*
 * Koe and the sessions: one state per session
 * from the engine, the messages waiting for a session, a call the agent's automatic mode blocked, and a question
 * routed to Koe or to the user with Koe's note. The sessions carry `state` and
 * `waiting_for`, as the engine sends them. The names and words are made up.
 */
import { KoeValue, type ChatItem, type ChatTool, type PendingPermission, type QueueEntry, type Session } from "@koecode/koewire";
import { OWN_ENGINE_ID } from "@koe/koewire-client";
import { KoeWire } from "@koe/testing";
import { minutesAgo } from "./clock";
import type { ScreenContext } from "./harness";
import { LIGHTHOUSE_API, ORBIT_DOCS, ORBIT_MAIN, type SampleWorld, sampleQuestion } from "./sample";
import type { ScreenEntry } from "./screens";

/** The engine's state of a session waiting for the user. */
function waitingFor(session: Session, kind: "question" | "permission", since: number): Session {
  return { ...session, state: "waiting_for_user", waitingFor: { kind, signal: "protocol" }, waitingSince: since };
}

/** «orbit docs» with `pending` open, waiting for the user since three minutes ago. */
function docsWaiting(world: SampleWorld, pending: PendingPermission, kind: "question" | "permission"): void {
  world.sessions = world.sessions.map((s) => (s.id === ORBIT_DOCS ? waitingFor({ ...s, activity: "waiting_permission", pendingPermission: pending }, kind, minutesAgo(3)) : s));
}

/** The four messages «lighthouse api» left for «orbit docs», the first waiting for the user's answer. */
function sampleQueue(): QueueEntry[] {
  const sender = { kind: "session" as const, sessionId: LIGHTHOUSE_API, name: "lighthouse api" };
  const excerpts = [
    "The API now returns the notes' tags: can the docs show them on each page?",
    "Endpoint /v2/sync is live, please document its paging.",
    "Rate limits changed to 600 a minute; the docs still say 300.",
    "Ping me when the docs build is green.",
  ];
  return excerpts.map((excerpt, index) =>
    KoeWire.queueEntry(`q${index + 1}`, { sender, queuedAt: minutesAgo(14 - index * 3), excerpt, waiting: index === 0 ? "user" : "behind" }),
  );
}

/** A Bash call of «orbit main» the agent's automatic mode denied, with its reason. */
function blockedTool(): ChatItem {
  const tool: ChatTool = {
    toolUseId: "toolu_blocked_1",
    name: "Bash",
    input: new Map([["command", KoeValue.str("git push --force origin main")]]),
    state: "denied",
    denialReason: "Force-pushing to the default branch rewrites shared history; the user did not ask for it.",
  };
  return KoeWire.item("b-02", 1, minutesAgo(1), "tool", { sessionId: ORBIT_MAIN, tool });
}

/** The chat of «orbit main» ending with `items`, after a short exchange. */
function orbitChatEndingWith(world: SampleWorld, items: readonly ChatItem[]): void {
  world.chat = [
    ...world.chat.filter((item) => item.sessionId !== ORBIT_MAIN),
    KoeWire.userItem("x-01", minutesAgo(9), "Get the beta ready to ship.", { sessionId: ORBIT_MAIN }),
    KoeWire.assistantItem("x-02", minutesAgo(8), "The beta build is green. I'll wait for where to push it.", { sessionId: ORBIT_MAIN }),
    ...items,
  ];
}

/** The Agent tab of `sessionId` on its chat (the user's Chat), once `ready` is drawn. */
async function chatOf(ctx: ScreenContext, sessionId: string, ready: string): Promise<void> {
  ctx.app.dispatcher.chooseAgentTerminal({ engineId: OWN_ENGINE_ID, sessionId }, false);
  await ctx.openSession(sessionId, "agent");
  await ctx.waitFor(ready);
  await ctx.settle();
}

export const KOE_SESSIONS_SCREENS: readonly ScreenEntry[] = [
  // «orbit docs» asks a question while four messages of «lighthouse api» wait for it: the line above the chat bar,
  // unfolded, each message with its sender, time and excerpt, and what the first one waits for.
  {
    name: "session-queue",
    sample: (world) => {
      docsWaiting(world, sampleQuestion()!, "question");
      world.sessions = world.sessions.map((s) => (s.id === ORBIT_DOCS ? { ...s, queuedMessages: 4 } : s));
    },
    open: async (ctx) => {
      ctx.engine.state.queues.set(ORBIT_DOCS, sampleQueue());
      await chatOf(ctx, ORBIT_DOCS, ".koe-chat-queue .koe-chat-queue-line");
      await ctx.click(".koe-chat-queue-line");
      await ctx.waitFor(".koe-chat-queue-entry");
    },
  },
  // The agent's automatic mode blocked a call of «orbit main»: «Blocked by the agent's automatic mode» and the reason.
  {
    name: "chat-blocked",
    sample: (world) => orbitChatEndingWith(world, [KoeWire.assistantItem("b-01", minutesAgo(1), "Pushing the beta to main.", { sessionId: ORBIT_MAIN }), blockedTool()]),
    open: (ctx) => chatOf(ctx, ORBIT_MAIN, ".koe-chat-tool-blocked"),
  },
  // A question of «orbit docs» routed to Koe: «Koe is looking at it», still answerable; nothing notified.
  {
    name: "session-question-koe",
    sample: (world) => docsWaiting(world, { ...sampleQuestion()!, route: "koe", routedAt: minutesAgo(1) }, "question"),
    open: (ctx) => chatOf(ctx, ORBIT_DOCS, '.koe-panel-body [data-note="koe-looking"]'),
  },
  // The same question after Koe passed it on to the user, with Koe's note under «Koe's note».
  {
    name: "session-question-koe-note",
    sample: (world) =>
      docsWaiting(
        world,
        { ...sampleQuestion()!, route: "user", routedAt: minutesAgo(1), koeNote: "Only the sync guide changed since the last build; rebuilding everything takes twenty minutes." },
        "question",
      ),
    open: (ctx) => chatOf(ctx, ORBIT_DOCS, ".koe-panel-body .koe-prompt-koe-note"),
  },
];
