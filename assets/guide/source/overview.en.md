KoeCode lets you work with coding agents by talking: **Claude Code**, Anthropic's coding agent, and also Codex, OpenCode and other agents that speak ACP. The agents run in the KoeCode **engine**; the app connects to it and shows its sessions. Each **session** is an agent working in a folder, with its own terminal, conversation, files, Git and tasks; **projects** group sessions.

## What you can do

- [Talking to the agent](koe-guide:voice): it listens, works and answers out loud.
- [Projects and sessions](koe-guide:projects): organise work in projects, with a main session and others in parallel.
- [Inside a session](koe-guide:session) and [Files and Git](koe-guide:files-git): see what the agent does in the terminal or the chat, its files, Git and a terminal of your own.
- [Tasks](koe-guide:tasks): keep tasks on a board the agent also uses.
- [Project processes](koe-guide:processes): keep a dev server running and watch its output.
- [Knowledge base](koe-guide:knowledge): have agents remember how things are done and what's worth knowing.
- [Plans and Koe](koe-guide:plans): hand off a big job that agents do and review step by step, or let Koe run your projects.
- [Messages between sessions](koe-guide:messaging): have one session hand work to another.
- [Agents](koe-guide:agents) and [Engines](koe-guide:engines): which agents an engine runs, and use engines on other computers.
- [Phones and other devices](koe-guide:devices): follow everything from your phone, voice included.

## Before you start

- **You need the engine.** Agents run in it, on a computer of yours: the KoeCode app on a Mac, Windows or Linux brings one, and on a server it runs on its own as a service. The computer has to be on.
- **You need an agent on the engine's computer**, installed and signed in with your account there. **Claude Code** is the default; if the engine has others, you can pick one for each project, which its new sessions will use, or for a session when you create it.
::: mac
- **The engine is inside the KoeCode app**, which has to be open. The app can also connect to engines on other computers.
:::
::: desktop
- **When no engine is running on this computer, the app starts its own.** It can also connect to engines on other computers, and their sessions show in the sidebar, each engine in its own group.
- **Voice runs on this computer.** The speech recognizer and the voices are downloaded once and work offline.
:::
::: ios android
- **This device is a remote control.** It sees and drives the sessions of all your engines at once and creates projects and sessions on them; nothing runs on the device itself.
:::

::: mac
> **Tip:** closing the window doesn't stop sessions: they keep running and the Dock icon brings you back.
:::
::: desktop
> **Tip:** quitting the app can leave the engine of this computer running with your sessions, or stop them: the app asks you when you quit.
:::

## What it doesn't do

- **You can't interrupt the agent by talking** while it answers: the **Skip** ![](sf:forward.fill) button cuts the reading and **Cancel** ![](sf:xmark.circle.fill) stops the work.
- **The Git view doesn't switch branches or show history**: it reviews, stages, discards and commits. For the rest, ask the agent or use a terminal.
- **Some agents are chat only**: they have no terminal of their own, and the session says **Chat only**.

## Common ways to use it

- **Coding on a walk**: turn voice on in your phone with your headphones in, explain what you want and listen to how it's going.
- **Delegate and get on with your day**: hand it something, mute the microphone and, if you work with several sessions, a tone tells you when another one finishes.
::: mac desktop
- **See the changes while it works**: keep the agent on the left and Git on the right.
:::
::: ios
- **Review from the couch**: the iPad has the same tabs as the Mac (files, Git, tasks, plan).
:::
