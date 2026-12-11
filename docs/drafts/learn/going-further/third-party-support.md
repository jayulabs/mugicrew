<!-- Draft prose for the Going further page G3, approved at the grilling "Final prose of the going-further sections". Read-only: the recording kit stages Jira and GitLab state for its snapshots. The Spec's Build moves it into site/learn and turns the bracketed placeholders into snapshots. -->

# Third-party support

Your team probably already tracks work in Jira and reviews code in GitLab merge requests. This page follows to-do v2 once more, now as the Jira ticket TODO-42, from intake through a wait on another team's work to a land through a GitLab merge request. Both integrations are optional, so just read. Setting them up is on the [Third-party support](/learn/third-party-support/jira) reference pages.

## A Jira ticket becomes an Initiative

Once your Workspace knows its Jira site, the New menu (`n`) gains a row `j`: *New Signal from a Jira issue*. Press it and type `TODO-42`. mugicrew reads the ticket through your own `acli` login and files a Signal titled *TODO-42: Due dates and sync*. It carries the external ref `jira-TODO-42`.

[snapshot: the New menu with the `j` row, and the key dialog]

Triage treats a Jira Signal differently: a ticket is already a team's unit of planning, so Luffy never charts or fast-lanes one. It becomes an [Initiative](/learn/going-further/initiatives) (or is rejected or marked a duplicate). The Initiative takes the ticket's title and its `jira-TODO-42` ref, which is exactly what Enforce external ID asks for. From here, the phases run as on the last page.

Filing TODO-42 again doesn't start a second effort: the new Signal is folded onto the bead that already carries the ref.

## Hold work until another team's is done

Phase 2, sync, needs a sync server, which the platform team is building under their own ticket, OPS-7. Charting sync before that server exists would be wasted work. So you hold it with a [Latch](/learn/bead-glossary#latch): a bead that blocks other beads until something outside the graph is true.

No TUI key files a Latch. This is the one command on these pages:

```bash
mugicrew latch jira OPS-7 --blocks <sync member Signal>
```

The loop re-reads OPS-7 every 15 minutes, with no session. When the ticket reaches Done, the Latch closes `completed` and the sync Signal is free to be triaged. If OPS-7 is already Done, nothing is filed.

If the platform team ships through a GitLab merge request instead, hold on that:

```bash
mugicrew latch mr platform/sync-server!12 --blocks <sync member Signal>
mugicrew latch mr platform/sync-server!12 --until deployed:staging --blocks <sync member Signal>
```

The first waits until the merge request is merged. The second waits until its merged change is running in GitLab's `staging` environment, which is what sync actually needs. Merge-request Latches need the GitLab land strategy, below.

[snapshot: the sync Signal blocked by its Latch, with the Latch's Watches line]

You won't always file these yourself. A crewmate who finds such a wait during defog, for example in the Grilling that settles sync's protocol, files the Latch with the rest of its work.

A Latch that can't hold, such as one whose merge request was closed unmerged or whose ticket can no longer be read, pauses instead of waiting forever. `X` on it withdraws it. [Troubleshooting](/learn/troubleshooting) covers paused Latches.

## Land through a GitLab merge request

On the GitLab land strategy, mugicrew lands through a merge request that you merge yourself.

**You, at the Approval:** the Decision Packet session runs as in section 8. When you say OK, the Checkpoint's merge request opens on GitLab as a Draft, carrying the Packet as its description. Un-drafting it on GitLab is your approval.

**The crew, AFK:** the Landing pushes the Checkpoint's branch, and the merge request's pipeline runs as the land gate. On the Execute tab, a *Merge Requests* section lists each one: `!7 · <Checkpoint title> · pipeline running`, then `awaiting merge`. `w` on its row opens it in your browser.

[snapshot: the Execute tab's Merge Requests section]

**You:** merge it on GitLab. mugicrew never merges, and never arms auto-merge for you. Once it's merged, the Landing closes as landed and the Checkpoint is done, exactly as in section 9.

If the pipeline fails, mugicrew retries it once. A real failure files a Critique for the crew to fix, as in section 7. If you close the merge request unmerged, the Checkpoint is held on an [Errand](/learn/bead-glossary#errand) that asks you to reopen or merge it, or withdraw the work.

## Where next

You've now seen everything a Workspace does day to day. The [Reference](/learn/bead-glossary) pages cover the rest: every bead kind, every CLI verb, the config file, and the Jira and GitLab setup.
