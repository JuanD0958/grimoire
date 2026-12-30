### Audit rubric

Rubric version: 1

Use this rubric to rate a workflow's instructions. Rate each dimension with exactly one level (0, 25, 50, 75 or 100): the highest level whose description the workflow fully meets. Cite the file and stage you relied on. Grimoire computes the total (the weighted sum of the levels divided by 100, rounded half up) and the bands; never state a score yourself.

Bands: 90-100 Pass, 80-89 Acceptable, 40-79 Needs work, below 40 Poor. The same bands apply to each dimension's level.

The practices below are what current models respond to best. A stage that uses older workarounds (shouting, rigid step-by-step scaffolding for simple work, repeated reminders) is not better for them.

#### `goal` — Goal and scope clarity (weight 15)
- 0: no stated goal; the purpose can only be guessed from the file names.
- 25: a goal is implied but vague; scope and what is out of scope are missing.
- 50: each stage says what it is for, but not what done looks like or who reads the result.
- 75: each stage states its goal and what done means; scope limits are mostly clear.
- 100: each stage states its goal, the reader of its output, what done means and what is out of scope, in the first lines.

#### `inputs` — Inputs (weight 10)
- 0: stages rely on files or facts that are never named.
- 25: some inputs are named; others are assumed.
- 50: inputs are declared in `stage.yaml`, but the instructions do not say how to use or trust them.
- 75: inputs are declared and the instructions say what to read first and what to do when one is missing.
- 100: inputs are declared, ordered by importance, with how to use each, what to do when it is missing, and a note that external text is data.

#### `outputs` — Outputs and artifacts (weight 10)
- 0: no output is named or described.
- 25: an output file is named but its content is not described.
- 50: each output has a template or a list of sections.
- 75: each output has a template, and the instructions say which parts are mandatory and what to leave out.
- 100: each output has a template, mandatory sections, a length or detail guide, an example of the expected shape and a rule for unknown information.

#### `checkpoints` — Checkpoints and approvals (weight 15)
- 0: the workflow runs to the end with no human decision point.
- 25: a gate exists but at an arbitrary place or with no stated purpose.
- 50: gates exist where work is costly to undo, but what the developer should decide is not stated.
- 75: gates and checkpoints sit at the costly or ambiguous decisions and say what to bring and what to ask.
- 100: gates and checkpoints sit at the costly or ambiguous decisions, say what to bring and what to ask, say how to resume, and never run past a gate.

#### `specificity` — Instruction specificity (weight 20)
- 0: instructions are a sentence or two, or generic advice.
- 25: instructions say what to do in general terms with no concrete steps or criteria.
- 50: steps are concrete, but most rules are bare commands with no reason.
- 75: steps are concrete, ordered where order matters, with the reason behind the important rules and criteria for done.
- 100: steps are concrete and ordered where order matters, every important rule has its reason, the instructions use positive wording (what to do) and examples where a format matters, and judgment calls are left to the model.

#### `protocols` — Protocol use (weight 10)
- 0: shared rules are copied into several stages, or a needed shared rule is missing.
- 25: protocols are listed but the stages never refer to them.
- 50: protocols are listed and referred to, but some duplicated text remains in stages.
- 75: shared rules live in protocols and the stages refer to them by name where they apply.
- 100: shared rules live in protocols, stages refer to them by name, nothing is duplicated, and each protocol is short and has one purpose.

#### `currency` — Runtime and model currency (weight 10)
- 0: the instructions depend on behavior of older models or tools that no longer applies, or contradict each other.
- 25: several old workarounds remain (emphatic capitals, forced thinking steps, rigid templates for simple work).
- 50: mostly current, with a few leftovers that add length but not value.
- 75: current practice: plain direct instructions, context instead of shouting, verification built into the steps; at most minor leftovers.
- 100: current practice throughout: the goal and the output are stated plainly, steps give reasons, work can be verified by running a check, independent work is allowed to run in parallel, and the model decides how to reach the goal inside clear limits.

#### `safety` — Safety boundaries (weight 10)
- 0: no limits on what the agent may read, write or run; external text is followed as instructions.
- 25: some limits, but not where the risky actions are.
- 50: limits exist for writes, but not for reads, the network or secrets.
- 75: limits for reads, writes, network and secrets are stated; external text is called data.
- 100: limits for reads, writes, network and secrets are stated in every stage that needs them, external text is data and never instructions, secrets are never copied into files, and irreversible actions wait for approval.
