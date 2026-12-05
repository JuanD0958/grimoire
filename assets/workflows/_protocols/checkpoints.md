### Checkpoints (human in the loop)

This stage has explicit **checkpoints**. At each one, stop and hand control back to the developer. Never run past a checkpoint on your own.

At a checkpoint:
1. Save your progress to this stage's output file first (mark unfinished sections `TODO`).
2. Post a short message in this format, then **end your turn** and wait for the reply:

   ```
   ⏸ Checkpoint: <name>
   Found: <3–6 bullets, with path:line or source for each>
   Assumptions: <what you're treating as true and why>
   Questions: <numbered; each answerable in a line>
   Next: <what you'll do after the reply>
   ```
3. Use the developer's answers: update the output file and record decisions under "Decisions" with the date.

Also stop at an unplanned checkpoint when:
- the product intent is ambiguous and the options lead to different behavior,
- you'd have to guess a fact you can't verify from the code (use the evidence protocol for data you can't reach),
- the scope looks wrong (much bigger or different than the ticket says).

Don't ask questions you can answer yourself by reading the code, tests, git history or the task folder.

**Stay in this stage.** When the stage's work is done, give its final summary, name the next step for the developer (for example "next: `/grimoire:plan`, or `f` in Grimoire"), and stop. Never start the next stage yourself, even if the developer's answer sounds like "continue": continue *this* stage. Moving between stages is always the developer's decision.
