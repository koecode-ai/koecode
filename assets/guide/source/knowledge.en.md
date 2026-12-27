The **knowledge base** keeps what you don't want to explain again: how things are done and what's worth knowing. Agents see its index and read each entry when they need it. It lives in the engine, so every app shows the same list: a project's in its **Context** tab, below the **Project context**; the global one in Koe's **Knowledge** tab.

## Procedures and notes

It is a single list, and each entry has a kind you can change at any time:

| Kind | For | How agents use it |
|---|---|---|
| **Procedure** | How something is done: publishing a release, downloading some data, putting a report together. | As a skill: they load it on their own when needed, and you can call it in the agent's terminal with `/project:name` or `/global:name`. |
| **Note** | Information: a decision and its reasons, the history of something, where things live. | They see its description in the index and read it when they need it. |

What the project *is* goes in its context, which is loaded whole into every session. Temporary things (progress, to-dos, one-off steps) belong in tasks or plans, not here.

## Saving something

- **Ask the agent:** "save how we published the release". When a procedure or a decision worth keeping comes up, the agent offers to save it, and only saves it if you say yes.
- **Or do it yourself:** in the list, **Add** › **New procedure** or **New note**. Fill in **Title**, **Description**, **Tags** and the **Content (Markdown)**, and press **Save**.
- The **Identifier** is optional: left empty, it comes from the title. It is the skill's name.

> **Tip:** take care of the description, one line saying when to use the entry: it is what agents see in the index and what decides when they load it.

## Reviewing what agents save

Each row shows its kind, title, description, tags, who wrote it and when. An orange dot marks what an agent wrote and you haven't reviewed yet.

- Open it and press **Mark as reviewed**, or change it with **Edit** and save it: what you save counts as reviewed.
- In the ![](sf:ellipsis.circle) **More actions** button: **Turn into a note** or **Turn into a procedure**, and **Delete** (it goes to the Trash).

## Global or per project

| Base | Where | Who sees it | Who writes it |
|---|---|---|---|
| **Project** | **Context** tab of any session of the project | That project's sessions | You, its sessions and Koe |
| **Global** | Koe's **Knowledge** tab | Every session | You and Koe |

Plan agents use the procedures of both (not the notes). If a project session finds something that applies to everything, it tells you so you can save it through Koe.

> **Note:** an open session finds new entries when it searches, but may not have them in its index or among its skills until you close it and open it again.

## From any app

It is the same list, the engine's, and works the same way everywhere. What you save counts as yours and reviewed, and what an agent saves shows up on its own while you have it open. It needs the connection to the engine.

You can also ask the agent by voice: "what do we have saved about the deployment?".

::: ios
On iPad, in a narrow split view, the list and the entry take turns.
:::

::: ios android
## On a phone

- **The project's:** behind the ![](sf:info.circle) button of the project, with the context first, or from a session's **More** menu › **Knowledge**.
- **The global one:** in the ![](sf:ellipsis.circle) **More** menu of Koe's chat › **Knowledge**, or in the ![](sf:ellipsis) menu of Koe's capsule at the foot of the list › **Global knowledge**.
- Tap an entry to open it and **Knowledge base** to go back to the list.
:::
