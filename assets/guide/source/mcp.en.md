**MCP servers** give the agents tools: GitHub, a database, a browser… A project's **MCP** tab shows the ones its sessions get, grouped by where they are saved, from the narrowest scope to the widest.

## The four groups

| Group | Where it's saved | Who it affects |
|---|---|---|
| **This project's own** | In KoeCode, for this project alone: outside the repository and Claude Code's configuration. | Every session of this project and no other, even a project that shares its folder. |
| **From the repository** | The root folder's `.mcp.json`, which goes to the repository. | Whoever opens the project, who has to approve it. |
| **Global, in all your projects** | Your user configuration (`~/.claude.json`). | All your projects. |
| **Built in** | Nowhere: KoeCode adds it. | Every session. Always on; it can't be edited. |

When two servers share a name, the narrower group wins: one of this project replaces the global or the repository's one with the same name, in this project alone. That's how a global server gets other values in one project, for example another AWS profile.

A server you had in a folder's Claude Code configuration (the earlier "only on your machine" ones) also shows in **This project's own**, marked **In this folder's Claude Code configuration**. **…** › **Save in the project** moves it to KoeCode, with its values, and removes it from that configuration. If it can't be removed from there, the server is already the project's own but keeps the mark: choose **Save in the project** again to remove the copy.

## What each control changes

- **Add server** ![](sf:plus), at the top, adds a server to **This project's own**. The repository group's **Add server** adds it to `.mcp.json`, shared.
- **The switch** turns the server on or off **in this project only**, for all its agents. Turning a global one off doesn't remove it from your other projects.
- **A value is missing** shows on a server with an empty key or header. Click it to open the editor on that value and fill it in. Until it has one, the server can't be turned on.
- **…** › **Customize in this project** (on a global or repository server): creates a copy with the same name to change its parameters here, for example another profile or other variables. The original shows dimmed, with **Customized in this project**, and **Back to global** removes the copy.
- **…** › **Edit** and **Remove**: on this project's own and on the repository's. Global servers are edited in **Settings** › **MCP servers** (**Edit in Settings** takes you there).
- **…** › **Show tools**: starts the server for a moment and lists its tools. Each tool's switch allows or denies it in this project.
- **More information** ![](sf:info.circle), next to the title of **This project's own** and of **From the repository**: when the sessions get the servers and where the repository's come from. The tips at the top of the tab say the same once; once you close them they don't come back.

## Global servers

In **Settings** › **MCP servers**, choose the engine, press **Add MCP…** and paste the command, address or configuration. If it contains several servers, choose one and review it. Adding it returns you to the list with that server marked **Added**. You can continue without pasting again. Saving and removing servers requires Claude Code on the engine host.

To change or remove one, press **Edit…** on its row. Every agent uses the ones you add here, in every project. **KoeCode** is always on.

On a linked device you can replace a secret without seeing the old value. Leave it masked or empty to keep it, even when renaming the server. Enter secrets again when changing the program, transport or web host.

Turning a server off in Settings disables it in every project using that definition. Each project keeps its own switch. New sessions already use the changes. For the open ones, **Pending changes** offers **Restart sessions…**; busy ones stay pending until they finish.

> **Note:** `.mcp.json` goes to the repository: don't write secret values in it. Use `${VARIABLE}` and define the variable in your environment.

## Approving a repository server

A new `.mcp.json` server shows **Waiting for approval** and is off: it doesn't start until you approve it. Turn its switch on to approve it in this project. The ones you add are approved already.

## When changes apply

Every session of the project, with any agent, gets its servers when it starts. After a change, the bar **Changes apply when the sessions restart.** offers **Restart sessions**: it restarts the project's open sessions resuming their conversation, except the busy ones, or **Later**.

## Which agents get them

- **Every agent** (Claude Code, Codex, OpenCode, Qwen Code and ACP agents) gets what this tab shows: the built-in server, this project's own, the repository's ones you approved and your global ones, with the switches here.
- A server some agent doesn't support says so in its row, for example **Sessions of Codex don't get it: they don't support SSE servers.** It doesn't reach that agent, and the session says so once in the chat.
- Each agent also uses the servers in its own configuration, such as `~/.codex/config.toml` for Codex. Those don't show here, and this tab doesn't turn them off.

## Ask Koe

Koe manages the servers of any project: "turn Stripe off in the web project", "add the GitHub server to the shop project". It lists them, adds and removes a project's own, and turns any of them on or off in that project alone. It manages the global servers too: "create a global Sentry server", "remove the global AWS one".

- When you ask it for a server in one project with the name of a global one, it creates one of this project that starts from the global's definition, with its values, and replaces it here alone: "in lighthouse, use AWS with the lighthouse profile".
- It can remove a server kept in Claude Code's configuration of a folder: the global one with the same name applies again. If you ask it to change it instead, it moves it to **This project's own** and removes it from that configuration.

It asks you before each change, also in auto mode.

Koe never asks for a key in the chat. When a server needs one, it adds it with the value empty, and you fill it in: for a project's server, here with **A value is missing**; for a global one, in **Settings** › **MCP servers**.

## Where the keys are

- KoeCode keeps the ones of **This project's own**, private to that project: they don't go to the repository, no other project sees them, not even one with the same folder, and they never show in Koe's conversation or on a phone, where they come masked.
- A `claude` you start by hand in a terminal doesn't see the servers of **This project's own**: only KoeCode's sessions get them. It does see the repository's and the global ones.
- Global servers stay in your Claude Code user configuration (`~/.claude.json`), and the repository's in `.mcp.json`.
