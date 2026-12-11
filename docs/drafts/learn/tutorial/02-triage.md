<!-- Draft prose for tutorial section 2, from the grilling "Final prose of the tutorial from Before you start through landing the Chart". The Spec's Build moves it into site/learn, points its /learn/tutorial/* links at the sections' real paths, and fills the bracketed placeholders. -->

# 2. Triage

Your Signal is waiting on the Ideate tab. In this section you **triage** it: you and Luffy decide what it becomes.

## Start the triage session

**You:** on the Ideate tab (`1`), move to your Signal with `j` and `k`. The key bar at the bottom reads `enter triage`. Press `enter`.

The TUI makes way for a Claude session with Luffy, who owns triage. This is your first **HITL** session (*human in the loop*): a crewmate works the bead together with you, and nothing moves until you answer. The bar at the bottom of the session shows what it is working on, and on the right `F1 help · F6 back to TUI · /exit to finish`. `F6` takes you back to the TUI without ending the session; `enter` on the Signal brings you back.

## Talk it through with Luffy

**Luffy:** reads your Signal, asks a few questions about it, then proposes one of four outcomes:

- **Accept:** the Signal becomes a **Chart**, a plan in progress, because there are things to work out before anyone writes code.
- **Fast lane:** the request is already clear enough to build, so Luffy writes the plan straight away and the Chart is skipped.
- **Reject:** it isn't worth doing. The Signal closes with the reason.
- **Duplicate:** something already filed asks for the same thing, and the two are joined.

Your Signal names three things you haven't decided, so Luffy should propose **Accept**. Luffy's questions in your run won't be word for word the same as ours. Answer them in your own words. If Luffy asks about scope, keep it small: adding, ticking off and deleting to-dos, and keeping them between runs, nothing else.

On Accept, Luffy also writes the Chart's **Destination**: one or two sentences saying what the finished plan will cover. Read it. If it's wider or narrower than you want, say so and Luffy rewrites it.

[session stepper: Luffy's triage of the to-do Signal. 1 Luffy's question · 2 your answer · 3 Accept, with the Destination]

**You:** agree to the outcome. Luffy files the Chart, closes your Signal, and the bar at the bottom changes to `✓ todo-… closed — /exit to finish`. Type `/exit`. You're back in the TUI, and the status line says `✓ Luffy finished`.

If Luffy proposes Fast lane instead, say you want it charted: the rest of the tutorial needs the Chart.

## Where the Signal went

The Signal has left the Ideate tab, because closed Signals aren't listed there. It isn't gone. It closed in **succession** to the Chart: when a piece of work moves to its next stage, the old bead closes and stays linked to the new one, so you can always trace a change back to the request that started it.

Press `4` for the Graph tab to see both: the closed Signal and, born from it, the open Chart.

[snapshot: the Graph tab with the closed Signal and its Chart]

:::note[Aside]
The other three outcomes end here or skip ahead. A **rejected** Signal closes with Luffy's reason and nothing follows it. A **duplicate** closes into the one it repeats, so both requests are kept in one line of work. A **fast-laned** Signal skips sections 3 to 5: Luffy writes its Spec on the spot, and it picks up again in [section 6](/learn/tutorial/the-spec-and-the-checkpoint), with review applied in full.
:::

## Next

[Survey the fog](/learn/tutorial/survey-the-fog): you and Nami map what the Chart still has to work out.
