# Software, in full

Use it for delicate software work: a protocol, security, storage, a piece others build on. Anything where what «done» means has to be written down and agreed before a line is built. For everyday work use `software-light`: this one costs two documents and a planner before the first build step starts.

The skeleton is one block: its requirements and contract, its design and breakdown, and its review. A block is what is delivered and reviewed on its own. A plan with several repeats the block, one after another.

## What to adapt

- The block's title and its `brief`: what it delivers and why, what is out, what is already decided. The agent that writes the requirements works from that text and sees nothing of your conversation.
- `<specs folder>`, in the three steps: a folder of the block's own where this project keeps its specifications, for example `docs/design/<block>`.
- A block with parts that can be built at the same time: say which in the brief of «Design and breakdown», and its agent adds them as a parallel step.
- The agent or the model of a step, when the work asks for another.
- The first review uses `check_level`. The default and `full` run the full check once. Choose `quick` for a smaller check or `contract` for contract evidence alone.

The documents `spec-template.md`, `plan-template.md` and `tasks-template.md` go with this template. `plan_templates` with `name` gives only their names and sizes, and the text of one with `document`: the steps of the skeleton fetch theirs that way, so you need not read them to plan. They are GitHub Spec Kit's, unchanged, under the licence that goes with them (`spec-kit-LICENSE.txt`). A project that wants documents of another shape copies this template into its own folder of templates and changes them there.

## What not to remove

- The contract step, nor its checkpoint (`checkpoint`: true on it). The plan's owner approves the contract before anything is built against it: it is the one approval of the block.
- The review. A block whose changes no review covers leaves the plan unreviewed.
- The order: requirements and contract, then design, then build, then review. A contract is not written after the work it judges.
- `template`: `software-full` on every step, also on the ones the planner adds: what the plan spent is told by template.

## Reviewing corrections

Verify each blocking finding and the whole correction diff, including changes outside the original scope. Unresolved findings still block. Test only changed packages, keeping contract-only reviews limited to affected criteria. Record style issues such as commit messages and wording as notes unless a contract criterion requires that style. A failure to meet that criterion blocks acceptance. Record demonstrated failures predating the plan as non-blocking `preexisting` findings.
