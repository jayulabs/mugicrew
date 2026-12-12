# ADR 0493: Learn is one TUI-only tutorial, its pages carry no AI disclosure line, and the first-signal tape stays

Status: Accepted
Date: 2026-12-10
Supersedes: ADR 0403 (the-site-gains-a-learn-section…) §4 (TUI and CLI tabs).
Amends: ADR 0403 §1 (the page list). ADR 0489 (tutorial-snapshots-are-real-tui-renders…) §6 (nothing carries over): the first-signal tape and stub-triage stay.

Chart mc-catqp.2 (TUI tutorial replaces the mugicrew docs' narrative guides),
settled with the human. Spec mc-catqp.3 builds the site. ADR 0403 described a
Learn section of five narrative guides with TUI and CLI tabs; that site is gone,
so this ADR records what replaces it.

## Decision

1. **The tutorial is TUI-only.** It shows no CLI tabs and points to the CLI
   verbs page for commands. Troubleshooting is the one page that adds a
   one-line "From a shell:" command after its TUI steps, because a stranded
   bead may leave the reader without a working TUI.
2. **The page list changes.** The five guides are replaced by the tutorial
   (sections 0–10), Going further (G1–G3) and Troubleshooting. Customization
   holds Config options only. GitLab and Jira form a Reference group named
   Third-party support, with their text unedited. The bead glossary and CLI
   verbs pages stay. The sidebar shape is ADR 0488 (learn-is-a-landing-page-with-two-doors…).
3. **The docs pages carry no AI content disclosure line.** The crew drafts the
   pages and the human approves them, which is the project's process, so the
   pages do not mark themselves. ADR 0422 (the-landing-page-is-the-human-s-own-copy…)
   is unchanged: `/` is the human's own copy and keeps its own line.
4. **Deviation from ADR 0489 §6.** The first-signal tape and stub-triage stay
   in the recording kit, because `/try` embeds the first-signal recording. Every
   other Learn-only tape (grilling, approval), the five old diagram components,
   SurfaceTabs and the stub-bin/claude stand-in are deleted as ADR 0489 says.

## Considered Options

- **Keeping TUI and CLI tabs in the tutorial.** Rejected: it doubles every
  step and hides the one path a newcomer walks; the verbs page already lists
  the commands.
- **Deleting the first-signal tape with the other Learn-only tapes.**
  Rejected: `/try` would lose its recording.
