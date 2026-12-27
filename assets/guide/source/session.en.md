Each session has a vertical bar of icon tabs on its left (with a mouse, hovering shows their names). A phone shows just the conversation, with the same places in its top bar and its menu.

## When you reopen KoeCode

In **Settings › General** you choose whether KoeCode reopens your sessions and when their agents start. [General](koe-guide:general) explains it.

## The tabs

| Tab | What it's for |
|---|---|
| ![](sf:sparkles) **Agent** | The conversation with the agent, as a terminal or as a chat. |
| ![](sf:folder) **Files** | Explorer and editor for the session's files. |
| ![](sf:checklist) **Tasks** | The project's task board. |
| ![](sf:apple.terminal) **Shell** | A plain terminal in the session's folder, for your own commands. |
| ![](sf:arrow.triangle.branch) **Git** | The repository's changes, if the folder is a repository. |
| ![](sf:globe) **Web** | When the agent opens a page for you, also one of the engine's localhost (page [Project processes](koe-guide:processes)): back, forward, reload, **Open in the browser** and close it. |

If the session belongs to a project, the project tabs follow after a line, the same on all its sessions:

| Tab | What it's for |
|---|---|
| ![](sf:point.3.connected.trianglepath.dotted) **Plan** | The project's plans (page [Plans and Koe](koe-guide:plans)). |
| **Sessions** | The project's sessions with their state, main first. |
| ![](sf:text.book.closed) **Context** | The project's context and [Knowledge base](koe-guide:knowledge). |
| ![](sf:puzzlepiece.extension) **MCP** | The project's [MCP servers](koe-guide:mcp). |

Koe has no project: instead it has the **Knowledge** tab (books), with the global knowledge base.

Each one has its icon, its name and a ![](sf:questionmark.circle) **?** button at the top that opens its page in this guide.

> **Tip:** on a computer, the **?** at the foot of the tab bar opens this guide.

## Attaching images in chat

::: mac
Paste a screenshot, image or image file into the chat field with **⌘V**. You can also drag it into the field.
:::

::: ios
Tap the paperclip in the chat field and choose **Photos** or **Files**. On iPad you can also drag an image into the field, choose **Paste** or press **⌘V**, even if you copied it on another device using Universal Clipboard.
:::

::: desktop
On Windows and Linux, press **Ctrl+V** in the chat field to paste a screenshot, an image or an image file. You can also drag the file into the field.
:::

::: android
On Android, tap the paperclip next to the field and choose **Photos** or **Files**. You can also paste an image or insert one from the keyboard.
:::

Open a thumbnail to review the image before sending. Close the viewer to keep the draft as it is, or choose **Remove from message** to remove just that image. You can also use the cross on the thumbnail.

Send up to 16 images with or without text. If you switch sessions, the images stay in the draft.

Tap an image in the conversation to enlarge it. The engine keeps images for seven days.

## Pasting images in another computer's terminal

When the session runs on another computer, KoeCode sends the image to its engine, which saves it there and pastes its path in the terminal. It doesn't press Enter, so you can keep writing your message.

::: mac
In the agent's terminal, paste with **⌘V** or **Ctrl+V**. In the **Shell** tab, use **⌘V**.
:::

::: ios
Choose **Paste** in the terminal's menu or press **⌘V**. In the agent's terminal **Ctrl+V** works too.
:::

::: desktop
In the agent's terminal, paste with **Ctrl+V** or **Ctrl+Shift+V**. In the **Shell** tab, use **Ctrl+Shift+V**. You can also choose **Paste** in the context menu.
:::

::: android
In the agent's terminal, touch and hold and choose **Paste**, or press **Ctrl** and then **V**.
:::

If you copied text together with an image, the text is pasted. If the image can't be sent, KoeCode tells you and discards anything you typed or pasted after it.

## Switching between terminal and chat

The **Agent** tab shows the conversation as the agent's own terminal or as a chat view that's easier to read.

::: mac desktop
Switch with the button next to the session's title. Its icon shows where it takes you, not where you are: in the chat, the terminal's prompt **›_** (**View terminal**); in the terminal, the chat's bubble ![](sf:bubble.left) (**View chat**). It is joined to **Clear context** ![](sf:arrow.counterclockwise). It shows only with the agent in the active panel.

The title has two parts, and each opens its actions below it. The project opens **New session** in that project and the project's options in the list: rename it, its color, its icon, its agent, its folder and delete it. The session's name opens **Koe, Look After It** or **I'll Look After It**, **Duplicate session**, **Close session** with its shortcut and **Clear context**, among others: it is the same menu as the session's in the list. Koe and sessions outside a project have only their name. To go to another session or project, use the list.
:::

::: ios
On the iPad, the header is a computer's. The button next to the title shows where it takes you: in the chat, **›_** (**View terminal**); in the terminal, the bubble ![](sf:bubble.left) (**View chat**). It is joined to **Clear context** ![](sf:arrow.counterclockwise). It shows only with the agent in the active panel.

The title has two parts, and each opens its actions below it. The project opens **New session** in that project. The session's name opens the same menu as the session's in the list, with **Close session** and **Clear context**. Koe and sessions outside a project have only their name.
:::

::: ios android watch
On a phone, switch with the chat ![](sf:bubble.left.and.bubble.right) / terminal ![](sf:apple.terminal) button of its toolbar; next to it are **Clear context** and **Close session**.
:::

- The view sessions open in on this device is chosen in [General](koe-guide:general). Your choice within a session takes precedence.
- Each new OpenCode session starts its own conversation, even in the same folder. Reopening the session brings you back to that conversation. KoeCode hides the tab bar. If you use `/new` or choose another conversation with `/sessions`, the chat follows it when you send your first message there from the terminal.
- If the agent has no terminal of its own (as with some ACP agents), the session is always used from the chat. On a computer or a tablet, the terminal's button is disabled and says why; on a phone, you see **Chat only** instead of the button.
- You type in the terminal as in any Claude Code, from a phone too.
- A session's terminal shows on one device at a time: the last one that asked for it. Pressing **Terminal** asks for it, and so does opening the session on a device that shows it in the terminal, even if another device has it. The device that loses it goes back to the session's chat; if you leave a session in the chat, coming back to it doesn't take it. Switching to the preview or the files and back to the agent doesn't move it, nor does a reconnection. A process's or the Shell's terminal shows **Open on** and the device's name instead, with **Open here**. Terminals of different sessions don't affect each other.
- In the chat, each subagent the agent launches shows as a card with what it's doing, whether it's still working, the tool it's using and how many it has used. Subagent tools don't appear one by one.
- A message's context menu has **Copy**, or **Copy selection** when you've selected part of it.

## The chat's work thread

The chat shows what the agent really does, the same for every agent in chat mode (Claude Code, Codex, Koe and the ACP agents). What you write keeps its bubble on the right. The agent's text has no bubble: on a computer or a tablet it is a centered column, and on a phone it takes the whole width.

Consecutive steps appear together in a card. Each row stays visible when you open or close its details. Your messages and the agent’s replies stay outside.

After 10 seconds a running step shows elapsed time until it finishes. The icon on the left is blue while working, green on success and red on failure. Reducing motion stops the pulse. Each agent uses its own tool names. ACP agents show the action title. Screen readers announce the action in your language and the status.

- **Reads and searches** in a row are one step, such as “Read 3 files · Grep recipes”. It opens with the list of files, with their lines, and the searches.
- **Edits**. “Edit name +N −M” shows added lines in green and removed lines in red. Claude Code uses “Write” to create a file. Expand the step to see the change and its path. Details are unavailable while the icon is blue. A notice tells you if only the beginning is shown.
- **Commands**. A command that spans several lines or does not fit in the header appears in full when expanded. If it fits, it opens only when there is output and shows just that output. If it fails, the reason stays red even when collapsed. “Exited with 1” indicates an error code. Without a nonzero code, you’ll see the signal or a failure message. Failed commands with output start expanded. For long output you see the last 40 lines.
- **Thinking…** replaces **Working** while the agent thinks. The clock keeps counting from the start of the turn. The contents of the thought are never shown or read aloud.
- Press the **underlined name** in a row, above a change or in the list of files read to open it in **Files** at the specified line if available. Press the rest of a row with a chevron to toggle details. The two actions also work independently with a keyboard. Other details start collapsed.
- **Working · 1 min 4 s** appears at the bottom of the active card, or separately after an agent message. It disappears when permission is requested or the turn ends.
- Only the time line follows the final message, for example “9:33–9:37 · 4 min · 9 steps”, with no file summary.
- Under your bubble you only see something when there is something to say: **Queued**, **Not sent** with **Retry**, or **Cancelled**.
- A session from before this, or an agent that gives less, shows what there is: a step without its details simply doesn't open.

**The agent's plan** shows in a bar above the chat bar, never in the thread: «Plan», its progress, «2 of 5» and the step in course. Tap it to see every step: done with a green ✓, in course with a spinner, pending with an empty circle, and **High priority** in orange. It changes in its place as the agent goes on and goes away when the turn ends. With Claude Code it is its to-do list.

::: ios
On the iPhone, the plan is a floating card above the voice bar.
:::

**A permission** shows in the thread, where its step is, as a card with an orange border: «Run this command?» with the command, the change of an edit, or **Permission required** with the tool. Its buttons are the agent's options, in its order and with its names, such as **Allow once**, **Always allow** or **Reject**; if the agent doesn't name them, they are **Allow**, **Always** (when the agent accepts it) and **Deny**. The first is filled and the one that rejects is red. If the chat is scrolled up when it arrives, the chat goes down to it. With voice mode on, saying «allow», «always» or «deny» answers it. Once answered, it stays as a step with the option chosen in gray at the end. In the agent's terminal, a permission is answered as always.

::: mac ios
When you answer it with your voice, the card briefly highlights the option you chose before sending it.
:::

## Approving the agent's plan

If an agent other than Claude Code works in plan mode, it only plans. When it finishes and the session is idle, the chat shows the **Plan mode** card:

1. Read the plan the agent proposes.
2. Tap **Approve the plan and go on**. The session goes back to the agent's default mode and the agent carries out the plan in the same conversation.

- If the engine can't change the mode, its reason shows in the chat.
- Claude Code asks for approval in its terminal, and Koe doesn't use plan mode: the card doesn't show for them.

## Seeing the usage

The session's status bar shows the subscription usage of the session's agent, never another's (its icon, the percentage of the window that limits it and how long until it resets; amber near the limit and red when used up) and the context used, with a green, amber or red bar as the engine judges it. Click or tap it for the detail: input and output tokens, context, cost, model, when each window resets, the account and how long ago it was checked; opening it makes the engine ask the agent again if its figures are old.

::: ios
On iPhone it's in the ![](sf:ellipsis.circle) menu › **Token usage**.
:::

- Only what the agent reports shows up.
- While an Antigravity session is running, you can see the percentage used and the weekly reset date for each model group that reports them. If you switch accounts outside KoeCode, the change appears at the next check.
- GitHub Copilot shows the percentage of your monthly allowance used and when it resets. It appears only when the CLI reports a limit, a percentage and a reset date.
- At 90 % of a window, or when the engine warns, the line is highlighted.
- **View full usage** (Claude's `/usage`) only shows in Claude Code sessions.

::: mac desktop
> **Tip:** the **Effort** each agent that supports it starts with is chosen in **Settings › Agents**.
:::

## What the session is doing

The list, the status bar and **What's waiting for you** say what each session is doing, as the engine sees it: working, idle, **Waiting for permission**, **Waiting for your answer** (a question from the agent) or **Blocked**. A block carries its reason when the engine knows it for sure, for example «Blocked: out of credits or usage limit · available again: 18:00»; a startup dialog of the agent's own, such as trusting a folder, is answered in its terminal. **What's waiting for you** puts the newest at the top.

- **Waiting for its background work**: the agent ended its turn but left something of its own running (tests, a build, a subagent), and it goes on by itself when that ends. The dot stays blue, as while working, and the end of the turn alerts neither you nor Koe until it is really over. Meanwhile you can write to it.
- When the agent's automatic mode blocks a tool, the chat shows that step as **Blocked by the agent's automatic mode** with the reason it gave, so a block is never silent.

## Writing to the agent

At the very bottom is the chat bar, the whole width, on every tab. It holds the **Message the agent** field in the middle, also outside the chat, so you can write to the agent from any tab. What you write shows in the chat. Over the agent's terminal there is no field: there you type in the terminal itself, and the bar keeps only stop and the waveform. The field grows up to six lines and then scrolls. While the agent works, the stop button ![](sf:stop.fill) shows on the left, and you can keep writing to it.

::: mac desktop
As soon as you type, the arrow ![](sf:arrow.up) to send shows inside the field, at its right end. The waveform ![](sf:waveform) to [talk](koe-guide:voice) is at the bar’s right.
:::

::: ios android
The waveform ![](sf:waveform) to [talk](koe-guide:voice) is at the bar's right. As soon as you type, the arrow ![](sf:arrow.up) to send takes its place, and the waveform comes back when you empty the field.
:::

::: ios
- On the iPad the bar is at the very bottom, and the first swipe up from the screen's bottom edge is the app's: swipe again to go to the Home Screen.
:::

::: mac ios
- With a hardware keyboard, **Return** sends; **⇧Return** or **⌥Return** starts a new line.
:::

::: android
- With a hardware keyboard, **Enter** sends; **Shift+Enter** or **Alt+Enter** starts a new line.
:::

::: ios android
- With the on-screen keyboard, Return starts a new line and the arrow sends.
:::

::: desktop
- **Enter** sends; **Shift+Enter** starts a new line.
:::

- Each session keeps what you had typed when you switch to another one. In voice mode you can keep typing in chat on a computer. On phones and tablets your draft returns when you finish.
- Without a connection to the engine you can still send: the message shows in the chat marked **Queued** and goes out as soon as the engine is back. After more than two minutes it is marked **Not sent**.

::: mac
On the Mac, a session of another engine that is offline shows its notice instead of the chat, and the bar waits for it to come back.
:::

## Seeing several tabs at once

On a computer or a tablet, a session can show several tabs at once, each in its own panel. Each session remembers its layout.

::: mac ios
Split the session as you like, into two, three or four panels, on any side of any panel. Each tab is in one panel at a time.

- **The active panel** has a thin frame in the accent colour, inside it and on its four sides, when there are two panels or more. Click or tap anywhere in a panel to make it the active one, also inside the terminal, a page or the chat's field.
- **A tab of the bar opens in the active panel.** If it's already in another panel, that panel becomes the active one. The bar marks the active panel's tab, and the other panels' tabs in the accent colour. What the app opens by itself, such as Git from the branch or a file the agent opens, also goes to the active panel.

| I want to… | How |
|---|---|
| Split a panel | Make it active and open a tab's menu (right-click; on iPad, touch and hold it): **Split left**, **Split right**, **Split up** or **Split down** opens it in a new panel on that side. An option is dimmed when it would change nothing or doesn't fit |
| Open a tab on a whole side | With two panels or more, drag it to the outer edge of the content, or open its menu and choose **Whole window** and the side: **Split left**, **Split right**, **Split up** or **Split down**. The new panel takes that whole side, with half of the room, and the others share the other half |
| Close a panel | **Close panel** ![](sf:xmark) in the island at the top, or in the menu of a tab on screen; its room goes to the panel beside it. In the Shell and the Web, their ![](sf:xmark) also closes the panel |
| Open a tab beside | **⌘-click** it to open it to the right of the active panel; on a tab shown in another panel, it closes that panel |
| Resize | Drag the line between two panels: only those two change, and each panel has a minimum size |
| Use the keyboard | ⌥⌘ and an arrow moves to another panel; ⌃⌥⌘→ and ⌃⌥⌘↓ split; ⌥⌘W closes the active panel ([Shortcuts and handy phrases](koe-guide:shortcuts) page) |

- **The island at the top**, next to the title, has the active panel's buttons, whichever it is. With two panels or more it starts with the grey icon of its tab, which only tells you which one it is (it isn't a button), and from it you close any panel. With the agent, the terminal or chat button, **Clear context** and **Close panel**; with Files, Git, Tasks and the others, **Close panel**. With one panel there's no icon and no **Close panel**: the last panel doesn't close.
- **With the Shell or the Web in the active panel there's one** ![](sf:xmark) **only**. In the Shell, **Close terminal** asks you first, closes the shell on the engine and closes its panel; if it was the only one, the agent takes its place. In the Web, **Close the page** closes it along with its panel. Back, forward, reload and **Open in browser** stay in the page's bar.
- If the window gets too small for every panel, you see only the active panel, full size, and the tab bar keeps opening in it. When there's room again, the panels come back as they were, without you doing anything.
- With VoiceOver, the line between two panels says which panels it divides and how much the first one takes, and adjusts in steps of 5%.
:::

::: mac
Taking the Shell off the screen, by putting another tab in its place, doesn't stop it: it keeps running until you close it with **Close terminal**.
:::

::: mac ios
To place a tab, drag it over the content: with a mouse or a trackpad, click it and drag; on iPad, with your finger, touch and hold it, then move it (if you don't move it, its menu opens). The four edges of any panel open it in a new panel on that side, and the centre puts it in place of what that panel shows. With two panels or more, right at the outer edge of them all it opens on that whole side. Before you drop it, an accent-coloured rectangle shows the room it will take. An edge where it doesn't fit isn't offered.
:::

::: desktop
Split the session as you like, into two, three or four panels, on any side of any panel. Each tab is in one panel at a time.

- **The active panel** has a thin frame in the accent colour when there are two panels or more. Click anywhere in a panel to make it the active one, also inside the terminal, a page or the chat's field.
- **A tab of the bar opens in the active panel.** If it's already in another panel, that panel becomes the active one. The bar marks the active panel's tab, and the other panels' tabs in the accent colour. What the app opens by itself, such as Git from the branch or a file the agent opens, also goes to the active panel.

| I want to… | How |
|---|---|
| Split a panel | Make it active and open a tab's menu (right-click, Shift+F10 or the Menu key): **Split left**, **Split right**, **Split up** or **Split down** opens it in a new panel on that side. An option is dimmed when it would change nothing or doesn't fit |
| Open a tab on a whole side | With two panels or more, drag it to the outer edge of the content, or open its menu and choose **Whole window** and the side: **Split left**, **Split right**, **Split up** or **Split down**. The new panel takes that whole side, with half of the room, and the others share the other half |
| Put a tab where I want | Drag it over the content: the four edges of any panel open it in a new panel on that side, and the centre puts it in place of what that panel shows. With two panels or more, right at the outer edge of them all it opens on that whole side. Before you drop it, an accent-coloured rectangle shows the room it will take; an edge where it doesn't fit counts as the centre. Esc cancels |
| Open a tab beside | **Ctrl+click** it to open it to the right of the active panel; on a tab shown in another panel, it closes that panel |
| Close a panel | **Close panel** ![](sf:xmark) in the island at the top, or in the menu of a tab on screen; its room goes to the panel beside it. In the terminal, **Close terminal** closes the shell and its panel |
| Resize | Drag the line between two panels: only those two change, and each panel has a minimum size |
| Use the keyboard | Ctrl+Alt and an arrow moves to another panel; Ctrl+Alt+Shift+→ and Ctrl+Alt+Shift+↓ split; Ctrl+Alt+W closes the active panel ([Shortcuts and handy phrases](koe-guide:shortcuts) page) |

- The island at the top, next to the title, has the active panel's buttons. With two panels or more it starts with the grey icon of that panel's tab and ends with **Close panel**, except in the terminal and the page, which have one ![](sf:xmark) only, **Close terminal** or **Close the page**, that also closes its panel.
- If the window gets too small for every panel, you see only the active panel, full size, and the tab bar keeps opening in it. When there's room again, the panels come back as they were, without you doing anything.
- With a screen reader, the line between two panels says which panels it divides and how much the first one takes, and the arrows move it in steps of 5%.
:::

## The bottom

- **Project bar**: the project's name (takes you to the main session), the plans in progress and the project's processes with their start/stop button.
- **Chat bar**, under it at the very bottom: see "Writing to the agent", above, and [Talking to the agent](koe-guide:voice).

::: ios android
## On a phone

There are no tabs: you see the conversation and, at the top, the session's name with its status dot and, under it, the engine it runs on.
:::

::: ios
On the right are the chat ![](sf:bubble.left.and.bubble.right) / terminal ![](sf:apple.terminal) button, the tasks ![](sf:checklist) button and the ![](sf:ellipsis.circle) **More** menu with **Files**, **Git**, **Project processes**, **Web** (if the agent opened a page for you), **Clear context** and **Close session** (on Koe, also **Knowledge**).
:::

::: android
On the right is the ![](sf:ellipsis.circle) **More** menu, its only button, so the name has room: **Agent Terminal** (**Show Chat** while the terminal is on screen, **Chat only** for an agent without one), **Tasks**, **Files**, **Git**, **Project processes**, **Web** (if the agent opened a page for you), **Clear context** and **Close session** (on Koe, also **Knowledge**).
:::

::: ios android
- Each place shows when the engine offers it and the session has what it needs (a project, or a folder).
- If the session is closed, choosing the terminal starts it and shows its terminal as soon as it is running. If it cannot start, you stay in the chat with a notice that says why.
:::

::: ios
- The top also shows the project's icon. Shell and the project tabs are on iPad, which has the tabs.
- **Files** and **Git** open full screen: see [Files and Git](koe-guide:files-git).
- With the keyboard open, tap an empty spot of the conversation (away from bubbles, links and buttons) to hide it; what you were typing stays in the bar.
:::

## Common situations

- **Watch the changes while you talk:** keep Agent on the left and open Git on the right.
- **Run your own command** without disturbing the agent: the **Shell** tab.
- **Read a long answer calmly:** switch to the chat view.

::: mac
- **Quit KoeCode and stop the agents:** **KoeCode › Quit and Stop the Sessions** (⌥⌘Q). With plain **Quit**, or closing the window, the sessions are still there when you open KoeCode again; the Dock icon brings the window back.
:::

::: desktop
- **Quit KoeCode:** closing the window doesn't stop the sessions; when you quit, KoeCode asks whether to stop them.
:::
