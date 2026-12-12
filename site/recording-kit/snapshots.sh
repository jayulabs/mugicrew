#!/usr/bin/env bash
# The one command that remakes every TUI snapshot of the tutorial: builds the recording
# image (as record.sh does), then runs the to-do stages in it, writing the ANSI files into
# the site's static/snapshots and the mugicrew version into src/figures/figures.json.
# Run by hand from anywhere, in the devShell (podman). Never in CI, and it costs no plan
# usage: no claude runs. To shoot from your own build instead, put its mugicrew, bd,
# dolt and tmux on PATH and run `node todo-snap.mjs`.
set -euo pipefail
KIT=$(cd "$(dirname "$0")" && pwd)
SITE=$KIT/..
ROOT=$(cd "$KIT/../../../.." && pwd)
mkdir -p "$SITE/static/snapshots"

podman build -t localhost/mugicrew-fresh-install -f "$ROOT/containers/fresh-install/fedora.Containerfile" "$ROOT/containers/fresh-install"
podman build -t localhost/mugicrew-recorder --build-arg BASE=localhost/mugicrew-fresh-install --build-context figures="$KIT/../src/figures" -f "$KIT/Containerfile" "$KIT"
podman run --rm --userns=keep-id:uid=1000,gid=1000 \
  -v "$SITE/static/snapshots:/out/snapshots:Z" -v "$SITE/src/figures:/out/figures:Z" \
  localhost/mugicrew-recorder snapshots
