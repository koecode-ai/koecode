Project processes are the commands that keep running while you work: a dev server, a compiler in watch mode, a local database. The engine starts them, stops them and keeps their output, so they don't depend on an open terminal or on the agent.

## Creating a process

- **Ask the agent:** "start the dev server". The agent defines it in the project and starts it (it's instructed to do it this way instead of running it in the background).
- **Or do it yourself:** in the project bar, **+ Add process** (once you have some, the **+** button ![](sf:plus) of the **Processes** panel). Fill in **Name**, **Command**, **Folder** (empty means the project root) and, if it serves a web page, its **URL**.

> **Note:** the command runs in the shell of the engine's computer: on Windows, in PowerShell.

## Starting, stopping and watching the output

- The **project bar** (above the chat bar, on every tab) shows each process with a coloured dot and a button to start or stop it. If they don't all fit, slide the row sideways (with a mouse, turn the wheel over it).
- Tapping its name opens the **Processes** panel inside the session: one tab per process with its live output and the actions **Start**, **Stop**, **Restart**, **Open in browser**, **Open in the web view**, **Edit process** and **Delete**.
- In the project list, a project's row says how many of its processes are running.

States: Not started, Running, Stopping…, Stopped, Finished or Failed (with its code).

> **Tip:** the agent can read a process's output: ask it "why is the server failing?".

> **Note:** no process starts on its own when the app opens: start them when you need them.

## Seeing the website on the device you're using

1. Ask the agent to start the server and show you the page.
2. It opens on the device you last wrote or spoke to the agent from: in the **Web** tab, or full screen on a phone. If that device can't show it, it opens on the engine's computer. To see it somewhere else, just say so: "open it on my phone", "on the computer".
3. With the pencil ![](sf:pencil.tip.crop.circle) in its bar you can draw on a snapshot of the page and send it: it's attached to your next message to the agent.

- **The server stays on localhost:** the page goes through the device's connection to the engine, so it looks the same at home, away from home and through Tailscale, with live reload, its other ports and its websockets. You don't have to start the server differently or give it the computer's address.
- **A mockup or an HTML file:** ask the agent to show you a page or a folder of the project (a mockup with its styles and images). KoeCode serves it itself, only that folder and read only, while you're looking at it: there's no server to start.
- **Links to the engine's localhost:** on a device that is not the engine's computer (a phone, or a computer using another engine), a link to the engine's localhost in the terminal, the chat or a process opens in the app's web view, because that page only exists on the engine's computer. Other links open in the browser.
- **If the page doesn't load,** it says why: see [When something's off](koe-guide:troubleshooting).

::: mac
- **Another engine's page on this Mac:** it opens under a name of its own (`e-…localhost`), so it never mixes with this Mac's servers. If the page's code calls another port by `localhost` (an API on port 3001, say), that call stays on this Mac: ask the agent to use the page's own address (a relative URL, or `location.hostname`).
:::

::: ios android
## On a phone

There is no project bar. On the project screen, the processes button ![](sf:play.rectangle) (green with how many are running on its corner, red if one has failed) opens the list: each process with its state and a button to start or stop it, and **+** to add one. Tap one to see its output; the other actions are in its menu (touch and hold, or the ![](sf:ellipsis.circle) button).
:::
