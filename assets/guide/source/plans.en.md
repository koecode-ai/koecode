A **plan** is a big job split into a tree of steps, which agents do and review on their own. You see it in the **Plan** tab of any session of the project.

In a plan, agents work without asking for permission, and their commands can write outside the project folder. Use plans in projects you trust.

## From idea to your branch

1. **Ask for it by talking.** There's no button: tell any session of the project, or Koe, something like "let's prepare a plan for the migration to the new API". The agent prepares it with you from a template (below): its steps, what goes one after another and what at the same time, and a contract and a review for each block.
2. **Launch it** with **Start plan**, or ask the agent to. From then on it runs by itself.
3. **Answer what it asks.** Along the way it asks a few things of its owner: approving a contract, answering a stopped step (below).
4. **Integrate it** once it's **Completed** (you get an alert): review the branch and tap **Integrate**. It brings the plan's branch into yours and cleans up the working copy; if there are conflicts or unsaved changes of yours in the way, it stops without touching anything.

## How a plan works

- **A tree of steps.** Each step is done by a fresh agent, or holds other steps that run one after another or at the same time.
- **Blocks with a contract and a review.** A block starts with its contract: an agent writes what the block must meet and how each thing is checked. And it ends with its review: another agent, which built nothing, judges the work against that contract without changing anything. What it finds that keeps the work from being accepted is corrected and reviewed again, up to twice, with nothing for you to do. The reviewer checks every outstanding finding and everything the fix changed, even outside the original block. Only changed packages are tested. Unresolved issues still block approval. Style issues block approval only when a contract criterion requires that style. Failures that predate the plan are recorded as notes.
- **Which agent does each step.** The one the step chooses or, if none, the plan. When nobody chose one, the project's, as long as it can work unattended and is allowed in plans; otherwise the default agent of plans, in **Settings › Agents**. The project's model only goes with its agent.
- **It changes while it works.** A planner step adds the steps that build its block, and a step can split into several.
- **Nothing limits what it spends.** What it spent is reported, but doesn't stop the plan.

## What it asks of its owner

Its owner is the session that launched it, Koe or you. A session or Koe decides what is technical and brings you what is yours to decide.

- **Approving a contract.** The plan stops once a block's contract is written, and builds nothing of that block until it's approved. If it isn't right, it's sent back saying what must change and a fresh agent writes it again.
- **Answering or skipping a stopped step.** A step stops when its agent has a question or can't go on, when a review ends its two rounds with something left to correct, or when something fails. It says why. It's given an answer, and a fresh agent does the step again with it; it's left to go on as it is; or it's skipped, and the plan goes on without it.
- **Accepting unreviewed changes.** If a step changed files that no review covers, the plan is **Unreviewed**. When it's integrated it says which steps they are, and integrates nothing until whoever integrates it accepts it: a session or Koe asks you first, and Koe never accepts it on its own.

Whatever a plan asks for can always be answered by talking to a session of the project or to Koe.

Koe integrates a plan on its own only when it's completed, no step was skipped, no review was accepted with something left to correct and no change is left unreviewed, including what was done in parallel taken together. If the plan's owner answered a stopped review with a text, or if the contract was changed after a review, it doesn't integrate it on its own either. Any other it brings to you to decide.

In the **Plan** tab, the header says how many steps are done, how long the plan has been going, how many steps are working and how many wait for you. Below, each thing that waits for you is an orange card with its button.

- **Approving a contract.** Tap **Review contract**: the step opens with its criteria and how each one is checked. Tap **Approve** and the next step starts. If something isn't right, tap **Request changes**, write what must change and tap **Send changes**.
- **Answering a stopped step.** Open it from its card, tap **Answer**, write your answer and tap **Answer and continue**. If it can go on without one, another button says how: **Accept**, **Accept as it is**, **Deliver as it is**, **Go on as it is**, **Try again** or **Try again without answering**.
- **Skipping a step.** Open it and choose **Skip the step** in the step's ![](sf:ellipsis.circle) menu. It asks you to confirm.
- **Integrating.** When it ends, the card says **Done and reviewed: it's yours to integrate**, with the **Integrate** button. An unreviewed plan carries the **Unreviewed** label, and so does each step that causes it: **Integrate** names them, and it integrates only if you choose **Integrate unreviewed**.

A plan of Koe's asks you for nothing with cards: its stopped steps say **Waits for Koe**, but you can open them and answer too.

## The table of steps and their details

**Steps** is the plan's table. Each step has its number, its type (**Contract**, **Build**, **Review**, **Correction**…), its agent and its model, its status and its time: what it took, or how long it has been going. A review also says whether it passes and how much it found.

If a ready step is waiting, its status tells you why. Open the step to read the full text. It starts automatically when its copy, an agent or resources on the computer running the engine become available. If the plan pauses or an agent needs you to sign in, follow the plan’s notice.

The agent and the model are there before you start the plan: in gray, the planned ones, which change if you change the settings; in the normal colour, the ones that already did the step. **Default** means nobody chose a model and the agent uses its own.

- **Folding and unfolding.** Blocks start folded and say how many of their steps are done. Tap a block's arrow ![](sf:chevron.right) to see its steps, or **Unfold all** to see them all.
- **Opening a step.** Tap it: on a computer it opens beside the table, which stays in sight where there is room; on a phone, on a screen of its own. What you were writing in it is still there if you close it and come back.
- **What a step tells.** Which block it's in, how long it took and who did it or will do it. Its tabs are its **Contract**, its **Verdict**, its **Handoff** (what the agent told when it ended) and its **Brief**: each step has those of its type. A review that didn't pass says which step corrected it and how that ended. Last comes **What it spent**: its agents' time, their tokens and their cost.
- **More plan data**, under the table, holds its branch, its worktrees, how long its agents have worked and what they cost.

## While it works

- Agents work on a separate copy of the repository, on a plan branch: your folder isn't touched until you integrate. Steps that work at the same time each have their own copy.
- You can **Pause**, **Resume** or **Abort** the plan at any time. Aborting stops the agents but keeps the branch and the work done.
- The plan says **Waiting for disk** or **Paused for lack of disk** when space runs short. See [How a plan builds your project](koe-guide:plan-builds).
- Next to the plan's status is its run button, such as **Pause** or **Resume**. **Abort** is in the plan's ![](sf:ellipsis.circle) menu.

> **Note:** when a step stops, you get an alert on your devices, through the session that owns the plan. The rest goes on; the plan shows **Needs attention** once it can't move forward without you.

> **Note:** while the engine's computer sleeps the plan stops, and it carries on after waking. On a laptop on battery, closing the lid puts it to sleep.

::: mac desktop
> **Tip:** **Prevent sleep**, in [General](koe-guide:general), keeps this computer awake while a plan works.
:::

## Having several plans

A project can have several open plans.

::: mac desktop
With more than one, the top of the **Plan** tab shows a card per plan, and finished ones are under **Closed**.
:::

::: ios android
The plan shows once, with its title at the top. Tap the title to see the others: the open ones as cards and the finished ones under **Closed**.
:::

- You can prepare as many as you like at once.
- A plan won't launch if it works in the same folders as another one in progress: the button tells you which.
- The plan's ![](sf:ellipsis.circle) menu has **Archive plan** and **Delete plan**.

## Following its progress

The project bar shows each open plan with its progress: green while it works, orange when it needs attention. Tap it to open its **Plan** tab.

::: mac ios
On the Mac and the iPad, the **Plan** tab's icon carries a red badge with how many steps wait for you. Those that wait for Koe don't count.
:::

::: desktop
The **Plan** tab's icon carries an orange badge with how many steps wait for you. Those that wait for Koe don't count.
:::

::: ios android
On a phone, the project screen shows a card per open plan with its status and progress (orange when it needs attention). Tap it to open the plan, with what waits for you at the top.
:::

## Plan templates

A plan starts from a **template**: a skeleton of steps with its guide, which the agent copies and adapts to what you ask. KoeCode comes with four: `software-full` for delicate work, with requirements and a design written before building; `software-light` for everyday work; `research` for research; and `document` for writing a long document.

You can have your own:

- **What it looks like.** A template is a folder with its name, in lowercase letters, digits and hyphens. Inside, `template.json` says when to use it and holds the skeleton of steps, and `GUIDE.md` is its guide: when to use it, what to adapt and what not to remove. It can hold more text files, for the agents of its steps to read.
- **Where it goes.** In `.koecode/plan-templates/` of the project's root folder, and it travels with its repository. Or in the engine's templates folder, and it's there for all your projects. If several have the same name, the project's is used, and otherwise the engine's.
- **How it's written.** Ask a session of the project for it: it knows the exact form of the skeleton and where each folder is. Leave each block its contract and its review: without them the plan ends unreviewed. A badly written template isn't used, and the agent tells you why.

## Koe, the orchestrator

**Koe** is a special session that belongs to no project: it lives in the fox band at the foot of the session list, and each engine has its own. It sees the state of all your sessions and projects, creates and adjusts projects, reviews what each session has done, prepares plans with you, shares work by sending messages to sessions and keeps the global knowledge (see [Knowledge base](koe-guide:knowledge)). It has its own memory, kept across conversations.

Talk to it like a project lead: "how are my projects doing?", "ask the website session to review the forms and let me know when it's done". More on [Koe on its own](koe-guide:koe).
