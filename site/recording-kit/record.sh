#!/usr/bin/env bash
# The one command: builds the recording image on the fresh-install container,
# seeds the fixture and runs every tape inside it, writing MP4s and poster
# frames into the site's static assets. Run by hand from anywhere, in the
# devShell (podman). Never run in CI (ADR 0365).
#   record.sh              records every tape
#   record.sh <name>…      records only tapes/<name>.tape for each name
set -euo pipefail
KIT=$(cd "$(dirname "$0")" && pwd)
OUT=$KIT/../static/recordings
ROOT=$(cd "$KIT/../../../.." && pwd)
# An unknown tape name fails before anything is built or recorded.
for name in "$@"; do
  [ -f "$KIT/tapes/$name.tape" ] || { echo "record.sh: no such tape: $name (expected $KIT/tapes/$name.tape)" >&2; exit 1; }
done
mkdir -p "$OUT"

podman build -t localhost/mugicrew-fresh-install -f "$ROOT/containers/fresh-install/fedora.Containerfile" "$ROOT/containers/fresh-install"
podman build -t localhost/mugicrew-recorder --build-arg BASE=localhost/mugicrew-fresh-install --build-context figures="$KIT/../src/figures" -f "$KIT/Containerfile" "$KIT"
podman run --rm --userns=keep-id:uid=1000,gid=1000 -v "$OUT:/out:Z" localhost/mugicrew-recorder "$@"
