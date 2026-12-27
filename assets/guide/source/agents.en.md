An **agent** is the AI program that works in a session: it reads the code, writes, runs commands. KoeCode doesn't bring its own: it uses the ones installed on the engine's computer. Every app shows the same agents with the same features, because they run in the engine.

| Agent | How KoeCode uses it |
|---|---|
| **Claude Code** | Includes chat, terminal, permissions, plans. |
| **Codex** and **OpenCode** | With the same app as Claude Code. |
| **ACP agents** | The ones that speak ACP (Agent Client Protocol). KoeCode already knows Gemini CLI, Antigravity CLI, GitHub Copilot CLI, Grok Build, Qwen Code, Goose, Kimi Code, Mistral Vibe, Cline, Kiro CLI, Junie and Auggie. Any other one is added with its command. |

The ACP agents show up in **Settings › Agents** as soon as you install them, with a link to their install page while they aren't. You sign in to each one from its own program, as usual. Grok Build, Junie and Auggie carry the **preview** label while their integration with KoeCode is being tested.

If a session cannot start because the agent needs you to sign in, check which computer the message names. If a command is shown, choose **Copy** and run it in a terminal on that computer. For Grok Build, run `grok login`. If you added the agent yourself, follow its own sign-in instructions. Once signed in, choose **Retry** in KoeCode. Never paste passwords or API keys into the chat.

Antigravity and Copilot need a trusted folder to open their terminal. If you have not decided or declined to trust the folder, you can continue in chat.

Antigravity CLI starts in manual mode. In Automatic mode, Antigravity decides on its own without asking and can work outside the folder. In chat, questions may appear without buttons. If your version and account support plan steps, opening a session makes Antigravity available in plans.

Copilot CLI 1.0.128 or later can open its terminal for new sessions. Resumed sessions open in chat without Copilot’s own commands. Questions can arrive as text. You can switch models only if your account offers alternatives.

In **Ask**, a new Copilot terminal session can still approve actions by itself if `defaultPermissionMode` is `assisted` or `allow-all` in your Copilot settings, or if your organization sets a default. KoeCode cannot override it. To be asked, remove it or set it to `manual`; if your organization manages it, use the chat.

Grok Build only supports manual permissions in chat.

OpenCode starts with **Full access** unless you choose another mode. It runs commands and edits files without asking.

## Settings › Agents

The settings belong to each engine: with several engines, pick the engine at the top.

Press an agent to see its options. Each one only shows those it supports:

- **Model** and **Effort:** the ones its new sessions start with.
- **Permissions:** how much it can do without asking you (below).
- **Show in New session:** turn it off to leave it out when you create one.
- **Use in plans:** turn it off so plans don’t count on it.
- **Remove agent…:** only on the ones you added. Its saved sessions will no longer start; the program stays installed.

The default agent can’t be hidden or excluded: choose another one first.

::: mac ios desktop
| Permissions | What the agent does |
|---|---|
| **Ask** | Asks before edits and commands. |
| **Accept Edits** | Edits without asking; asks for commands. |
| **Read only** | Reads and plans, but changes nothing. |
| **Auto** | Decides what runs without asking, with its own checks. |
| **Full access** | Nothing asks. Use it with care. |
:::

::: android
| Permissions | What the agent does |
|---|---|
| **Default** | Asks before edits and commands. |
| **Accept Edits** | Edits without asking; asks for commands. |
| **Read only** | Reads and plans, but changes nothing. |
| **Auto Mode** | Decides what runs without asking, with its own checks. |
| **Bypass Permissions** | Nothing asks. Use it with care. |
:::

The rest of the page applies to all of them:

- **Other agents** lists agents you need to install, update or sign in to. Once you have done so, choose **Find agents**.
- Once a session or plan uses the default agent, KoeCode keeps it even if you install another one.
- **Defaults** lets you choose the **Agent of new sessions**, the **Agent of plans** (for steps without one of their own) and **Koe's agent**. Changing Koe’s agent starts a new conversation and keeps its memory and plans.
- **Add agent** asks for a name and the installed command. The engine checks that it works before adding it. You can sign in later.
- **Credit the agent as co-author**, under **Co-authorship**, adds the agent as co-author on commits and pull requests. It applies to all agents on that engine, in sessions and plans.

[MCP servers](koe-guide:mcp) have their own section in Settings.

> **Tip:** each session picks its agent when it's created; the project's and the defaults only fill in the form.

## A project's agent

A project can have its own agent and its model: the one its new sessions use unless you choose another. You choose it when you create the project. Changing it leaves the sessions you have as they are.

- **A new session** uses the agent you choose; if you don't, the project's, when it can start on that engine; otherwise the default agent of new sessions.
- **The project's model** only goes with its agent. With another, the session uses that agent's default model.
- **In plans** the project's agent works too, if it can work unattended and is allowed in plans (see [Plans](koe-guide:plans)).
- **Koe** belongs to no project: its agent is chosen apart (see [Koe on its own](koe-guide:koe)).

::: mac desktop
To change it later, choose **Project agent** in the project's context menu.
:::

## Asking for a session with another agent

Koe and the sessions also create sessions with the agent you ask for, and its model: "open a session with Codex in this folder". If that agent isn't installed, isn't signed in or doesn't offer that model, they tell you and create nothing.
