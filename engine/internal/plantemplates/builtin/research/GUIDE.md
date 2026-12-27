# Research

Use it when the result of the work is knowledge, not code: comparing options, studying a system or a market, answering a question with evidence. Its parts are researched at the same time, each in its own folder, and one step then makes a single answer of them.

The skeleton is one block: the questions and the contract, the parts in parallel, the step that makes them coherent, and the review.

## What to adapt

- The block's title and its `brief`: the question, why it is asked, what is already known and what the answer is for. The agent that writes the contract works from that text.
- The parts: as many as the research has independent questions, each with its question in the first paragraph of its brief. A part that needs what another finds is not independent: put it after the parallel step, not in it.
- The folders: `research/` and each part's own (`research/part-a`), in its `paths` and in its brief. Parts that run at the same time write to folders that do not overlap.
- Research with a single part: remove the parallel step and «Coherence», and put one step in their place.
- A plan with several researches repeats the block, one after another, and gives each a folder of its own in place of `research/`, in every `paths` and every brief, «Coherence» included: blocks left with the skeleton's folders write over each other.
- `check_level`: `contract` on the review. Its work is text, so the review runs what the contract says each criterion is checked with and none of the project's own checks, also in a repository that has them. Put a check the text must pass (a documentation check) in a criterion, or remove `check_level` for the project's full check.

## What not to remove

- «Coherence», while there is more than one part. Parts written at the same time contradict each other and leave gaps between them, and nothing else in the plan reads them together before the review.
- `workspace` and `paths` on each part: steps that run in parallel each need a working copy of their own.
- The checkpoint of the contract step (`checkpoint`: true on it): the plan's owner approves the contract before any part is researched against it.
- The review, and the contract it judges against. A block whose changes no review covers leaves the plan unreviewed, also when what changed is text.
- `template`: `research` on every step: what the plan spent is told by template.

## Reviewing corrections

Verify each blocking finding and the whole correction diff, including changes outside the original scope. Unresolved findings still block. Test only changed packages, keeping contract-only reviews limited to affected criteria. Record style issues such as commit messages as notes unless a contract criterion requires that style. A failure to meet that criterion blocks acceptance. Record demonstrated failures predating the plan as non-blocking `preexisting` findings.
