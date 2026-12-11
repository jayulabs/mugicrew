<!-- Draft prose for the Going further page G2, approved at the grilling "Final prose of the going-further sections". Read-only: the recording kit stages a hypothetical to-do v2 for its snapshots. The Spec's Build moves it into site/learn and turns the bracketed placeholders into snapshots. -->

# Initiatives

Some work is too big for one Checkpoint. This page shows what mugicrew does with it, through a to-do v2 that grows out of the Signal Robin filed for you. There's nothing to follow along with here: the snapshots come from a staged Workspace, so just read.

## When a Signal is bigger than one Checkpoint

Suppose you triage the due-dates Signal and tell Luffy you also want your to-dos to sync between two machines. That's two pieces of work, each with its own fog, and more than one Checkpoint could hold.

So Luffy proposes an outcome the tutorial didn't need: **Initiative**. An [Initiative](/learn/bead-glossary#initiative) groups several Signal → Chart → Spec → Checkpoint chains under one goal. Its body has three parts:

- **Done when**: one finish line you could check, for the whole effort. Here: *a to-do given a due date on one machine shows up, sorted by date, on the other.*
- **Phases**: one rough line per expected phase. Here: due dates first, then sync.
- **Notes**: pointers to landed docs that later phases should read. Empty to begin with.

**You:** say yes. The Signal becomes the Initiative, and Luffy files a new Signal for phase 1 only, as a member of it. Phase 2 stays a rough line. It gets cut only once phase 1 has landed, because by then you know things you don't know now.

[snapshot: the triage session proposing the to-do v2 Initiative]

## Watch the phases go

A member Signal goes down the same spine you walked in the tutorial: triage, Chart, Spec, Checkpoint, land. Each member Checkpoint lands on its own; the Initiative has no branch and never lands.

On the Ideate tab (`1`), member Signals are grouped under their Initiative's header. The Initiatives tab (`5`) lists every Initiative, open and closed; `enter` on one opens a focus view showing just its members across Ideate, Defog and Execute.

[snapshot: the Initiatives tab with to-do v2 open]

When phase 1's Checkpoint lands and no member is left open, the Initiative is **drained**. Its header on Ideate then reads *all members closed · enter: Luffy cuts the next phase, or closes it*.

**You:** press `enter`. Luffy reads what phase 1 landed against Done when. The finish line doesn't hold yet (nothing syncs), so Luffy proposes phase 2, sync, and files its member Signal on your yes, adding a note pointing at phase 1's storage docs, which sync will need. Once phase 2 lands and drains, the same `enter` shows Done when holds, and on your explicit *done* the Initiative closes for good.

[snapshot: the drained to-do v2 header on Ideate]

## Move chains in and out

A chain can join an Initiative after it started. Say you'd already filed *Sort to-dos by due date* as a Signal of its own. Put the cursor on it and press `a`, then pick to-do v2: the status line says `adopted … into …`. The chain's closed beads stay where they were; only its open head moves. `A` on a member releases it.

Two ways out, both with `X`:

- `X` on a member chain **withdraws** it: its open head closes, and the Initiative goes on.
- `X` on the Initiative **cancels** it. A dialog lists the member chains, each marked to close; `r` releases one instead of closing it. A cancel needs a reason. Landed work stays landed.

Neither works while a member is mid-flight.

## For teams: making every piece of work an Initiative

A team may want all its work grouped this way. Two settings in the checked-in `.mugicrew/config.toml` do that:

- **Require Initiatives**: every spine bead below intake must belong to an Initiative. Triage enforces it, and work already outside one is left alone.
- **Enforce external ID**: every new Initiative carries a unique external ref, the id of the issue it mirrors in your team's tracker. The New Initiative form (`n` then `i`) then asks for one.

The Settings tab (`*`) shows both. [Config options](/learn/customization/configuration) has the file's details.

## Where next

An external ID usually means the work already lives in a tracker such as Jira. [Third-party support](/learn/going-further/third-party-support) picks up to-do v2 from a Jira ticket and lands it through GitLab.
