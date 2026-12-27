# Document

Use it to write a long document: a guide, a report, a manual, a proposal. An outline is written and agreed first, the sections are written at the same time, each in its own file, and one step then makes them read as one. A short text that one agent writes in one sitting needs no template: one step and a review do.

The skeleton is one block: the outline and the contract, the sections in parallel, the step that makes them coherent, and the review.

## What to adapt

- The block's title and its `brief`: what the document is for, who reads it, what it must cover, its language and tone, and where its source material is. The agent that writes the outline works from that text.
- The sections: one per section of the document that can be written without reading the others, each with what it covers in the first paragraph of its brief. Add them when you already know them; when you do not, leave the two of the skeleton and change them once the outline is approved, while the plan is stopped at its checkpoint.
- The files: `document/` and each section's own (`document/section-a.md`), in its `paths` and in its brief. Sections that run at the same time write to files that do not overlap.
- A plan with several documents repeats the block, one after another, and gives each a folder of its own in place of `document/`, in every `paths` and every brief, the outline's and «Coherence» included: blocks left with the skeleton's files write over each other.
- `check_level`: `contract` on the review. Its work is text, so the review runs what the contract says each criterion is checked with and none of the project's own checks, also in a repository that has them. Put a check the text must pass (a documentation check) in a criterion, or remove `check_level` for the project's full check.

## What not to remove

- The outline, written before any section, and its checkpoint (`checkpoint`: true on its step): it is what lets the sections be written apart and still fit, and the plan's owner approves it with the contract.
- «Coherence». Sections written at the same time repeat each other, name the same thing in different ways and leave gaps, and nothing else in the plan reads the document whole before the review.
- `workspace` and `paths` on each section: steps that run in parallel each need a working copy of their own.
- The review, and the contract it judges against. A block whose changes no review covers leaves the plan unreviewed, also when what changed is text.
- `template`: `document` on every step: what the plan spent is told by template.

## Reviewing corrections

Verify each blocking finding and the whole correction diff, including changes outside the original scope. Unresolved findings still block. Test only changed packages, keeping contract-only reviews limited to affected criteria. Record style issues such as commit messages as notes unless a contract criterion requires that style. A failure to meet that criterion blocks acceptance. Record demonstrated failures predating the plan as non-blocking `preexisting` findings.
