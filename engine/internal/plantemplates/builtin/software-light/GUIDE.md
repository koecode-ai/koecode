# Software, light

Use it for everyday software work: a feature, a fix, a refactor. One agent builds it, or a few, and what «done» means fits in a short contract. There is no specification and no design document. When the work is delicate (a protocol, security, a piece others build on) use `software-full`.

The skeleton is one block of three steps: a short analysis that writes the contract, the build, and the review. A plan with several things to deliver repeats the block, one after another.

## What to adapt

- The block's title and its `brief`: what it delivers and why, and what is out. The agent that writes the contract works from that text.
- The first paragraph of the brief of «Build»: what to build, written for an agent that sees only its own brief, the contract and the handoffs before it.
- Work that is clearly several pieces: put one build step per piece in place of «Build», in the order they are done, each with its own brief. Leave one contract before them and one review after them.
- The first review uses `check_level`. The default and `full` run the full check once. Choose `quick` for a smaller check or `contract` for contract evidence alone.
- A contract you can already write: give the block its `contract` written and remove the contract step. The review judges against it the same.

## What not to remove

- The review, and a contract for it to judge against, written or from the contract step. A block whose changes no review covers leaves the plan unreviewed.
- The checkpoint of the contract step (`checkpoint`: true on it): the plan's owner approves the contract before anything is built against it.
- `template`: `software-light` on every step, also on the ones a build step adds when it splits: what the plan spent is told by template.

## Reviewing corrections

Verify each blocking finding and the whole correction diff, including changes outside the original scope. Unresolved findings still block. Test only changed packages, keeping contract-only reviews limited to affected criteria. Record style issues such as commit messages and wording as notes unless a contract criterion requires that style. A failure to meet that criterion blocks acceptance. Record demonstrated failures predating the plan as non-blocking `preexisting` findings.
