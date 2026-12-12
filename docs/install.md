# Install mugicrew

Three commands, then fix what doctor reports:

```bash
npm i -g @jayulabs/mugicrew     # or, in a JS repo: npm i -D @jayulabs/mugicrew
mugicrew init                   # bootstrap your bd store in this clone
mugicrew doctor                 # repeat: run mugicrew doctor fix, then each Manual step, until it passes
```

mugicrew bundles none of its prerequisites. `mugicrew init` never commits. It
prompts for an issue prefix (`--prefix <p>` skips the prompt), so use a distinct
prefix per human.

In a terminal, `mugicrew init` then asks `Enable mouse mode? [y/N]` once, and says
that Shift-drag (Option/Alt on some terminals) selects text while mouse mode is on.
It writes the answer to your machine-local `[tui] mouse` key and never asks again
once the key is set. `--mouse on|off` answers for a script; with no terminal and no
flag the key stays unset, which reads as off. `mugicrew init workspace` never
touches it.

## Release notice

An npm-installed mugicrew (not a from-source build) asks the npm registry at most
once every 24 hours whether a newer `@jayulabs/mugicrew` release exists, in the
background and silently on any failure. When one does, a human-facing command run
on a terminal ends with one stderr line naming it and `mugicrew upgrade`. It never
shows for `--version`, `--help`, piped output or crewmate sessions. The answer is
cached in `mugicrew/release.json` under your user cache dir.

Two opt-outs each turn off both the check and the notice: `[release] notice =
false` in `.mugicrew/config.toml` (the machine-local file wins over the checked-in
one), and `MUGICREW_RELEASE_NOTICE=0` (or `off`/`false`), which wins over config.

### Unattended Upgrade

The notice only tells, unless you opt a loop into upgrading itself: set
`[upgrade] unattended = true` in `~/.config/mugicrew/config.toml` or
`MUGICREW_UNATTENDED_UPGRADE=1`. It applies only to an `npm i -g` install, and
`MUGICREW_RELEASE_NOTICE=0` turns it off with the check. The gates, what the loop
log and TUI show, and recovery from a failed version or a tripped doctor are in
[upgrading](upgrading.md#unattended-upgrade).

## First human in a Workspace

`mugicrew init workspace` writes the settings the whole Workspace shares into
`.mugicrew/config.toml`. It runs once per Workspace, not once per human, and needs
no bd store. If `mugicrew init` printed the hint or `mugicrew doctor` warned that
the Workspace is not set up:

1. Pull `main` first: the first human's config may not have merged yet, or this
   clone is behind. If the hint is gone, you are done.
2. Otherwise one human cuts a linked worktree, since init refuses on `main`:
   `git worktree add ../<dir> -b <branch> main`.
3. In that worktree, run `mugicrew init workspace`. It asks for `land_strategy`,
   Require Initiatives, the Jira site and Contexts; each question has a flag
   (`--land-strategy`, `--require-initiatives`, `--external-ref`, `--jira-site`,
   `--context`). It never commits.
4. Land `.mugicrew/config.toml` by the steps init prints.
5. Re-run `mugicrew doctor`.

With no shared config the Workspace is valid and runs on defaults, so the hint
never blocks.

## Bead actor

Each Device claims beads as `<user>@<device>`. Set it once per Device in bd's user
config, `~/.config/bd/config.yaml`:

```yaml
actor: <user>@<device>
```

`<user>` is the same on every Device. `<device>` is a Device name you choose and
keep, not the raw hostname, so a hostname change or reinstall doesn't make your own
claims look foreign. `$BEADS_ACTOR` still overrides it for one shell. Confirm with
`mugicrew doctor`: the `bd actor` row shows the actor, and warns with the exact line
to add while the Device name is missing. mugicrew keeps working under the bare name
meanwhile.

A running loop and the processes it spawns (reconcile, integrate, crewmates) keep
the actor resolved when it started: each user verb exports it as `$BEADS_ACTOR`
for its children. Changing `actor:` takes effect on the next loop or TUI start, so
restart the loop after editing it.

Then run `mugicrew doctor fix`: it reassigns your in-progress claims made under the
bare name to the full actor, so your own live work doesn't read as claimed elsewhere.

## Core

Always checked. Each FAIL's To-fix item names the minimum version and this OS's install command.

- `bd` (pinned 1.3.4; doctor FAILs below 1.3.0 and WARNs on 1.4.0 or later); install with `npm install -g @beads/bd@1.3.4`, because brew can't pin
- `dolt` (pinned 2.5.0; doctor FAILs below 2.3.0 and WARNs on 2.6.0 or later)
- `tmux` 3.4 or later (3.5 or later for mouse-picking in the F1 menu)
- `claude` 2.1.78 or later
- `git` 2.40 or newer (`merge-tree --write-tree --merge-base`, used by Revert and the renumber-only check)

### dolt

Install the pinned 2.5.0 release (Linux amd64 shown; pick your platform's
tarball from the [release page](https://github.com/dolthub/dolt/releases/tag/v2.5.0)):

```bash
curl -fsSLO https://github.com/dolthub/dolt/releases/download/v2.5.0/dolt-linux-amd64.tar.gz
tar -xzf dolt-linux-amd64.tar.gz
sudo install dolt-linux-amd64/bin/dolt /usr/local/bin/dolt
```

## bd sql-server

`mugicrew doctor`'s **bd sql-server** row sits right after the git repo row, before
every row that calls bd. It names the dolt sql-server that holds the Workspace's
database (the **holder**) and compares it with bd's `.beads/dolt-server.pid` and
`.beads/dolt-server.port`. It reads files and `/proc` only, never bd, so a bd that is
failing can't hide the answer. The grading is ADR 0473
(mugicrew-doctor-s-bd-sql-server-row-grades-by-the-port…). It runs on Linux and WSL;
elsewhere the row skips.

On darwin the row detects through `lsof` when it is on PATH: the processes that have
the `LOCK` file open, their LISTEN ports and their cwd. Several processes give
"cannot tell", and without `lsof` the row skips with "cannot inspect processes". This
path has never run against a real Mac, so don't expect Linux parity: skipping is an
acceptable outcome. A darwin verdict is detection only: its To-fix item is always
Manual, never Safe.

The beads dir is `BEADS_DIR` if set, else `<root>/.beads`, following
`.beads/redirect`. A route that only bd can resolve, an embedded-mode store or an
unreadable `metadata.json` makes the row skip and say why.

The holder is the process holding the write flock on
`.beads/dolt/<dolt_database>/.dolt/noms/LOCK` (`/proc/locks`). Its ports are its
127.0.0.1 LISTEN sockets. The row never takes the holder's port from
`dolt-server-config.yaml` or `sql-server.info`, which can name a loser's or a dead
server's port.

| State | Row | Meaning |
|---|---|---|
| no process holds the lock | ok (stopped) | whatever stale files exist; bd starts a server on its next call |
| the pid file names the holder and the port file names one of its ports | ok | healthy |
| bd's dial port (the port file, else `.beads/dolt/config.yaml`'s `listener.port`) is one of the holder's ports, but the pid file is wrong | warn | bd works, but `bd dolt stop` would miss the holder |
| anything else | FAIL | bd's files point away from the holder |
| several lock owners, or an unreadable lock file or `metadata.json` | warn "cannot tell: …" | the row never guesses a holder |

A FAIL names the holder's pid and ports, what the two files say, and the shape:
files absent; **A** a dead pid; **B** a live pid that isn't a dolt sql-server; **C**
a live dolt sql-server that isn't the holder; **D** the holder's pid with a port it
doesn't listen on. Each bd command then starts a rival server that loses the lock and
fails after about 10.5 s, queued on `.beads/dolt-server.lock`.

While the row is FAIL, doctor doesn't pile those 10.5 s failures behind it: every
later row that calls bd skips with `bd sql-server mismatch` and never calls bd. These
are bead graph, bd store, off-machine backup, backup freshness, bd actor, Device stamp
backfill, sync, task beads, push landings and old-form specs. Rows that only run
`bd --version` or tool lookups, and sequences (which reads config files), run as
before. A warn skips nothing, since bd still works. The verdict lives for one
`doctorRows()` run, so `doctor fix`'s re-check grades afresh.

### Recovery

Doctor never kills the holder. One case is Safe, so `mugicrew doctor fix` applies it:
a holder that is **bd-spawned** (its cwd is `.beads/dolt` and its cmdline carries
`--config <this .beads>/dolt-server-config.yaml`) and listens on **exactly one**
127.0.0.1 port, on Linux. The fix runs `mugicrew bdserver repoint --pid <holder>
--port <port>`, which takes an exclusive flock on `.beads/dolt-server.lock` (bd's start
mutex) for at most a few seconds, re-probes under the lock, and writes
`dolt-server.pid` and `dolt-server.port` (temp file then rename, decimal, no newline)
only if the holder is still that pid, still bd-spawned and still on that one port. It
is idempotent. If the wait times out or the re-probe disagrees it writes nothing and
exits non-zero, and doctor fix prints the manual steps. darwin never gets a Safe fix.

Every other case is manual:

- A hand-run or systemd holder: stop it, or adopt it on purpose: `rm
  .beads/dolt-server.pid`, write the holder's port to `.beads/dolt-server.port`, then
  `bd dolt start`. bd's own adopt checks then run, and this route needs `lsof` on PATH.
- A holder on several ports: the same, with a port you choose; or `kill -TERM
  <holder>` and delete both files. Killing drops every session's connection and
  skips bd's working-set flush.

### When bd stalls

Every doctor row that calls bd (the bead graph, bd store, backup, sync and landing
rows, and the lists behind task beads, old-form specs, claims and Device stamps)
gives up after 15 s: it kills bd and reads `FAIL <row>: bd did not answer in 15s`,
with a To-fix item to see the bd sql-server row, fix what it names, and run doctor
again. Doctor then still finishes and exits 1. A bd that errors before 15 s (bd's own
failure takes about 10.5 s) shows its own message instead.

## GitLab

Only when the Workspace sets `land_strategy = "gitlab"`. Needs `glab` and https
credentials for git.

Run `mugicrew doctor` first. Only if its glab-user or credential-fill check
FAILs, run one interactive login and choose gitlab.com, **Web**, **HTTPS**, and
**Yes** to "Authenticate Git with your GitLab credentials?":

```bash
glab auth login
```

That writes git's credential helper, sets glab's user and stores a token. Doctor's
credential fill catches a missing glab user or login, and re-running the login
fixes it.

### Scripted setups

For a non-interactive machine, use three lines instead:

```bash
glab auth login --hostname gitlab.com --git-protocol https --stdin < <token-file>
glab config set user <gitlab-username> --host gitlab.com
```

The token's scope is `api` alone. A fine-grained token needs `read_environment`
and `read_repository_merge_base` as well to file or check a deploy-reach Latch
(`mugicrew latch mr --until deployed:<env>`); the classic `api` scope covers both.

mugicrew needs nothing beyond glab's login and user: it injects glab's helper into
every git call to the Forge (ADR 0300,
bead-graph-data-never-goes-to-a-project-remote…). A global
`credential.https://<host>.helper` entry is only for your own git over https
(clone, manual push):

```bash
git config --global credential.https://gitlab.com.helper '!glab auth git-credential'
```

Credentials cover one account per machine.

## Push

Only when the Workspace sets `land_strategy = "push"`: mugicrew lands by a plain
`git push` to the remote's main (ADR 0456,
mugicrew-push-is-a-third-land-strategy…). It needs no Forge, only a git remote
you can write to. mugicrew runs git with prompts disabled and injects no
credential helper, so the credential is yours to give git.

1. **Give git an unattended credential.** Either use an ssh remote with a key
   that needs no passphrase prompt (an agent or an unencrypted key), or an https
   remote with a credential helper that already holds the login
   (`git config --global credential.helper ...`). Which helper is your choice;
   mugicrew ships none under `push`.
2. **Check it with prompts disabled.** This is what doctor's push group runs
   (`git ls-remote <remote> refs/heads/main`):

   ```bash
   GIT_TERMINAL_PROMPT=0 GIT_ASKPASS= SSH_ASKPASS= git ls-remote origin refs/heads/main
   ```

   It prints a sha and exits 0 when git can reach the remote unattended. Any
   prompt, hang or `fatal:` is a credential git cannot give a loop. For ssh,
   add `GIT_SSH_COMMAND='ssh -o BatchMode=yes'` to prove it. This proves reach
   and read, not write permission: a remote that refuses the push (a hook, a
   protected branch) shows later as a Landing held on `Push refused: <remote>`.
3. **One by-hand push when main is ahead.** Under `push` local `main` is never
   ahead of the remote. On a Device whose `main` already is, `mugicrew loop`
   refuses to start and doctor's push group FAILs, naming the push. Run it
   yourself, once:

   ```bash
   git push origin main
   ```

   mugicrew never does this: it only pushes a commit it just composed. A
   `main` diverged from the remote's needs a human to reconcile it first.

Run `mugicrew doctor`: its push group lists a remote for the Workspace and each
declared repo, the credential probe per remote, and any Landing waiting on a
remote that gives no answer. See [landing](landing.md#the-push-strategy).

## Jira

Only when the Workspace sets `[jira] site`. Needs `acli`, then:

```bash
acli jira auth login
```

### acli

On Debian/Ubuntu, from Atlassian's apt repo (tested 1.3.39); macOS uses
`brew tap atlassian/homebrew-acli && brew install acli`:

```bash
sudo mkdir -p -m 755 /etc/apt/keyrings
curl -fsSL https://acli.atlassian.com/gpg/public-key.asc | sudo gpg --dearmor -o /etc/apt/keyrings/acli-archive-keyring.gpg
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/acli-archive-keyring.gpg] https://acli.atlassian.com/linux/deb stable main" | sudo tee /etc/apt/sources.list.d/acli.list
sudo apt update && sudo apt install acli
```

## Backup

Optional, but doctor warns until it is set up. Your Bead Graph lives in one
machine's Dolt sql-server; this keeps an off-machine copy.

### What it is

A push of the graph's `main` to a Dolt remote named `backup`, run hourly by
`mugicrew backup push` (ADR 0367, a-bead-graph-backs-up-off-machine-by-dolt-push…).
The push goes through a local backup relay, a copy of the graph's `main` that the verb
builds under the git common dir's `mugicrew/` (`backup-relay/`) and rebuilds when it is
missing, so the push authenticates outside the bd sql-server. Deleting the relay is safe.
It is not `bd backup`, not `bd sync`, and not a backup of git branches or refs.
The local `bd backup` is left alone and doctor ignores it.

### Destination kinds

- `file://` on an off-machine mount (verified). Doctor warns if the path is on the
  same filesystem as `.beads`.
- A credentialed Dolt remotesapi (verified).
- DoltHub and cloud storage should work but are untested.

### Credentials

A remotesapi needs `DOLT_REMOTE_PASSWORD` and `DOLT_REMOTE_USER`. `file://` needs
neither. Put them in `~/.config/mugicrew/backup.env`, mode 0600, outside every repo:

```bash
install -m 0600 /dev/null ~/.config/mugicrew/backup.env
cat > ~/.config/mugicrew/backup.env <<'ENV'
DOLT_REMOTE_USER=mugicrew_backup
DOLT_REMOTE_PASSWORD=<password>
ENV
```

`DOLT_REMOTE_USER` is mugicrew's convention: Dolt never reads it, and the push
passes it as `--user` only when it is set.

`mugicrew backup push` reads the file itself on every push; nothing executes it, so no
shell sourcing or devShell setup is involved. Accepted syntax: `KEY=VALUE`
lines, an optional `export ` prefix, `#` comments, blank lines, and matching single or
double quotes around a value. The file wins as a whole: when it exists, only its values
are used. A missing file falls back to the verb's own environment; an unreadable or
unparseable file fails the push. Keep it mode 0600 (doctor warns on anything wider).

### Seeding a remotesapi destination

A remotesapi push never creates its database. As the Dolt host's admin, run this in a
local SQL session on the Dolt host (a shell on the host, or `kubectl exec` into its
pod), not from the Device: the host's SQL listener is loopback-only (see below):

```sql
CREATE DATABASE <graph-db>;
CREATE USER 'mugicrew_backup'@'%' IDENTIFIED BY '<password>';
GRANT SUPER ON *.* TO 'mugicrew_backup'@'%';
```

Use one destination database per machine's graph, named after the graph's
database (here `<graph-db>`), adding `_<hostname>` only for a second machine
backing up the same graph. A `file://` destination needs no seed: the push creates the
directory (ADR 0368, a-backup-destination-is-seeded-by-hand…; ADR 0501,
a-backup-or-sync-remote-s-dolt-user-holds-super…).

`SUPER` on `*.*` is what Dolt's remotesapi checks on every push and forced push.
`SUPER` also passes the fetch and clone check (`CLONE_ADMIN` or `SUPER`), so
`CLONE_ADMIN` isn't granted. Dolt grants neither privilege per database, so this one
global grant covers the backup database and the sync database alike. No
`WITH GRANT OPTION`, no `ALL` and no per-database grant is needed.

**Warning:** `~/.config/mugicrew/backup.env` is admin-equivalent wherever its Dolt
server's SQL port is reachable with it: the user can `DROP DATABASE` (including this
backup, the graph's only off-machine copy), `CREATE USER`, `GRANT` and
`CREATE DATABASE`. With the setup in the next subsection, it can only push, fetch and
clone the graph's two remotes (backup and sync), and can still delete or rewind their
branches. Treat it as an admin credential either way.

Note: the grant was measured on Dolt 2.3.4, and Dolt's source authorization is
unchanged through 2.8.0. This is evidence, not a requirement.

### Isolating the remotes' Dolt server

The seeded user is admin-equivalent only where its SQL port is reachable. Isolation
rests on the network, not on grants. Three requirements:

1. The SQL listener is unreachable from every network `backup.env` travels on.
2. Only the remotesapi port is exposed to those networks.
3. The server hosts only this one graph's backup and sync databases, because a `SUPER`
   credential reaches every database on its server over remotesapi.

An example `config.yaml` for `dolt sql-server --config config.yaml`:

```yaml
listener:
  host: 127.0.0.1
  port: 3306
remotesapi:
  port: 50051
```

The same as flags: `dolt sql-server --host 127.0.0.1 --port 3306 --remotesapi-port 50051`.
Measured on Dolt 2.3.4, with Dolt's source unchanged through 2.8.0. Leave `metrics`
unset or on loopback.

What Dolt does and doesn't let you set:

- remotesapi binds every interface on its port and Dolt can't narrow it. Limiting
  which networks reach it takes a host firewall or network policy.
- The SQL listener can't be turned off, and a unix socket is only an extra listener.
  Bind it to loopback.
- The remotesapi port serves only chunk and table-file transfer: it runs no SQL.

Scope the host's SQL admin account to loopback too (for example `'root'@'localhost'`),
so a later mistake that exposes the SQL port doesn't also expose an admin login. The
push user stays `'<user>'@'%'`, because remotesapi authenticates per source address.

**Check, from the Device.** Load `backup.env` in a scratch subshell without printing
the password:

```bash
( set -a; . ~/.config/mugicrew/backup.env; set +a
  dolt --host <host> --no-tls -u "$DOLT_REMOTE_USER" sql -q 'select 1' )
```

The check passes only on an error ending `connect: connection refused`, or a connect
timeout where a firewall drops packets. Any other result fails it, including
`TLS requested but server does not support TLS` and any successful connect: the SQL
port is reachable. `--no-tls` is required because the `dolt` CLI requests TLS by
default and a default sql-server offers none; without it the check can't tell an
exposed server from a refused one. Add `--port` if SQL isn't on 3306. Then confirm the
remotes still work with `mugicrew backup push` and `mugicrew sync`.

A leaked credential can still delete or rewind the remotes' branches through
remotesapi. That is history protection, not covered here (`remotesapi.read_only` would
block it, but blocks every push too).

### Adding the remote

In the graph's database, once per clone:

```bash
dolt --host 127.0.0.1 --port "$(cat .beads/dolt-server.port)" --no-tls -u root -p '' \
  --use-db <db> sql -q "CALL DOLT_REMOTE('add','backup','<url>')"
```

`<url>` is `file:///mnt/offsite/<db>` or `http(s)://<host>:<port>/<db>` for a
remotesapi. Use the `dolt` client, not `bd sql`, which times out at about 10 s.

Then own the remotes, once per clone:

```bash
mugicrew remotes own
```

A graph pushes only from where a human owned its remotes, so without this the first
hourly backup push is refused. The verb shows the recorded and current location and
asks y/N.

### First push

Every destination needs one push before doctor's freshness check has a pushed mark to
count from. Run it by hand:

```bash
mugicrew backup push
```

A freshly created remotesapi database shares no ancestor with your graph, so that first
push needs `mugicrew backup push --force`. `--force` only seeds: it pushes only when the
destination has no `main`, or when its `main` is only the empty starting commit that
`CREATE DATABASE` leaves (one parentless commit with no tables). It refuses before any
push when `main` holds anything else. On a bounded Device, `--force` first clones the
sync database whole into the backup relay, using the same `backup.env` user that
`mugicrew sync` uses. Until the next idle Bounding re-cuts the relay, that takes about
twice the graph's full history on disk. The backup
remote is the Work log's tamper evidence (ADR 0478,
mugicrew-the-work-log-is-its-own-insert-only-table…), and no Dolt version can deny one
remotesapi user force pushes, so the refusal lives in the client. Seed as a human: the
loop and the schedulers below never force.

A bounded graph with no sync remote has no sync database to seed from, so name a source:
`mugicrew backup push --force --seed-from <url>`. The source is any full-history copy of
the graph, such as the old backup database you moved away from, as a remotesapi
`http(s)://` or `file://` URL. It is cloned whole as the `backup.env` user; a source that
needs other credentials is cloned by hand to a local path first (`file://` ignores
`backup.env`), and you seed from that. Two guards run before anything is pushed: the clone
must be whole, and its `main` must hold the live store's boundary commit. The flag is
refused without `--force`, with a sync remote, on a whole live store, when the relay
already holds chunks, and when the destination already holds data. The disk cost is the
same temporary doubling until the next idle Bounding re-cuts the relay. The loop never
passes `--seed-from`.

### Rotation

1. Change the password at the destination.
2. Replace `~/.config/mugicrew/backup.env` in one `mv` of a new 0600 file.
3. Run `mugicrew backup push`.

A push landing between steps 1 and 2 fails once; the next succeeds. No restart is needed.

### Recurrence

The loop pushes hourly while it runs in any state but off, and does nothing when
there is no `backup` remote. With no loop running, call the same verb from the OS
scheduler. The lock makes the triggers safe together.

```ini
# ~/.config/systemd/user/mugicrew-backup.service
[Service]
Type=oneshot
WorkingDirectory=<your clone>
ExecStart=<absolute path to mugicrew> backup push
Environment=PATH=<dirs holding mugicrew, bd and dolt>:/usr/bin:/bin

# ~/.config/systemd/user/mugicrew-backup.timer
[Timer]
OnCalendar=hourly
Persistent=true
[Install]
WantedBy=timers.target
```

A systemd user unit or cron job runs with a minimal PATH, so use an absolute
`ExecStart` path and set `PATH` so `mugicrew`, `bd` (which resolves the graph) and
`dolt` (which does the push) all resolve.

Enable with `systemctl --user enable --now mugicrew-backup.timer`. Or a cron line (put a `PATH=…` line above it in the crontab):
`0 * * * * cd <your clone> && mugicrew backup push`
Neither recipe passes `--force`, and neither sources the file: the verb reads it
(ADR 0370, an-off-machine-backup-recurs-hourly…). `dolt` must still be on the unit's `PATH`.

### Where failures show

- The event log: every push attempt writes `backup.pushed` or `backup.failed`
  with Dolt's error.
- The TUI status bar marks a failed latest attempt until the next success.
- `mugicrew backup push` exits non-zero, so a journal or cron mail sees it.
- Doctor's backup freshness row warns when the oldest unpushed commit is over 24 h
  old, which also catches broken credentials.

### Troubleshooting

Resolve by hand; doctor does not probe the destination.

- Seeding SQL or `dolt sql` from the Device failing with `connect: connection refused`:
  this is the isolation working. Run it on the Dolt host.
- `database not found`: the destination database does not exist. Seed it (above)
  and check the URL's database name.
- `has not been granted CLONE_ADMIN access`: the Dolt user has no remotesapi grant at
  all, so every operation, push included, hits this first. Fix: as the Dolt host's
  admin, `GRANT SUPER ON *.*` to the user.
- `has not been granted SuperUser access`: the user can read (it holds only
  `CLONE_ADMIN`, for example) but can't push. Fix: `GRANT SUPER ON *.*`.
- `Illegal GRANT/REVOKE command`: someone tried a `SUPER` or `CLONE_ADMIN` grant
  scoped to `<db>.*`. Dolt allows these privileges only globally (`CLONE_ADMIN`'s
  form adds `dynamic privileges may only operate at a global scope`). Fix:
  `GRANT SUPER ON *.*`.
- `no common ancestor`: the destination database is empty or holds only the empty
  starting commit. Do the one-time first push with `mugicrew backup push --force`.
- `--force seeds only a backup remote with no main or with only the empty starting
  commit`: the destination's `main` holds more, so `--force` refuses and pushes
  nothing. It never overwrites a backup.
- `The backup remote <url> holds only Dolt's empty starting commit <hash>.` (a bounded
  Device's relay seed): the destination was made by `CREATE DATABASE` and nothing has
  seeded it. Run `mugicrew backup push --force` to seed it from the sync database. With
  no sync remote the message says so instead (`This graph has no sync remote…`): seed
  it with `--force --seed-from <url>` (see First push).
- Non-fast-forward rejection: the backup has diverged (for example, a second
  machine pushed to it). Inspect it first (`dolt clone` it, or read
  `dolt_log`). `--force` will not overwrite it: switch the graph to a fresh
  destination database (a new URL; the old backup stays as evidence).
- Reclaiming disk: the backup relay can be deleted at any time; the next push rebuilds it. On a bounded Device (a shallow live store) the rebuild first seeds the store from a `dolt clone` of the backup remote cut at the live depth (every commit main holds on the live server, with the oldest commit's file written), since Dolt refuses a push from a shallow store into an empty one; when the backup remote holds no data yet, or only the empty starting commit, only `mugicrew backup push --force` can rebuild it, from the sync database, or with `--seed-from <url>` for a graph with no sync remote (see First push).

### Restore drill

Proves the copy comes back and opens beads (ADR 0369, the-restore-drill-clones-the-pushed-backup…;
ADR 0384, a-restored-graph-runs-bd-migrate-schema…).
Run it once right after the first push, then periodically. It is untracked.

1. In your real shell, with `BEADS_DIR` still pointing at your real graph,
   push so the copy is current and record the source count:

   ```bash
   mugicrew backup push
   bd count   # the source count; note it
   ```

2. Make a scratch dir and point bd at it before any scratch write. The devShell
   exports the real `BEADS_DIR`, so check the guard. Do this in a second shell
   (or after step 1 in the same one), never before step 1:

   ```bash
   scratch=$(mktemp -d) && cd "$scratch" && export BEADS_DIR=$scratch/.beads
   bd config get issue_prefix   # must not print your real graph's prefix; stop if it does
   ```

   Steps 3–5's scratch-shell commands run from `$scratch`; don't `cd` back into
   the repo before step 3's `bd init`. bd ignores a `BEADS_DIR` whose directory
   doesn't exist yet (step 3's `bd init` creates it) and resolves `.beads` upward
   from the cwd. So a guard that prints the real prefix means the shell is still
   inside the repo, or `BEADS_DIR` still points at the real graph. `cd` into
   `$scratch`, re-run the guard, and do not continue to step 3 until it passes.

3. Load the credential in the scratch shell (the devShell no longer exports it), then
   clone the copy into the scratch graph and copy its project id into
   `metadata.json` (else bd refuses with a project identity mismatch). Use
   `--user "$DOLT_REMOTE_USER"` for a remotesapi:

   ```bash
   set -a; . ~/.config/mugicrew/backup.env; set +a
   bd init --server -p drill --non-interactive   # creates $BEADS_DIR and its server
   bd dolt stop
   dolt clone --depth <N> [--user "$DOLT_REMOTE_USER"] <backup url> $scratch/clone   # N: see "Bounded from the start" below
   rm -rf $BEADS_DIR/dolt/<db> && mv $scratch/clone $BEADS_DIR/dolt/<db>   # <db> = dolt_database in $BEADS_DIR/metadata.json
   # (if the clone must keep another name, set dolt_database in metadata.json to match)
   # copy metadata._project_id (select value from metadata where `key`='_project_id',
   # via `dolt sql` in the clone) into $BEADS_DIR/metadata.json's project_id field
   bd dolt start
   bd migrate schema   # recreates the dolt_ignore'd tables a push never carries; prints "Schema already at v66"
   ```

   Run no other bd command between `bd dolt start` and `bd migrate schema`. A push
   never carries the `dolt_ignore`'d tables, and bd's read-only opens (`count`,
   `show`, `ready`, `list`) skip migrations, so a read would fail with `table not
   found`. A writable open replays the ignored migration lane because its cursor
   table `ignored_schema_migrations` is itself ignored, so absent on a clone;
   `bd migrate schema` is the explicit writable open. Don't drop it as redundant
   when it prints "Schema already at v66". Same for a file:// and a remotesapi
   backup.

   The restored graph holds no location record, so it refuses every push until a human
   runs `mugicrew remotes own` on it. That is intended: the drill never owns it.

4. Compare the source count from step 1 with `bd count` in the scratch shell
   (the restored count). Then pick one bead id from `bd list` and check that
   `bd show <id>`, `bd ready` and `bd list` all exit 0 with no `table not found`.
   No write is checked.
5. Tear down: `bd dolt stop` in the scratch shell, then `cd` out of `$scratch`
   and `rm -rf $scratch`.

**Bounded from the start.** The backup remote keeps every commit, so a plain
`dolt clone` of it pulls the whole history. Clone with `--depth` instead, so the
copy holds only the History window (ADR 0482, mugicrew-a-device-s-copies-keep-a-30-day-history-window…,
§6). The remote may not be walkable over SQL to ask it for a depth, so guess:
the window in days times 1,000 commits a day (30 days: `--depth 30000`). Walk the
clone, and if its oldest commit is newer than the window's start, re-clone at
double the depth:

```bash
dolt sql -q "select count(*), min(date) from dolt_log('main')"   # run inside the clone
```

Stop when `min(date)` is older than now minus the window, or the count is below the
depth (the clone holds the whole history). Then carry on with the drill's other steps:
the project id copied, `bd migrate schema` before the first read, the counts compared. The
next due `mugicrew history bound` trims a generous first depth to the window. The
clone carries the Graph id row (the committed `mugicrew_graph` row). A backup pushed
before that row existed restores to a copy with no row, and mugicrew holds
`ErrGraphRootUnread` on it (lands and MR checks wait; `mugicrew doctor` names the fix)
until it is synced from a copy that has the row, or re-cut from a full copy.

The `events` table and the other tables bd lists in `dolt_ignore` come back
empty from step 3's `bd migrate schema`; their contents (the events audit trail,
wisps, leases) do not. The optional local `bd backup` is still the only thing
that keeps them: `bd backup restore --force <dir>`.

## Sync

Optional. One Bead Graph shared by the clones on two Devices (a laptop and a
desktop, say), kept current by `mugicrew sync` through a Dolt remote named `sync`.
It is its own database on the backup's Dolt host, never the backup's database, and
that host is the dedicated, SQL-isolated server described in Backup,
[Isolating the remotes' Dolt server](#isolating-the-remotes-dolt-server)
(ADR 0445, mugicrew-sync-runs-its-own-commit-pull-and-push…). A graph with no `sync`
remote pays nothing: no sync runs, and doctor shows no Sync row.

Both Devices may run the loop; see Two Devices running the loop below.

The Bead actor on every Device must carry `@<device>` (for example `alice@laptop`).
`mugicrew sync` refuses without it, and the Device stamp uses that name.

### Two Devices running the loop

On a graph with a sync remote every claim is **refereed** by the remote (ADR 0486):
one sync cycle pulls, takes bd's claim and pushes, and counts only when the push
wins. The other Device's claim of the same bead then loses, and its row is put back
(ADR 0484). The remote failing closed is the rule: a claim that cannot reach the
remote takes nothing. The loop skips and retries on its next tick.

- A claiming launch (TUI enter, `b`, the triage verb, `mugicrew checkup`) refuses
  under a sync hold, or when the remote is unreachable, with one line saying why.
  Reattach and resume take no claim and stay allowed. A launch that finds
  `sync.lock` held waits up to 60 s, then refuses.
- A close or unclaim made through mugicrew syncs right after it, so the other
  Device sees the bead free within seconds.
- A claim another Device holds reads one of three ways, with the age of its
  Liveness record (ADR 0485): *live on <device>*, *no session on <device>*, or
  *liveness unknown* (the record is stale, absent or older than the claim).
- Doctor's Devices row warns when another Device's record is stale while it holds
  claims.

A claim on a bead with no branch (Signal, Initiative, Latch, Errand, Discussion,
Checkup) that another Device holds can be freed only while that Device is awake and
syncing and its fresh record reads *no session* (ADR 0492). Each release is
refereed like a claim, and a claim that reads *live* or *liveness unknown* is
never touched.

- **Release** (Signal, Initiative): press `x` on the Graph row ("release from
  <device>") or run `mugicrew recover <id>`. Both show the reading and its age, any
  `chart/<id>` branch left on the holder Device (delete it there) and the published
  beads that will lose their Initiative, then ask y/N. The Drafts are deleted and the
  pauses lifted after the release wins. It is never refused over a half-done bead.
- **Automatic Latch release**: the loop on the other Device releases a Latch whose
  holder's record has read *no session* for 15 minutes, with a loop-log line and a
  `claim.released` event. The row shows how long until it happens.
- **Handover** (Errand, Discussion, Checkup): Enter on the idle row ("idle on
  <device> — enter to take over") or `mugicrew checkup <id>` asks y/N, then takes the
  claim before resuming. Nothing is dropped.
- A CLI triage holds a session lock while it runs, so it reads *live* and is never
  released from under you.
- `bd unclaim <id> --force` is left for a Device gone for good (liveness unknown).
  mugicrew never does it for you.

### Credentials

The sync uses the backup's `~/.config/mugicrew/backup.env` and the same Dolt user
(see Backup, Credentials), read fresh on every sync. The sql-server holds no password
(ADR 0471, a-sync-dials-its-remote-through-a-sync-relay…): the sync dials the remote
from a **sync relay**, a bare store and a CLI clone of it under the git common dir's
`mugicrew/sync-relay/`, built and rebuilt by the verb as the backup relay is.

Keep one credential for both remotes: `SUPER` is global, so a second user on the same
dedicated server reaches the same two databases and buys no isolation.

### Seeding the sync remote

Once per graph.

1. The Dolt host's admin creates the database, in a local SQL session on the Dolt
   host as in Backup's seeding. A push never does (`database not found`):

   ```sql
   CREATE DATABASE <sync-db>;
   ```

   The backup user's `SUPER` on `*.*` already covers `<sync-db>`, so no further grant
   is needed; the sync uses that same user (see Credentials, above). A Dolt grant
   error from `mugicrew sync` is fixed as in Backup, Troubleshooting.

2. On the first Device, add the remote. Use the `dolt` client, not `bd sql`:

   ```bash
   dolt --host 127.0.0.1 --port "$(cat .beads/dolt-server.port)" --no-tls -u root -p '' \
     --use-db <db> sql -q "CALL DOLT_REMOTE('add','sync','<url>')"
   ```

3. Own the remotes: run `mugicrew remotes own` and answer y. **Required before the
   forced push and the `mugicrew sync` after it**, or that sync is refused. The hand-run
   `dolt push --force` inside the relay clone goes around mugicrew and checks nothing,
   so this ordering is its only guard.

4. Stamp the open containers. **Required before the push.** The remote now exists, so
   doctor's Device stamp backfill row is live. The forced push below skips the sync's
   stamp gate and the `mugicrew sync` after it pushes nothing, so no later sync catches
   an unstamped container: the second Device would clone it and could dispatch into it.
   Run `mugicrew doctor`, then `mugicrew doctor fix`, until the `Device stamp backfill`
   row is OK.

5. Make one forced first push, by hand. A plain push is refused with `no common
   ancestor`, and only a human forces. The server holds no password, so the push runs
   from the sync relay's clone, as `mugicrew backup push --force` does (ADR 0455,
   a-backup-push-reads-backup-env-itself…, §7). The relay does not exist until the
   verb has run once, and that first `mugicrew sync` fails (transient) against the
   empty remote:

   ```bash
   mugicrew sync                       # builds the sync relay; fails against the empty remote
   dolt --host 127.0.0.1 --port "$(cat .beads/dolt-server.port)" --no-tls -u root -p '' \
     --use-db <db> sql -q "CALL DOLT_PUSH('sync_relay','main')"
   cd "$(git rev-parse --git-common-dir)/mugicrew/sync-relay/clone"
   dolt pull origin main
   (set -a; . ~/.config/mugicrew/backup.env; set +a
    dolt push --force --user "$DOLT_REMOTE_USER" sync main)
   ```

   Then run `mugicrew sync` on this Device. It pulls nothing and pushes nothing new.

Doctor's backup rows ignore the `sync` remote: a graph with a sync remote and no
`backup` remote still warns that it has no off-machine backup.

### Cloning the graph onto a second Device

On the second Device, whose Bead actor is set (`@<device>`). Its shell must hold the
credential before its server starts, because `DOLT_CLONE` is the one call that needs
the password in the server's environment:

```bash
set -a; . ~/.config/mugicrew/backup.env; set +a
```

1. `mugicrew init --prefix <the graph's prefix>`: an empty server-mode store.

2. **Fragile: this destroys a graph.** Check `bd count` prints `0`, and stop if it
   does not. Then drop the empty database on the Device's own server, where `<db>` is
   `dolt_database` in `.beads/metadata.json`:

   ```sql
   DROP DATABASE <db>;
   ```

3. Clone the sync database over it, on the same server. The remote is named `sync`
   from the start:

   ```sql
   CALL DOLT_CLONE('--remote','sync','--user','<user>','--depth','<N>','<url>','<db>');
   ```

   `<N>` bounds the new Device to the History window from the start (ADR 0482 §6):
   guess the window in days times 1,000 commits a day (30 days: `30000`). Count the
   clone's history with `select count(*), min(date) from dolt_log('main')` on the new
   database. If `min(date)` is newer than the window's start and the count equals
   `<N>`, drop the database and re-run the clone at double `<N>`; repeat until the
   oldest commit is older than the window or the count falls below `<N>`. The next due
   `mugicrew history bound` trims a generous first depth. The sync database
   holds the Graph id row, so the clone carries it; a sync database seeded before that
   row existed leaves the Device holding `ErrGraphRootUnread` until a Device with the
   row syncs to it.

   Then restart the server from a shell that does not hold the password (`bd dolt
   stop`, then `bd dolt start`), so the credential does not stay in its environment.

4. **Fragile: a hand edit of a JSON file.** Copy the graph's project id into
   `project_id` in `.beads/metadata.json`. Read it with
   `select value from metadata where key = '_project_id'`. Until then bd refuses
   every command with a project identity mismatch.

5. Run `bd migrate schema` before any other bd command. It works only when this
   Device's bd has the same latest migration as the cloned database: check that the
   two Devices run the same bd first (see Upgrading bd across Devices), or bd
   refuses with a schema version mismatch.

6. Own the remotes, once per clone: run `mugicrew remotes own` and answer y. The clone
   carries no location record, so `mugicrew sync` refuses until you do.

After that `bd show`, `bd ready`, `bd list`, a claim and `mugicrew sync` all work, and
both Devices share the Graph id. The `dolt_ignore`'d tables (events, leases, wisps)
come back empty, and nothing in mugicrew reads them. `bd doctor` may print a Repo
Fingerprint notice. bd calls it cosmetic on a synced clone: leave it, and do not run
`bd migrate --update-repo-id`.

### Devices and containers

Every container (Chart, Checkpoint) carries a `device:<name>` label, the Device
stamp, written by the Device that cuts its first branch. Another Device refuses to
launch or dispatch work that needs that branch, with the reason `branch on Device
<name>`, and refuses the verbs that file a child under it. An Initiative is never
stamped. `mugicrew doctor fix` stamps open containers cut before the stamp existed,
and `mugicrew sync` withholds its push until none is left unstamped.

### Moving a container to another Device

There is no verb. To hand a container to Device B:

1. On Device A, push its branches (`chart/<id>`, `checkpoint/<id>`, and any effort
   branches in flight) through git to the Workspace's remote, with no session live
   on them.
2. On Device B, fetch and check them out as local branches of the same names.
3. Relabel the container by hand, then sync:

   ```bash
   bd label remove <container> device:<A>
   bd label add <container> device:<B>
   mugicrew sync
   ```

Do not move a container while Device A still has an effort in flight on it.

### Upgrading bd across Devices

Exactly one Device migrates. A Device between steps sits in a skew hold, halted clean
(ADR 0468, a-version-skew-across-a-sync-is-classified…).

1. On the Device that runs the loop: upgrade bd, run `bd migrate schema --force`,
   then `mugicrew sync`.
2. On every other Device: upgrade bd, then `mugicrew sync`. **Never `--force`.**

Run the same Dolt version on every Device. Dolt refuses to read a root written at a
higher feature version, so a mismatch halts clean; mugicrew does nothing more for it.

### Working under a sync hold

A pull that conflicts (or meets a bd version skew) puts this Device under a sync
hold: dispatch stops, and nothing else. Efforts in flight finish and integrate, HITL
launches are allowed, and by-hand writes are not blocked. The hold lifts at the next
sync whose pull comes back without a conflict or skew. The TUI bar, `mugicrew
doctor` (the Sync row) and a refused run-now say why. `mugicrew sync` exits 0 for
synced, 1 for a transient or repair failure (or no sync remote), 2 for a conflict
hold and 3 for a skew hold. Each attempt writes one event, `sync.done` or
`sync.failed` with class `conflict`, `skew`, `repair` or `transient`.

- **Edited on both Devices.** `mugicrew sync --conflicts` lists each bead with base,
  ours and theirs per field (`updated_at` and `row_lock` hidden). Resolve in one
  transaction that running sessions never see:

  ```bash
  mugicrew sync --ours <ids> --theirs <ids>     # every conflicted bead on exactly one side
  mugicrew sync --all-ours                      # or --all-theirs
  ```

  The losing side's values stay readable through `bd history <bead>`.
- **Id minted on both Devices.** `--conflicts` lists it as a collision with both
  titles; a collided container appears once, by its top id, with a count of beads
  under it. `--ours`/`--theirs` refuses while one is listed. Rename this Device's
  child and its subtree, then sync: `mugicrew sync --rename <id>`. It refuses an id
  not minted twice and a bead with a live session. Re-run it after an interruption.
- **Rows of a table no bead keys** (bd's `config`, from `bd remember` or
  `bd config set`). The bar and Doctor say "rows of config edited on two Devices",
  never a bead count. `--ours`/`--theirs` refuses: no bead names those rows. Resolve
  them with the by-hand sequence below, using the table's own key in place of the
  bead column and `T` as that table, then run `mugicrew sync`.
- **Skew.** Follow the one-migrator order above.

**Warning.** A by-hand `bd` write during a hold can add a bead to the conflict, and
the verb then asks for a pick on it too. A hand `bd create --parent <id>` under
another Device's container is not guarded by the stamp: do not mint ids there.

#### By-hand fallback

Use the verbs first. Keep this as a fallback if one cannot run. Both sequences run
on one connection through the `dolt` client (as in Seeding), with the sync relay's
fetch already done so `remotes/sync_relay/remote` holds the other Device's `main`.

Resolve, per bead-keyed table `T` (`issues` by `id`, and `dependencies`, `labels`,
`comments` by `issue_id`, `child_counters` by `parent_id`):

```sql
CALL DOLT_COMMIT('-A','--skip-empty','-m','sync: commit before pull');
CALL DOLT_FETCH('sync_relay');
SET autocommit = 0;
CALL DOLT_MERGE('remotes/sync_relay/remote');
-- take theirs for a bead:
SET foreign_key_checks = 0;
REPLACE INTO T (<cols>) SELECT <their_cols> FROM dolt_conflicts_T c
  WHERE <bead> IN ('<id>') AND c.their_diff_type <> 'removed';
SET foreign_key_checks = 1;
DELETE x FROM T x JOIN dolt_conflicts_T c ON <x.pk = c.our_pk>
  WHERE <bead> IN ('<id>') AND c.their_diff_type = 'removed';
-- ours or theirs, clear the conflict rows (keeping ours is only this):
DELETE FROM dolt_conflicts_T WHERE <bead> IN ('<id>');
CALL DOLT_COMMIT('-A','-m','sync: resolve conflicts');
SET autocommit = 1;
```

`<bead>` is `coalesce(c.our_K, c.their_K, c.base_K)` for the table's bead column `K`.
Keep foreign-key checks off for the `REPLACE`: with them on it cascade-deletes the
bead's labels and dependencies. `DOLT_COMMIT` refuses while a conflict row is left.
Then re-add the foreign keys the merge dropped on the tables `dolt_ignore` lists
(delete orphans first, then `ALTER TABLE … ADD CONSTRAINT … FOREIGN KEY … ON DELETE
CASCADE ON UPDATE CASCADE`), run `bd recompute-blocked`, and `mugicrew sync`.

Rename a collided child `<p>.<n>` to the next id free on both sides (one past the
highest direct child of `<p>` on both `main` and `remotes/sync_relay/remote`):

1. `bd rename <old> <new>`, one bead at a time, deepest descendants first and the
   collided bead last. It renames one bead: a container's children keep `<old>.N`.
2. Repair what `bd rename` misses, per renamed bead:

   ```sql
   UPDATE labels SET label = CONCAT(LEFT(label, CHAR_LENGTH(label) - LENGTH('<old>')), '<new>')
     WHERE RIGHT(label, LENGTH('<old>')) = '<old>' AND label NOT REGEXP '[A-Za-z0-9.-]<old>$';
   UPDATE comments SET text = REGEXP_REPLACE(text, '<old>([^A-Za-z0-9]|$)', '<new>$1');
   UPDATE issues SET close_reason = REGEXP_REPLACE(close_reason, '<old>([^A-Za-z0-9]|$)', '<new>$1');
   UPDATE issues SET description = REGEXP_REPLACE(description, '<old>([^A-Za-z0-9]|$)', '<new>$1')
     WHERE id = '<new>';   -- likewise notes, design, acceptance_criteria
   UPDATE events SET issue_id = '<new>' WHERE issue_id = '<old>';
   ```

   Write the dots of `<old>` as `[.]` inside the patterns.
3. Rename the local branches that carry the old id (`effort/<old>`, `chart/<old>`,
   `checkpoint/<old>`) with `git branch -m`.
4. Set each affected parent's `child_counters` row to the other Device's value
   before syncing, then run `mugicrew sync`.

### Schema fork recovery

If `--conflicts` shows a schema-kind conflict (a `schema_migrations` or
`dolt_schema_conflicts` row, or a schema merge error), the two Devices' schemas
differ and `--ours`/`--theirs` refuses: there is no whole row to pick. It arises only
when two Devices migrated. Recover the Device whose schema is wrong:

1. Recover its unpushed beads by hand: `bd list`, `bd show` and copy what you need.
   Anything it cannot push is lost on re-clone.
2. Re-clone it from the sync remote by the clone steps above, on a fresh store.
