# ADR 0432: A Latch's Watches: line takes an optional condition field, and a deploy-reach Latch carries its environment id

Status: Accepted
Date: 2026-11-25

Extends: ADR 0222 (mugicrew-a-jira-latch-is-one-per-key…) §1 and §3, which set
the `Watches:` line and the one-per-item external ref.

Chart mc-plef8 (Latch watch model), settled by its grilling mc-plef8.3. The
Survey fixed the verb `mugicrew latch mr <ref> --until merged|deployed:<env>`
and "at most one open Latch per (MR, condition)"; the research in
docs/research/gitlab-environment-deploy-reach-of-an-mr-landed-commit.md fixed
the reads (resolve the environment name to an id once at filing, then read
`environments/:id` each check). Neither said how the bead carries the condition
or the id. Today `brook.Watches` refuses any first line that is not exactly
`Watches: <jira|mr> <item>`, and Latches written that way already sit in other
Workspaces' graphs.

## Decision

1. **Optional fourth field.** The first body line is
   `Watches: <system> <item> [<condition>]`, split on whitespace. No condition
   means the system's original fact: Jira Done, MR merged. Every existing line,
   and every new merged or Jira Latch, is byte-identical to today's.
2. **One condition, one spelling.** The only condition is `deployed:<env>` on
   an `mr` line, `<env>` non-empty. Any other fourth field (an explicit
   `merged`, an empty `deployed:`, a condition on a `jira` line, a fifth field)
   is a check error, `latch watches unknown condition "<field>"`, counting
   toward the failing pause as an unknown system does. The writer never writes
   `merged`.
3. **No whitespace in the environment name.** GitLab allows spaces in an
   environment name; the verb refuses such a name at filing, so every field
   stays one token.
4. **Environment id on line 2.** A deploy-reach Latch's body is:

   ```
   Watches: mr <host>/<path>!<iid> deployed:<env>
   Environment: <id>
   <MR web URL>

   <MR title>
   ```

   `<id>` is the positive integer the name resolved to at filing. On a
   deploy-reach Latch, a second line that is missing or malformed is a check
   error naming withdraw and re-file as the fix; Brook never re-resolves the
   name or rewrites the body.
5. **External ref.** A merged Latch keeps `gitlab-mr-latch-<host>/<path>!<iid>`.
   A deploy-reach Latch appends the condition:
   `gitlab-mr-latch-<host>/<path>!<iid>@deployed:<env>`. Dedup stays an exact
   match on the ref, so one MR may hold an open merged Latch and one open
   deploy-reach Latch per environment. Triage's `latch <bead> mr <url>` reprint
   splits on `@` and adds `--until deployed:<env>`.
6. **No format-version marker.**

## Considered Options

- Always writing the condition (`… merged`): two spellings of one watch, for no
  reader's benefit.
- A new system word (`mr-deployed <canon> <env>`): departs from the one `mr`
  verb, and the loop's poll-interval pick reads the system word.
- A second `Until:` line for the condition: the pause note and the parser
  would each read two lines to name one watch.
- Reading the condition as the rest of the line, or percent-encoding the name,
  to admit spaces: more parsing for names real deploy targets don't use. Rest
  of line can still be added later without breaking a line written under §3.
- The id inside the condition (`deployed:prod#1178942`): the id is a lookup
  cache, not what the Latch watches, and it would leak into the pause note and
  the ref.
- Re-resolving the name every check: one more GitLab read per check, and a
  deleted-then-recreated environment would be followed silently instead of
  pausing unmet.
- Accepting an explicit `merged`, or ignoring an unknown fourth field: the
  second would read a deploy-reach Latch as merged and release work early.
- Rewriting merged refs to `@merged`, or a separate `gitlab-mr-deployed-latch-`
  prefix: the first stops existing open merged Latches deduping against new
  ones; the second gives triage's reprint two prefixes to tell apart.

## Consequences

A mugicrew built before this change refuses a four-field line and pauses that
Latch failing after three checks. It never releases the blocked work early, so
a mixed-version Workspace is safe but noisy. `@` is safe as the ref separator
because it can occur in neither a GitLab project path nor an environment name;
`:` and `!` likewise never occur in an environment name.
