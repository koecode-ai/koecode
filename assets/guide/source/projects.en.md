A **project** groups sessions around a root folder, and those sessions share tasks, plans, processes and context. Each **session** is an agent working in a folder of the engine's computer, with its own conversation and terminal. For one-off jobs you can also have **loose sessions**, without a project.

## The main session

Every project has one: it carries the project's name and works in its root folder. Entering the project shows its sessions, main first, and you pick one to open: browsing a project never launches an agent. In the session list it wears the project's icon and, in **Active**, it comes first, with the project's other open sessions below it.

- It can't be deleted or moved to another project (it goes only if you delete the project).
- It has no task area, so it sees all of the project's tasks.
- Another session working in the root can be promoted with **Make main session**, in its context menu.

::: mac
The others change project with **Move to project**, in their context menu: **None** makes them loose. They keep their folder and their conversation.
:::

The **other sessions** are for parallel work or for a specific part (the website, the app, the docs).

> **Tip:** open the other sessions at the root too, so their agent sees all the code.

## Creating a project or a session

1. Press the ![](sf:plus) button of the session list. Inside a project, it suggests that project and its root folder.
2. Choose **New session**: the **Engine** if you have more than one, the project or its folder, the **Agent** and, if you want, the **Name**, which is the folder's by default.
3. Create it: it opens, ready to talk.

- The form already shows the agent it will start on: the project's or, if it has none or it can't start, the engine's default agent. Change it only if you want another one for that session.

::: mac ios desktop
- Below it is the **Model**, if the agent offers several: the project's or the agent's default model.
:::

::: mac ios
- **New project…**, at the end of the **Project** menu, asks for the name (the folder's by default), the **Root folder**, the **Agent** and the **Model** its new sessions will use, a **Color**, an **Icon** and, if you want, a **Picture**, shown instead of the icon. Nothing is created until you create the session.
- The folder of an engine on another computer is chosen among its own: open one and press **Use**, or add one with **New folder…**. Those that already are a project's root are dimmed, with its name.
:::

::: mac
- **New session** also lets you choose the **Folder**: the project's root or another one.
- **New project** is also in the ![](sf:plus) button: creating it opens its main session. If the folder has a logo, KoeCode offers it as the picture in one click.
- **Project agent**, in the context menu of a project of this Mac and in the project's menu next to the session title, changes the agent and the model of the sessions you create from then on. The ones you have stay as they are.
:::

::: desktop
- In **New session**, the **Folder** decides the project: the root of one or a subfolder. If it's in none, **New project…** creates one with it, together with the session.
- **New project**, in the ![](sf:plus) button, asks for the name (the folder's by default), the **Root folder**, the **Agent** and the **Model** its new sessions will use, a **Color**, an **Icon** and, if you want, a **Picture**, shown instead of the icon. Creating it opens its main session.
- The folder of an engine on another computer is chosen among its own: open one and press **Use**. For a project you can add one with **New folder…**; those that already are another's root are dimmed, with its name.
- **Project agent**, in a project's context menu and in the project's menu next to the session title, changes the agent and the model of the sessions you create from then on. The ones you have stay as they are.
:::

::: android
- In **New session**, the **Folder** decides the project: type its absolute path on the engine's computer, a project's root or a subfolder. Your projects' roots that match show below.
- If it's in no project, **New project…** asks for the name, which is the folder's by default, and the **Root folder** (created if missing). Nothing is created until you create the session.
:::

- With no projects yet, create one with **New project…** and carry on with the session, which becomes its main session.

::: mac desktop
- The first time you create a project on this computer's engine in a folder, KoeCode asks whether you trust it. The engine keeps your answer and passes it on to the agents that support it, which no longer ask in their terminal; other agents may still ask you.
- On upgrade, KoeCode trusts existing project folders and their subfolders. It keeps earlier decisions, including folders you declined. It skips your home folder, its ancestors and drive roots.
:::

- **New session** only offers the agents installed on the engine; **More agents…** opens **Settings › Agents**, with all of them and how to install them.
- You can also ask an agent or Koe to open a session. What you create on another device shows up on its own.
- The project's context menu renames it, changes its colour, icon, image or root folder, or deletes it (choosing whether its sessions go too). Its tasks and knowledge base go to the Trash.

## Moving between sessions

| I want to… | How |
|---|---|
| Go to the next or previous open session | Use the keyboard shortcut (below) or swipe sideways inside the session. On iPhone, you move through all open sessions in the order you interacted with them. On Android, you move through open sessions in the list you came from. |
| Jump to another open session of the project | The drop-down of the session's title |
| Go to the one that has waited longest for me | Its keyboard shortcut (below; repeat it for the next one), or say "take me to the next session that needs me" |
| Change how the session list looks | At the top of the list: **Projects** (folder), **Active** (bolt, only open ones) or **What's waiting for you** (tray) |
| Put them in my order | Drag projects and sessions in the list |

In the list, the bell ![](sf:bell.badge.fill) marks a session that is waiting for you (a permission, a question or a block) or whose agent finished while you were not looking at it, and the row of its project too. It goes when you answer or, if it had finished, when you open the session. What Koe asks you does not light it: it is in **What's waiting for you**.

::: mac
- **⌃Tab** / **⌃⇧Tab**: the next or previous open session.
- **⌘⇧A** (Window menu › **Next Session Needing You**): the one that has waited longest for you.
:::

::: desktop
- **Ctrl+Tab** / **Ctrl+Shift+Tab**: the next or previous open session.
- **Ctrl+Shift+A**: the one that has waited longest for you.
:::

The list shows the sessions grouped by project, and by engine when you use several, each with its state, its branch and its last activity. A project row shows how many sessions it has and, when some are running, its processes.

::: android
Pull the list down to refresh it.
:::

## What's waiting for you

The **What's waiting for you** view lists what is stopped waiting for you, newest at the top: the engine keeps it, the same on every device. Its count is on the selector. Each row says why:

- **Asks for permission** or **Has a question**: answer it from there.
- **Blocked**, with its reason when the engine knows it for sure: a startup dialog (trusting the folder, signing in), out of credits or usage limit (with when it's available again), expired credentials or a service down, the agent closed, a message not delivered, its plan needs something, or the agent's automatic mode denied something.
- **Its plan needs you**: a plan that can't go on without you, through the session that owns it.
- **Escalation** from Koe: its topic, and below it «Decide» or «Your turn» with the question or the task; open it to answer it (see [Koe on its own](koe-guide:koe)).

A session that only finished its turn is not here, even if you enable an alert for each reply. Nothing is dismissed by hand and nothing gets stale: a row goes as soon as what it waits for is settled, on any device.

## Alerts

KoeCode alerts you when a session needs you or a plan finishes, on all your devices. Which alerts you get, how they sound and how to answer them without opening the app is in [Notifications](koe-guide:notifications).

## Clear, close or delete

| Action | What it does |
|---|---|
| **Clear context** (circular arrow) | Starts the agent's conversation from scratch, without closing the session. |
| **Close session** (![](sf:xmark.circle)) | Stops the agent; the session stays in the list to open later. |
| **Delete session** | Removes its settings and history, never the project folder. |

::: mac
**⌃Q** closes the session.
:::

::: desktop
**Ctrl+Shift+W** closes the session.
:::

In the list, a session row's context menu has **Start** when it's closed; **Close session** and **Clear context** when it's open; **Done** when it replied; and **Delete session**, which asks you to confirm (Koe can't be deleted or renamed).

Sessions run in the engine: closing the app doesn't stop them, only **Close session** does.

## Project context

The **Context** tab keeps a text about the project: what it's about, who it's for, how its parts fit. It's added to the instructions of every session of the project, and of its plan agents, **when they start**. Tap **Edit** to change it.

::: ios android
On a phone it's behind the ![](sf:info.circle) button of the project screen.
:::

The context comes first in a list: below it are the project's procedures and notes, which agents read only when they need them (page [Knowledge base](koe-guide:knowledge)).

> **Note:** sessions that were already open keep the previous context until you close and reopen them.

## Project MCP servers

The **MCP** tab shows the MCP servers every session of the project gets, with any agent, grouped by where they are saved. **Add server** creates one for this project alone, which no other project sees, and the switch turns any of them off here only. [MCP servers](koe-guide:mcp) explains it.
