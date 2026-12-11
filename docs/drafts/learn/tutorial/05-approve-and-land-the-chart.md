<!-- Draft prose for tutorial section 5, from the grilling "Final prose of the tutorial from Before you start through landing the Chart". The Spec's Build moves it into site/learn, points its /learn/tutorial/* links at the sections' real paths, and fills the bracketed placeholders. -->

# 5. Approve and land the Chart

The fog is cleared. In this section you read what the Chart decided, approve it, and watch its decisions reach `main`.

## The Chart is defogged

When the last defog bead closes, the Chart has no fog left, so Nami marks it **defogged**. That's the signal that the plan is ready for you to look over.

Nami then adds an **Approval** under the Chart. An Approval is the one gate nothing gets past without you: no change reaches `main` until you approve it. It's owned by Luffy, and it shows on the Defog tab under *Actionable*.

[snapshot: the Defog tab with the Chart's Approval under Actionable]

## Read the Chart Packet

**You:** move to the Approval row and press `enter`. Luffy opens a session.

**Luffy:** writes the **Chart Packet**, the case for approving the Chart, and walks you through it. It has six parts:

- **Background:** the Signal you filed and the Chart's Destination.
- **Summary:** what landing the Chart would add to `main`: the decision documents and research notes, each with the defog bead behind it.
- **Evidence:** the exact commit you'd be approving, and the beads that produced each decision.
- **Merge Danger:** any earlier decision on `main` that this Chart replaces or amends. None, in an empty repo.
- **Execution Notes:** anything that went off course while the fog was cleared, such as a Destination that was narrowed.
- **Approval History:** every earlier decision on this Approval. Empty, since this is the first.

[session stepper: Luffy presents the Chart Packet. 1 the Packet · 2 your question · 3 approved]

**You:** read it, and ask about anything that doesn't match what you decided. Once Luffy has written it, the Packet is kept on the Approval: `d` on the Approval row shows it in the TUI, with no session needed.

When you're satisfied, tell Luffy you approve. Luffy only takes an explicit yes: "looks fine" gets a follow-up question, not an approval. Luffy closes the Approval, and you type `/exit`.

:::note[Aside]
If you'd rather not approve yet, say what's missing. Luffy closes the Approval for rework, Nami adds defog beads for what you asked, and you work them as in section 4. When they're answered, a fresh Approval appears with an updated Packet.
:::

## Watch the Chart land

**The crew, AFK:** now the Chart **lands**. Up to now, everything the Chart decided has been saved on a branch of its own, `chart/todo-…`, kept off `main` so nothing half-decided reaches it. Landing moves that branch's work onto `main` as one commit.

[diagram: branches. main, with chart/todo-… cut from it, collecting the Grilling's and the Research's commits, then landing back on main as one commit]

Jinbe, who owns landing, does it through a **Landing**: a bead for one attempt to land. On the Defog tab, the Chart's row reads `landing`, then `landed`. The Chart then moves under *Finished in last 24h*, showing the commit it landed as.

**You:** press `6` for the History tab. The newest commit on `main` is the Chart's.

[snapshot: the History tab with the Chart's land commit on top]

No app code landed. What landed are the decisions, as documents in the repo: the storage decision from the Grilling, the Research's notes on Bubble Tea's list, and the layout you picked. Every crewmate that works on the app from here reads them from `main`. To see them yourself:

```bash
git log --stat -1
```

## Next

[The Spec and the Checkpoint](/learn/tutorial/the-spec-and-the-checkpoint): the crew turns the Chart into a plan it can build, and starts building.
