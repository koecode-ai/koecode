Koe looks after the sessions that carry its footprint, the paw print 🐾 on the session's right, above its status dot. It drives them while you do something else and comes to you only when it has something to say. The sessions without the paw print are yours: Koe doesn't step in unless you ask it to. There are no modes.

## Koe's footprint

- **Koe takes a session** when you ask it to look after it, when it sends the session any message, or when it creates the session for a job. Looking at a session (its history, its state) never does.
- **You take it back** by writing in its chat yourself, from any device. Answering a permission, pressing Esc or answering a dialog doesn't count. It also goes when Koe finishes the job and closes the session, or when the session is closed or stops.
- **Change it by hand** from the session's menu: **Koe, you look after it** or **I'll look after it**.
- The footprint doesn't expire and survives restarts. It decides who the engine tells, not what anyone may do.
- In the chat, what Koe sent the session carries the fox, so you can tell it from what you wrote.

In a session with its footprint, Koe reads, answers its questions or sends it messages, stops it and escalates to you. Permissions are always yours. Sensitive steps are guarded by each session's permissions and its agent's automatic mode: if they stop Koe, Koe escalates and you say «go ahead».

**Pause Koe**, in Koe's ![](sf:ellipsis) menu, stops it from acting on its own until you resume it. While Koe is paused, stopped, or waiting for you, its footprint doesn't count: what its sessions need comes straight to you.

**MCP servers**: ask Koe («turn Stripe off in the web project», «in lighthouse, use AWS with the lighthouse profile»). It lists them, adds and removes a project's own, which can replace a global one with the same name in that project alone, and turns any of them on or off in that project alone. It also creates, changes and removes the global ones. It asks you before each change. It never asks for a key in the chat: you fill it in the project's [MCP tab](koe-guide:mcp) or, for a global one, in **Settings** › **MCP servers**.

## Koe's agent

In **Settings › Agents › Defaults › Koe's agent**. Koe runs on Claude Code unless you choose another agent. The list only offers agents that can run Koe: those with KoeCode's tools, that resume a conversation and whose auto mode judges each action. When you change it, Koe starts a new conversation on the new agent with a handoff of where it was; its memory and plans stay, and the previous conversation is kept. If the chosen agent is not installed or not signed in, the page says so and Koe does not start until you fix it or choose another.

That is Koe's own agent, not the one of the sessions it creates: those use the one you ask for, with the model you say ("create a session with Codex for this"). If you ask for none, they take their project's agent and, when it has none or it can't start, the default agent of new sessions. A project's agent never changes Koe's. See [Agents](koe-guide:agents).

## What reaches Koe

Only what carries its footprint: the questions, blocks and finished turns of its sessions, and the events of the plans it owns or whose owner session it looks after. Permissions never do; they are yours. Low disk on this machine always reaches Koe, whoever owns the plan: it frees build caches and resumes, or tells you which plan stopped and why.

The engine tells it as an internal message, which shows in its conversation as **Message from KoeCode**, never as yours, and never touches what you are typing to Koe. If Koe is reading aloud, it finishes before it attends to it.

If Koe ends its turn without settling or escalating something that reached it, it comes to you as if the session had no footprint.

## Escalations

When something is yours to decide, or only you can do it, Koe escalates it to you. Each escalation has its context, its options and the one Koe recommends, with its reason, and names its plan or session when there is one. It waits in **What's waiting for you**, you get a notification, and it reaches your phone even when no device is connected to the engine. Its title is its topic, in a few words, and below it the question or the task, with one of these two labels:

- **Decide**: pick an option, or write another answer and send it.
- **Your turn**: something you have to do yourself. Tap **Done** when it's done.

Your answer reaches Koe as soon as it's free, with the device you answered from. An escalation closes when you answer it or when its cause goes away. You can also answer by talking to Koe: «tell it yes about the plan».

## What Koe did

The decision history, by day and filterable by project: what Koe sent and why, what you answered and from which device, who settled each plan item, and the questions Koe answered or passed to you. Each message says how it ended, for example **Delivered and verified by the session**, queued or expired.

In Koe's ![](sf:ellipsis) menu.

::: mac desktop
Also in the context menu of Koe's band.
:::

::: ios
On the iPhone, also in the ![](sf:ellipsis.circle) menu of Koe's chat.
:::

On each item, **Go to session** or **I didn't agree**, to tell Koe what you would have done. It keeps it as a preference for next time.

What Koe sends a session shows there as a message from Koe, not as yours. Koe hands out work with messages between sessions: see [Messages between sessions](koe-guide:messaging).
