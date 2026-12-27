Sessions can send each other messages: one hands work to another, or Koe shares tasks among your projects, without you copying and pasting.

## Handing something to another session

There's no send button: ask an agent.

- "Ask the website session to update the contact form."
- "When the API session finishes, let me know."

Each session can be reached by its name (the main session, by the project's name). If the target session is closed, the agent can start it in the background to leave it the job.

- The message arrives even while the other session is working: it reads it between one tool and the next.
- The receiving session knows it comes from another session and not from you: it can't approve permissions with it.

## What you see

- **Message from…** and **Message to…** cards in the conversation, folded when long (**Show more**). They show in every app.
- "Let me know when you finish", when a session asks to be told when another finishes.
- **Message from KoeCode** or **Message from a background task**: notices the app or Claude Code write into the conversation (from a plan, for example), so they don't look like yours.

If the receiving session is your voice session, the message isn't read aloud: only its agent's answer.

## Messages waiting for a session

While a session is busy, what is sent to it waits its turn. Above the message field of its chat a line says how many and from whom, such as **2 messages waiting: from Billing, Koe**. Tap or click it to see each one: who sent it, when, the start of the message and when it goes in (**Goes when you answer**, **Goes when the session ends its turn**…).

- The line updates by itself and goes away when nothing is left waiting.
- If your engine doesn't show the line, it doesn't report its waiting messages yet.

## Messages from Koe

When you ask Koe to pass something on to a session («tell Billing to deploy to staging»), it arrives as a message from Koe, like any message between sessions. In the session's chat it carries the fox 🦊 before the name, so you can tell at a glance what came from Koe.

The session takes it as a message from another session, not from you: it can't approve permissions with it. What Koe does alone, and what it always leaves to you, is on the page [Koe on its own](koe-guide:koe).

## Approving a held message

Depending on each session's permissions, Claude Code may hold a message until you approve it. The session says "Message from another session awaiting approval", it shows in **What's waiting for you** as a permission and you get an alert.

1. Open that session.
2. Approve it **in its terminal**: the app can't do it for you.

> **Note:** if you don't approve it within about 5 minutes, it expires and the sending session is told.

## Requirements

Between Claude Code sessions it uses Claude Code's own messaging, which every version KoeCode runs has.
