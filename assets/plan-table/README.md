# Plan table

The one rule of the Plan tab's table of steps, common to the Apple apps, the desktop and Android: what each step of a
plan is and how its row reads. `cases.json` is its table of cases. It is data, not code. Each app writes the rule once
in its own language, and its tests read this table where it is, never a copy, so the apps cannot drift apart on what a
plan shows. The data comes from the engine (`PlanStep`, in
[../../protocol/schema/koewire](../../protocol/schema/koewire/README.md)).

Nothing here is read from a step's title, and no step of the list is left out.

## The table

```json
{"version": 1,
 "plans": {"shop": {"status": "needs_attention", "steps": [PlanStep, …]}, …},
 "rows": [{"name": "…", "plan": "shop", "steps": 16, "blocks": 3, "waiting": 1, "working": 1, "rows": [Row, …]}],
 "folding": [{"name": "…", "plan": "shop", "do": [Operation, …], "visible": [1, 5, 6], "all_unfolded": false}],
 "times": [{"name": "…", "status": "running", "steps": [PlanStep, …], "number": 1, "now": 1800000000000,
            "says": "took", "duration": "24 min", "took": "24 min"}],
 "waits": [{"name": "…", "status": "needs_attention", "owner": "koe", "waits": "koe"}],
 "agents": [{"name": "…", "steps": [PlanStep, …], "number": 1, "agent": "codex", "launched": 1, "model": "gpt-5.1-codex",
             "planned_model": true}],
 "models": [{"model": "claude-opus-5-5", "name": "Opus 5.5"}]}
```

- `PlanStep`s are KoeWire's, as `Plan.steps` and `plan.upsert` list them. Other places name a step by its `number`.
- `status` is the plan's (`Plan.status`) and `owner` its owner's kind (`PlanRunInfo.owner`); absent, the engine does not
  tell it. A case of `rows` that has either puts it in place of the plan's own.
- Times are milliseconds since 1970 (UTC). `now` is the device's.
- What a case leaves out is what the rule must not give: a row without `waits` waits for nobody.

## Rows

The steps in order, each right before the steps it holds. A step whose holder is not in the list is at the top.

| `class` | What it is |
| --- | --- |
| `split` | A step whose own agent split it: some step inside it has its id in `added_by`. It does not fold, and its pieces go under it, one level in. |
| `parallel` | Any other step that holds steps, with the mode `parallel`: a label that does not fold, with its steps under it. |
| `block` | Any other step that holds steps. It folds. |
| `piece` | A step right inside a split one that holds none. |
| `step` | Any other. |

`type` names it: `block` or `parallel` for those classes, and for the rest, the first that holds:

| `type` | When |
| --- | --- |
| `contract`, `review` | Its `kind`. |
| `planner` | A `work` step with `planner`. |
| `fix` | A `work` step with `review_id`: it corrects what that review found. |
| `build` | A `work` step right inside a step with `has_contract`, or beside a `contract` step (`has_contract` is true only once the contract is written). |
| `work` | Any other `work` step: a step of the plan itself, a piece, a branch of a parallel step… |

A kind, or a block's mode, that the app does not know is its own `type`, as the engine names it.

`state` is where it is:

| `state` | When |
| --- | --- |
| `done`, `skipped`, `ready`, `pending` | Its `status`. |
| `working` | `running`, and it holds no steps: an agent works on it. Nothing else has an activity indicator. |
| `underway` | `running`, and it holds steps. |
| `paused` | `running`, in a paused plan. |
| `stopped` | `stopped`; or `running` in a plan that is not launched (`running`, `paused` and `needs_attention` are), where nothing runs. |

Any other `status` is its own `state`.

- `depth`: how many steps hold it.
- `done` and `total`, in a block and a parallel step: the steps inside, however deep, that hold none, and how many of
  them are done or skipped. In a split step: its pieces, those right inside it.
- `waits`: for a step with a `stop`, whom it waits for (below). A block without one waits for the `person` when a step
  inside does; nobody reads «Koe» in a block for a step inside it.

Of the whole plan: `steps` and `blocks`, what the heading counts («Steps · 16 in 3 blocks»): the steps that hold none,
and the blocks that are in no other block. `waiting`: the stops that wait for the person. `working`: the rows in that
state.

## Folding

Every block starts folded. `do` is what happens, in order, and `visible` the rows then shown.

| `op` | What it does |
| --- | --- |
| `reveal` | The detail opens `number`: the blocks it is in unfold. Opening a block does not unfold it. |
| `toggle` | Folds or unfolds `number`, also when it holds the open step. Nothing happens to what does not fold. |
| `unfold_all`, `fold_all` | Every block. |
| `change` | The plan changes to `plan`. What was unfolded stays so, and a new block comes folded. |

`all_unfolded`: whether every block is unfolded, when the button offers to fold them all.

## Times

`says` is what the row says and `duration` how long, from the engine's times alone:

| `says` | When |
| --- | --- |
| `took` | `done`: from `started_at` to `finished_at`. |
| `going` | `working` or `underway`, since `started_at`. Also a step that is stopped only because it holds one that is, unless the plan is paused. |
| `waiting` | It has a `stop` in a launched plan, since `stop.at`. |

Any other step says none. `took` is what its detail says it took: to `finished_at` or, in a stopped step, to `stop.at`.
A case without `steps` is the plan: `going` since it started, pauses included, and `took` once it has `finished_at`.

A duration is whole minutes, rounded down, the same in every language of the apps: `24 min`, `1 h 05 min`, `1 h 00 min`,
`1 d 2 h`, and `<1 min` for less than one. A clock that is ahead gives a time to come, which is `<1 min` too.

## Waits

Whom a stop waits for: `koe` in a plan of Koe's, the `person` in any other, also when the engine does not tell the owner
or tells one the app does not know. In a plan that is not launched it waits for nobody.

## Agents and models

`agent` is the one launched (`metrics.agent`), else the one the engine says it will launch (`launch.agent`); `launched`,
how many were (`metrics.agents`); and `model`, the last the agents said (`usage.models`), else the one the engine asks for
(`launch.model`), by its name. A block and a parallel step have none.

`planned_agent` and `planned_model` are true when no agent has told it yet: it is what the step is to run on, and the apps
show it in gray, unlike what it ran on, and call it «Planned». The engine gives `launch` before a step starts and keeps it
after, so nobody works out here whom a step falls to. With `planned_model` and no `model`, nobody chose one and the engine
does not know the agent's own: the apps say «Default».

An engine that does not send `launch` says nothing of a step that has not started; of one that has, what the step asks for
(`agent`, `model`) takes its place.

The `models` pairs with different values and names supply the test catalogue for Claude Code. Each app looks up
the reported or requested value in the agent's catalogue by `value`. Without a match the original value stays visible. The tests also move the `opus` alias to a newer model to check that the
completed step still shows the recorded one.

## Who reads it

The table has 13 cases in `rows`, 13 in `folding`, 30 in `times`, 9 in `waits`, 15 in `agents` and 10 in `models`. Each
app's test reads it here, pins those numbers, and runs its own rule on every case:

- **Apple**: `apple/macOSTests/PlanTableCasesTests.swift`, on `PlanStepTree` (`apple/Shared/Plans/Plan+Steps.swift`) and
  `PlanStepFolding`, `PlanElapsed`, `PlanStepAgent` and `PlanModelName` (`apple/Shared/Plans/Plan+StepRows.swift`). The Mac,
  the iPad and the iPhone use them.
- **Desktop** (Linux and Windows): `desktop/packages/organization/test/planTableCases.test.ts`, on `PlanSteps.ts` and
  `PlanStepRows.ts` (`desktop/packages/organization/src/plans/`).
- **Android**: `android/app/src/test/kotlin/ai/koecode/android/feature/plan/PlanTableCasesTest.kt`, on the rule of
  `android/app/src/main/kotlin/ai/koecode/android/feature/plan/`.

Adding or changing a case is a change every reader takes in the same commit, with the numbers here. Each app's quick
check runs its test when the table changes.
