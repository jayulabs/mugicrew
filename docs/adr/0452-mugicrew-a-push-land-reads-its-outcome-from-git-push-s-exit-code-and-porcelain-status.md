# ADR 0452: A push land reads its outcome from git push's exit code and porcelain status, under the land lock with a 30 s deadline

Status: Accepted
Date: 2026-11-29

The push land strategy (settled on the Chart "Mainline's source of truth is the
git remote: a land reaches the remote's main and a Device brings main current
before a branch cut") lands by `git push --porcelain <remote>
<sha>:refs/heads/main` with prompts disabled. A throwaway measured 63 such pushes
against scratch remotes (a bare path, smart HTTP, ssh, Forgejo 11) on git 2.55;
it is kept on `refs/mugicrew/prototypes/mc-wuaek.4`. This ADR records what the
code may rely on and the three choices made on that evidence.

## 1. Five outcomes, read from the exit code and the ref status line on stdout

| Outcome | Signal | What the Landing does |
| --- | --- | --- |
| landed | exit 0, flag ` ` or `=` | fast-forward local main |
| moved base | exit 1, flag `!`, and the remote's main is no longer the base | retry as a moved base |
| refused by the remote | exit 1, flag `!`, and the remote's main is still the base | closes `obsolete: push refused` and holds the container (ADR 0456 §3, push-is-a-third-land-strategy…); it does not stay open |
| no answer | exit 128, no status line | stays open |
| unknown | the push was killed or passed its deadline | stays open; resolved by the next fetch |

- Moved base against refused is decided by fetching after any exit 1 and
  comparing the remote's main with the base the squash was composed on, not by
  the reason text. The retry fetches anyway. The texts seen were `[rejected]
  (fetch first | non-fast-forward)` and, when the remote moved mid-push,
  `[remote rejected] (incorrect old value provided)`; they are for the event
  and the human.
- Refused covers a hook, a protected branch and, on Forgejo, a valid user
  without write permission. All three print `[remote rejected] (pre-receive hook
  declined)`.
- No answer is one outcome. An unreachable remote, a missing or wrong
  credential, a 403 and a wrong URL all exit 128 and differ only in stderr,
  whose wording comes from curl, ssh or the forge (Forgejo answers 403 both for
  a token without scope and for a repository that does not exist). The code
  does not split it; it carries stderr to the human.
- stderr is never parsed. The porcelain status line stayed English under a
  German locale while stderr was translated.

## 2. A plain push, no lease

A plain push is a compare-and-swap on the tip the remote advertised: a remote
that moved mid-push refused the update on every transport, never losing one.
It does not pin our base, so a remote main rewound to an ancestor of the base
accepts the push. `--force-with-lease=main:<base>` would refuse that. We keep
the plain push: the fetch before composing already refuses a rewound remote
(local main ahead), a rewind of main is a by-hand force push, and no land
carries a force flag.

## 3. The push runs inside the land lock, killed at 30 s

Fetch plus push took 0.03 s to 0.39 s on loopback, under 1 % of the lock's 60 s
timeout (ADR 0069, mugicrew-one-land-lock-for-every-move-of-main). But git has
no default deadline: a remote that accepted the connection and went silent held
the push until it was killed. So the push is killed 30 s after it starts, half
the lock timeout, and fetch, compose, push and fast-forward stay one critical
section as a local land is. Pushing outside the lock was rejected: it spares
other lock users the network wait but splits the land in two.

## 4. An unknown outcome is resolved by fetching, never by pushing again blind

A killed push left the remote's main at the old tip or at our commit, never
between, and the remote passed fsck each time. A push killed after the pack
arrived still landed, on all three transports, with nothing changed locally. So
a Landing whose last push has no known outcome fetches first; if the remote's
main carries its container's trailer it fast-forwards local main and closes
landed without a second push.

## Consequences

- Not measured: the real LAN remote. It has no unattended credential yet; one
  round trip to it took 30 to 40 ms.
- What a Landing in refused or no answer shows, logs and whether it holds its
  container is left to the ADR that defines the push land strategy.
