When a plan runs, its agents build and test your project in worktrees of their own. KoeCode gives them two folders, and keeps an eye on the disk so that a plan never fills it.

## The two folders

- **The build folder**, `$KOECODE_BUILD_DIR`: one per worktree, inside the plan's folder. The next steps of that worktree use it too, so builds stay incremental, and it goes when the plan is integrated, archived or deleted.
- **The temporary folder**, `$TMPDIR`: one per agent, removed when the agent ends.
- A plan has a worktree for the plan and another for each step with one of its own, such as those that work at the same time as others. Steps that run one after another share a worktree and its build folder.
- KoeCode knows nothing of your build tools: it doesn't change their settings or their caches. Shared caches that don't depend on where the code is stay shared between plans, as they are on your machine.

## What your project should say

Some tools write a folder for each copy of the project, named after its path, outside the project: Xcode's DerivedData, for example. Each plan worktree would leave one of those behind, and they add up.

- In your project's instructions for agents (its `CLAUDE.md` or `AGENTS.md`), say that during a plan that output goes to `$KOECODE_BUILD_DIR`, with each tool's own option.
- Better still, build and test through the project's scripts, and have them use `$KOECODE_BUILD_DIR` when it is set. Then every agent builds the same way, in a plan or not.
- Without `$KOECODE_BUILD_DIR` the scripts keep working as they always did.

## The disk

- KoeCode always keeps 20 GB of the disk free.
- Before an agent starts, it reads the free space and how much that worktree's last build grew, and starts it only when that fits next to what the agents already running may still write.
- A build that was never measured starts alone on its disk, so a project's first builds go one after the other. From then on, KoeCode remembers what each build takes, also for the next plans.
- When there's no room while other agents run, the plan shows **Waiting for disk** and carries on by itself once there is: KoeCode looks again every minute and whenever an agent ends.
- When there's no room even with nothing else running, the plan shows **Paused for lack of disk**. Free some space and resume it.
