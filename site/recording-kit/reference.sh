#!/usr/bin/env bash
# Records the tutorial's reference run: one real, signed-in walk from the empty to-do repo to
# the land, with real agents. SPENDS PLAN USAGE. Re-record only when Claude Code's screen has
# changed noticeably. Builds the recording image (as snapshots.sh does), mounts your Claude
# Code sign-in (~/.claude, ~/.claude.json) into it, and writes the scrubbed frames to
# recording-kit/capture/<session>/ and the measured figures to src/figures/figures.json. A failed run leaves its evidence in
# recording-kit/failed-run/ (git-ignored), never in capture/.
# Run by hand, in the devShell (podman). Never in CI.
#
#   reference.sh --dry-run        walk every step of answers.json against a stub claude: no sign-in
#                                 mounted, no plan usage. Frames go to recording-kit/dry-run/ (kept
#                                 on failure, under dry-run/failed-run/), never to capture/ or figures.json.
#   reference.sh                  runs the dry run first and stops before any signed-in session if
#                                 it fails.
#   reference.sh --skip-dry-run   the paid run alone.
set -euo pipefail
DRY_ONLY=0 SKIP_DRY=0
for a in "$@"; do
  case "$a" in
    --dry-run) DRY_ONLY=1 ;;
    --skip-dry-run) SKIP_DRY=1 ;;
    *) echo "usage: reference.sh [--dry-run | --skip-dry-run]" >&2; exit 2 ;;
  esac
done
[ "$DRY_ONLY" = 1 ] && [ "$SKIP_DRY" = 1 ] && { echo "--dry-run and --skip-dry-run contradict" >&2; exit 2; }
KIT=$(cd "$(dirname "$0")" && pwd)
SITE=$KIT/..
ROOT=$(cd "$KIT/../../../.." && pwd)
mkdir -p "$KIT/capture" "$KIT/failed-run"

podman build -t localhost/mugicrew-fresh-install -f "$ROOT/containers/fresh-install/fedora.Containerfile" "$ROOT/containers/fresh-install"
podman build -t localhost/mugicrew-recorder --build-arg BASE=localhost/mugicrew-fresh-install --build-context figures="$KIT/../src/figures" -f "$KIT/Containerfile" "$KIT"

if [ "$SKIP_DRY" = 0 ]; then
  # no ~/.claude mounted: the dry run has no sign-in to spend
  rm -rf "$KIT/dry-run"; mkdir -p "$KIT/dry-run"
  if podman run --rm --userns=keep-id:uid=1000,gid=1000 -e KIT_FAILED_HOST="$KIT/dry-run/failed-run" -v "$KIT/dry-run:/out/dry-run:Z" localhost/mugicrew-recorder reference --dry-run; then
    rm -rf "$KIT/dry-run"
  else
    echo "the dry run failed: no signed-in session was started. Its scrubbed frames, last frames, partial figures and error are in $KIT/dry-run/failed-run/" >&2
    exit 1
  fi
  [ "$DRY_ONLY" = 1 ] && { echo "dry run passed"; exit 0; }
fi

podman run --rm --userns=keep-id:uid=1000,gid=1000 -e KIT_FAILED_HOST="$KIT/failed-run" \
  -v "$HOME/.claude:/home/tester/.claude:Z" -v "$HOME/.claude.json:/home/tester/.claude.json:Z" \
  -v "$KIT/capture:/out/capture:Z" -v "$KIT/failed-run:/out/failed-run:Z" -v "$SITE/src/figures:/out/figures:Z" \
  localhost/mugicrew-recorder reference
