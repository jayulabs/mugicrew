#!/usr/bin/env bash
# Runs inside the recording image: seeds the fixture, records every tape into
# /out (only the tapes named in the arguments, when any), and cuts a poster frame from each MP4. Each tape records against a
# fresh fixture, since a scene may change it.
set -euo pipefail
DEMO=/tmp/demo
# `inside.sh snapshots` remakes the tutorial's TUI snapshots instead (snapshots.sh).
if [ "${1:-}" = snapshots ]; then
  node /kit/todo-snap.mjs --out /out/snapshots --figures /out/figures/figures.json
  # every run re-cuts the session stills from the committed capture: no plan usage
  exec node /kit/cut-stills.mjs --out /out/snapshots
fi
# `inside.sh reference` records the reference run (reference.sh): real agents, real plan usage.
# `inside.sh reference --dry-run` walks the same steps against the stub claude (stub-claude/):
# no sign-in, no plan usage, and its frames and figures go to the scratch /out/dry-run, never to capture/.
if [ "${1:-}" = reference ]; then
  if [ "${2:-}" = --dry-run ]; then
    exec node /kit/reference-run.mjs --dry-run --out /out/dry-run/capture --failed /out/dry-run/failed-run --figures /out/dry-run/figures.json
  fi
  exec node /kit/reference-run.mjs --out /out/capture --failed /out/failed-run --figures /out/figures/figures.json
fi
if [ "$#" -gt 0 ]; then
  tapes=(); for n in "$@"; do tapes+=("/kit/tapes/$n.tape"); done
else
  tapes=(/kit/tapes/*.tape)
fi
# The glyph guard (glyph-guard.mjs) first: it fails the run, naming each glyph, before any tape records.
echo "glyph guard"
vhs /kit/glyph-guard.tape
node /kit/glyph-guard.mjs check /tmp/glyph-guard.png /kit/glyphs.txt
for tape in "${tapes[@]}"; do
  [ -f "$tape" ] || { echo "inside.sh: no such tape: $(basename "$tape" .tape)" >&2; exit 1; }
  name=$(basename "$tape" .tape)
  rm -rf "$DEMO"
  # A tape marked "# fixture: none" runs in the container's own state.
  grep -q '^# fixture: none' "$tape" || bash /kit/seed.sh "$DEMO"
  echo "recording $name"
  vhs "$tape"
  # A frame from the first third of the clip: past the launch, before any exit.
  dur=$(ffprobe -v error -show_entries format=duration -of csv=p=0 "/out/$name.mp4")
  ffmpeg -y -v error -ss "$(awk -v d="$dur" 'BEGIN{printf "%.2f", d/3}')" -i "/out/$name.mp4" -frames:v 1 -q:v 3 "/out/$name.jpg"
done
