#!/usr/bin/env bash
# Builds the to-do fixture the tutorial's snapshots are shot from: the empty repo of
# section 0 grown one stage at a time. Usage: todo-seed.sh <dir> <stage>
# A stage is the Workspace's bead graph and branches at one point of the tutorial; each
# seed_<stage> builds on the one before. Bead ids are random on every run, so the stages
# are reached by keys and position, never by id. <dir> must be short (the TUI's tmux
# socket lives at <dir>/.git/mugicrew/tmux.sock and unix sockets are capped at 103 bytes).
# Fake agents (a process named claude, a tmux pane waiting on the human) are started in
# the background; their pids go to <dir>/.kit-pids for todo-snap.mjs to kill.
set -euo pipefail
D=${1:?usage: todo-seed.sh <dir> <stage>}
STAGE=${2:?usage: todo-seed.sh <dir> <stage>}
STAGES=(empty signal charted surveyed researching grilling-turn grilling-closed approval landed
        spec-cut in-build review-due in-review fixing round-2 awaiting-approval approved landing cp-landed
        due-dates initiative drained jira-latch gitlab-mr)
HERE=$(cd "$(dirname "$0")" && pwd)
case " ${STAGES[*]} " in *" $STAGE "*) ;; *) echo "unknown stage $STAGE; stages: ${STAGES[*]}" >&2; exit 1 ;; esac
[ -e "$D" ] && { echo "refusing: $D exists"; exit 1; }
mkdir -p "$D"; cd "$D"; D=$PWD
export BEADS_DIR=$D/.beads # never the real Bead Graph
G=(git -c user.name=demo -c user.email=demo@example.invalid)
c() { bd create --silent --no-inherit-labels "$@"; }
dep() { bd dep add "$1" "$2" >/dev/null; }
# A spine link (Chart from its Signal, Spec from its Chart, Checkpoint from its Spec): what the Graph tab nests and a drawer reads as "spec".
chain() { bd dep add "$1" "$2" -t caused-by >/dev/null; }
shut() { bd close "$1" --reason "$2" -q; }
# A process the liveness probe reads as a running agent for <bead>: claude with the id as an argv token.
# Each fake runs in its own process group (setsid), so killing the group takes its sleep with it.
fake_agent() { setsid bash -c 'exec -a claude bash -c "sleep 86400; :" kit "$0"' "$1" >/dev/null 2>&1 & echo $! >> "$D/.kit-pids"; }

# A process holding the loop's lock with an "on" body, which is all the TUI reads of a running loop.
fake_loop() {
  setsid bash -c 'exec 9>>"$0"; flock -n 9 || exit 1; printf "{\"state\":\"on\",\"pid\":%d}" $$ > "$0"; exec sleep 86400' "$D/.beads/mugicrew-loop.lock" >/dev/null 2>&1 &
  echo $! >> "$D/.kit-pids"
}

# The land trailer block every land commit carries, so History reads it as a land.
git_trailer() { printf '%s: %s\nGraph: todo' "$1" "$2"; }
# Stops the fake agent started last: its whole process group.
stop_agent() { local p; p=$(grep -v '^tmux:' "$D/.kit-pids" | tail -1); kill -- "-$p" 2>/dev/null || true; }
# Commits <file> (content on stdin) to the Checkpoint's branch, then returns to main.
on_cp() {
  local f=$1 msg=$2
  git switch -q "checkpoint/$CP"
  mkdir -p "$(dirname "$f")"; cat > "$f"
  git add "$f"; "${G[@]}" commit -q -m "$msg"
  git switch -q main
}

SIGNAL_TITLE="A terminal to-do list that keeps my to-dos between runs"
SIGNAL_DESC="I want a small terminal app, written in Go with Bubble Tea, for keeping a to-do list. I can add a to-do, tick it done, and delete it, and the list is still there the next time I start the app. I haven't decided how the to-dos should be saved or where the file should live. I don't know whether Bubble Tea's ready-made list component fits this or whether I should draw the list myself. And I'm unsure how the screen should be laid out: where the input goes, and how done items look. The repo is empty apart from go.mod."

seed_empty() {
  git init -q -b main
  go mod init example.com/todo >/dev/null 2>&1 || printf 'module example.com/todo\n\ngo 1.26\n' > go.mod
  git add go.mod
  "${G[@]}" commit -q -m "Start the to-do app"
  mugicrew init --prefix todo --mouse off >/dev/null
  mugicrew doctor fix >/dev/null 2>&1 || true
  [ "$(bd config get issue_prefix)" = todo ] || { echo "wrong bead store"; exit 1; }
}

seed_signal() {
  SIG=$(c --type task -l kind:signal --title "$SIGNAL_TITLE" --description "$SIGNAL_DESC")
}

# Triage accepted the Signal: it closed into a Chart, and the Chart carries a Survey.
seed_charted() {
  CHART=$(c --type epic -l kind:chart --title "$SIGNAL_TITLE" --description "## Destination

A Spec for a small terminal to-do list in Go with Bubble Tea: add, tick off and delete to-dos, kept between runs. Nothing else.

## Notes

Go with Bubble Tea. The repo is empty apart from go.mod.

## Decisions-so-far

## Not-yet-specified

## Out-of-scope
")
  chain "$CHART" "$SIG"; shut "$SIG" "charted: $CHART"
  git branch "chart/$CHART" main
  SURVEY=$(c --type task -l kind:survey --parent "$CHART" --title "Survey: $SIGNAL_TITLE" --description "Survey of its parent Chart.")
}

# Nami's Survey filed the three defog beads and closed.
seed_surveyed() {
  shut "$SURVEY" "surveyed"
  GRILL=$(c --type task -p 1 -l kind:grilling --parent "$CHART" --title "How and where are the to-dos saved?" --description "Decide the file format and where the file lives.")
  PROTO=$(c --type task -l kind:prototype --parent "$CHART" --title "How should the to-do screen be laid out?" --description "Try two or three layouts: where the input goes and how done items look.")
  RESEARCH=$(c --type task -l kind:research --parent "$CHART" --title "Does Bubble Tea's list component fit a to-do list?" --description "Read the bubbles list docs and decide whether it fits adding, ticking and deleting.")
}

# The loop is on and picked up the Research: claimed, with an agent running.
seed_researching() {
  fake_loop
  bd update "$RESEARCH" --claim >/dev/null
  fake_agent "$RESEARCH"
}

# The Grilling's session is open and waiting on the human: a tmux session on the Workspace's
# own mugicrew tmux server, carrying the options the TUI reads (@bead, @waiting).
seed_grilling_turn() {
  bd update "$GRILL" --claim >/dev/null
  local sock=$D/.git/mugicrew/tmux.sock
  mkdir -p "$(dirname "$sock")"
  tmux -S "$sock" new-session -d -s "grilling" 'sleep 86400'
  tmux -S "$sock" set-option -t grilling @bead "$GRILL"
  tmux -S "$sock" set-option -t grilling @session grilling
  tmux -S "$sock" set-option -t grilling @waiting turn
  echo "tmux:$sock" >> "$D/.kit-pids"
}

# The storage decision is written down and the Grilling closed; the Research finished too.
seed_grilling_closed() {
  tmux -S "$D/.git/mugicrew/tmux.sock" kill-server 2>/dev/null || true
  shut "$GRILL" "decided: one todos.json in the user data directory"
  shut "$RESEARCH" "researched: the bubbles list fits a to-do list"
}

# Every defog bead is answered: the Chart is defogged and Nami filed its Approval.
seed_approval() {
  shut "$PROTO" "decided: the input on top, done items struck through"
  bd update "$CHART" --add-label chart:defogged >/dev/null
  APPROVAL=$(c --type task -l kind:approval --parent "$CHART" --title "Approve: $SIGNAL_TITLE" --description "Chart Packet.")
}

# The Chart landed on main as one commit.
seed_landed() {
  shut "$APPROVAL" "approved"
  git switch -q "chart/$CHART"
  mkdir -p docs/adr docs/research
  printf '# Store the to-dos in one todos.json\n\nOne JSON file in the user data directory, created on first save.\n' > docs/adr/0001-store-the-to-dos-in-one-todos-json.md
  printf '# Does the bubbles list fit?\n\nYes: it filters, scrolls and renders custom items.\n' > docs/research/bubbles-list.md
  git add docs
  "${G[@]}" commit -q -m "decide: storage and the list component"
  git switch -q main
  "${G[@]}" merge -q --squash "chart/$CHART"
  "${G[@]}" commit -q -m "docs: $SIGNAL_TITLE" -m "$(git_trailer Chart "$CHART")"
  shut "$CHART" "landed: $(git rev-parse --short HEAD)"
}

# --- Chart landed; the Spec, then the Checkpoint and its Builds (sections 6–9) ---

# Nami's speccing session wrote the Spec; Zoro cut the Checkpoint and its branch from main.
seed_spec_cut() {
  SPEC=$(c --type task -l kind:spec --title "$SIGNAL_TITLE" --description "## Problem

A to-do list that is kept between runs.

## Requirements

1. Add, tick off and delete to-dos.
2. Keep them in one todos.json in the user data directory.
3. Draw the list with Bubble Tea's list component, the input on top.

## Slices

- Store: load and save todos.json.
- List: the Bubble Tea list with add, tick and delete.
- Wire-up: main starts the list on the store.")
  chain "$SPEC" "$CHART"
  CP=$(c --type epic -l kind:checkpoint --title "$SIGNAL_TITLE" --description "Checkpoint of the to-do Spec.")
  chain "$CP" "$SPEC"; shut "$SPEC" "accepted"
  git branch "checkpoint/$CP" main
}

# Franky is on the second Build; the first has integrated onto the Checkpoint's branch.
seed_in_build() {
  B1=$(c --type task -l kind:build --parent "$CP" --title "A store that loads and saves todos.json" --description "Build 1.")
  B2=$(c --type task -l kind:build --parent "$CP" --title "A list with add, tick and delete" --description "Build 2.")
  B3=$(c --type task -l kind:build --parent "$CP" --title "main starts the list on the store" --description "Build 3.")
  dep "$B2" "$B1"; dep "$B3" "$B2"
  on_cp store.go "feat: A store that loads and saves todos.json [$B1]" <<'GO'
package main

type Todo struct {
	Text string `json:"text"`
	Done bool   `json:"done"`
}
GO
  shut "$B1" "built"
  bd update "$B2" --claim >/dev/null
  fake_agent "$B2"
}

# Every Build integrated; nobody has looked at it yet.
seed_review_due() {
  stop_agent
  on_cp list.go "feat: A list with add, tick and delete [$B2]" <<'GO'
package main

// list.go draws the to-dos with Bubble Tea's list component.
GO
  shut "$B2" "built"
  on_cp main.go "feat: main starts the list on the store [$B3]" <<'GO'
package main

func main() {}
GO
  shut "$B3" "built"
}

# Usopp's Review is running.
seed_in_review() {
  REVIEW=$(c --type task -l kind:review --parent "$CP" --title "Review: $SIGNAL_TITLE" --description "Review of the Checkpoint.")
  bd update "$REVIEW" --claim >/dev/null
  fake_agent "$REVIEW"
}

# The Review found one problem: a Critique is open.
seed_fixing() {
  stop_agent
  CRIT_TITLE=$(head -n 1 "$HERE/capture/critique.txt") # the reference run's blocking Critique (capture/critique.txt)
  shut "$REVIEW" "reviewed: 1 critique"
  CRIT=$(c --type task -l kind:critique --parent "$CP" --title "$CRIT_TITLE" --description "The reference run's blocking Critique, seeded with its title so the snapshot and the quoted finding name the same one.")
}

# Franky fixed it; Usopp reviews the new branch tip: round 2.
seed_round_2() {
  on_cp critique_fix.go "fix: $CRIT_TITLE [$CRIT]" <<'GO'
package main

// The Critique's fix.
GO
  shut "$CRIT" "fixed"
  REVIEW2=$(c --type task -l kind:review --parent "$CP" --title "Review: $SIGNAL_TITLE" --description "Review of the Checkpoint, round 2.")
  bd update "$REVIEW2" --claim >/dev/null
  fake_agent "$REVIEW2"
}

# A clean pass: Luffy filed the Checkpoint's Approval, pinned to the branch tip.
seed_awaiting_approval() {
  stop_agent
  shut "$REVIEW2" "reviewed: clean"
  TIP=$(git rev-parse "checkpoint/$CP")
  APPROVAL2=$(c --type task -l kind:approval --parent "$CP" --title "Approve: $SIGNAL_TITLE" --description "Commit: $TIP

## Background

The Spec asks for a to-do list kept between runs, in Go with Bubble Tea.

## Summary

| Change | Where | Why |
|---|---|---|
| Store | store.go | Keeps the to-dos in todos.json |
| List | list.go | Add, tick off and delete |

## Evidence

The clean Review certified commit ${TIP:0:7}.

## Merge Danger

Two-way door. Blast radius: the whole app, which is new.

## Execution Notes

One Critique, fixed.

## Approval History

First Approval on this Checkpoint.")
}

# You approved.
seed_approved() { shut "$APPROVAL2" "approved"; }

# Jinbe's Landing is running.
seed_landing() {
  LANDING=$(c --type task -l kind:landing --parent "$CP" --title "Land: $SIGNAL_TITLE" --description "Landing of the Checkpoint.")
  bd update "$LANDING" --claim >/dev/null
  fake_agent "$LANDING"
}

# The Checkpoint landed on main as one commit, tagged with its trailer.
seed_cp_landed() {
  stop_agent
  "${G[@]}" merge -q --squash "checkpoint/$CP"
  "${G[@]}" commit -q -m "feat: $SIGNAL_TITLE" -m "Tip: $(git rev-parse "checkpoint/$CP")
$(git_trailer Checkpoint "$CP")"
  shut "$LANDING" "landed: $(git rev-parse --short HEAD)"
  shut "$CP" "landed: $(git rev-parse --short HEAD)"
}

# --- Going further (G1–G3): the to-do v2 story ---

# Robin filed the due-dates Signal from a Discussion; it waits on Ideate.
seed_due_dates() {
  DUE=$(c --type task -l kind:signal --title "Give to-dos a due date and sort by it" --description "Add an optional due date to a to-do and show the list soonest first. Drafted by Robin from a Discussion about adding due dates.")
}

# Triage turned it into the to-do v2 Initiative and filed phase 1 as a member Signal.
seed_initiative() {
  INI=$(c --type epic -l kind:initiative --title "to-do v2" --description "## Done when

A to-do given a due date on one machine shows up, sorted by date, on the other.

## Phases

1. Due dates: add a due date to a to-do and sort the list by it.
2. Sync: keep the list the same on two machines.

## Notes
")
  chain "$INI" "$DUE"; shut "$DUE" "initiative: $INI"
  MEMBER1=$(c --type task -l kind:signal --parent "$INI" --title "Phase 1: due dates, sorted soonest first" --description "Add an optional due date to a to-do and sort the list by it.")
}

# Phase 1 landed and no member is left open: the Initiative is drained.
seed_drained() {
  shut "$MEMBER1" "charted: landed"
}

# Phase 2's sync Signal waits on the platform team's ticket, held by a Latch.
seed_jira_latch() {
  mkdir -p .mugicrew
  printf '[jira]\nsite = "acme.atlassian.net"\n' >> .mugicrew/config.toml
  MEMBER2=$(c --type task -l kind:signal --parent "$INI" --title "Phase 2: sync the list between two machines" --description "Keep the to-do list the same on two machines. Needs the platform team's sync server (OPS-7).")
  LATCH=$(c --type task -l kind:latch --title "Jira OPS-7 is done" --external-ref "jira-OPS-7" --description "Watches: jira OPS-7
https://acme.atlassian.net/browse/OPS-7

Build the sync server")
  dep "$MEMBER2" "$LATCH"
}

# On the GitLab land strategy a Checkpoint's merge request waits for you to merge it.
seed_gitlab_mr() {
  printf 'land_strategy = "gitlab"\n' | cat - .mugicrew/config.toml > .mugicrew/config.new && mv .mugicrew/config.new .mugicrew/config.toml
  GSPEC=$(c --type task -l kind:spec --title "Due dates and sorting" --description "Spec body.")
  GCP=$(c --type epic -l kind:checkpoint --title "Give to-dos a due date and sort by it" --description "Checkpoint of the due-dates Spec.")
  chain "$GCP" "$GSPEC"; shut "$GSPEC" "accepted"
  GAP=$(c --type task -l kind:approval --parent "$GCP" --title "Approve: due dates" --description "Commit: 1a2b3c4d5e6f1a2b3c4d5e6f1a2b3c4d5e6f1a2b")
  shut "$GAP" "approved"
  GLAND=$(c --type task -l kind:landing --parent "$GCP" --title "Land: due dates" --description "MR: !7
MR status: mergeable")
  bd update "$GLAND" --claim >/dev/null
  c --type task -l kind:mr-watch --parent "$GCP" --title "Watch !7" --description "MR: !7" >/dev/null
}

for s in "${STAGES[@]}"; do
  "seed_${s//-/_}"
  [ "$s" = "$STAGE" ] && break
done
echo "seeded $D at $STAGE"
