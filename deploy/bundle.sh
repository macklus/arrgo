#!/usr/bin/env bash
# Builds the deployment bundle of a published image: everything a server needs to run arrgo
# with `docker compose up -d`, nothing to build.
#
#   deploy/bundle.sh <image> <version> <out dir>
#   deploy/bundle.sh ghcr.io/macklus/arrgo:1.2.3 1.2.3 out   → out/arrgo-deploy-1.2.3.tar.gz
#
# The archive holds one folder, arrgo/:
#   docker-compose.yml   deploy/docker-compose.prod.yml with the image pinned to <image>
#   .env                 deploy/env.example with the same image
#   config/arrgo/        arrgo's /config
#   data/downloads/…     /data: downloads and media on the same disk
#   data/media/…
#   README.md            how to start it
# Files are owned by 1000:1000 (the default PUID/PGID) when extracted as root.
set -euo pipefail
if [ $# -ne 3 ]; then
  echo "usage: $0 <image> <version> <out dir>" >&2
  exit 2
fi
image=$1 version=$2 out=$3
here=$(cd "$(dirname "$0")" && pwd)
default='ghcr.io/macklus/arrgo:latest'

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
dir=$work/arrgo
mkdir -p "$dir/config/arrgo" \
  "$dir"/data/downloads/{torrent,usenet,telegram,http} \
  "$dir"/data/media/{movies,tv,music,books}

grep -qF "\${ARRGO_IMAGE:-$default}" "$here/docker-compose.prod.yml" \
  || { echo "bundle: default image not found in docker-compose.prod.yml" >&2; exit 1; }
grep -qxF "ARRGO_IMAGE=$default" "$here/env.example" \
  || { echo "bundle: ARRGO_IMAGE not found in env.example" >&2; exit 1; }
sed "s|\${ARRGO_IMAGE:-$default}|\${ARRGO_IMAGE:-$image}|" "$here/docker-compose.prod.yml" >"$dir/docker-compose.yml"
sed "s|^ARRGO_IMAGE=$default\$|ARRGO_IMAGE=$image|" "$here/env.example" >"$dir/.env"

cat >"$dir/README.md" <<EOF
# arrgo $version

Everything needed to run arrgo $version: the image ($image) is already built, so nothing is
compiled on this machine.

1. Optional: edit \`.env\` (user and group, port, time zone, where the state and the media live).
   With the defaults the state goes to \`config/\` and downloads and media to \`data/\`, next to
   this file, and arrgo runs as 1000:1000, which must own both folders (\`id\` prints yours).
2. Start it:

       docker compose up -d

3. Open http://<this machine>:\${ARRGO_PORT:-7890} from your local network for the setup.

To update: \`docker compose pull && docker compose up -d\` keeps this version; a newer bundle (or
another ARRGO_IMAGE in \`.env\`) moves to another one. Your state in \`config/\` is kept.

Documentation: https://github.com/macklus/arrgo/tree/main/docs
EOF

mkdir -p "$out"
tarball="$(cd "$out" && pwd)/arrgo-deploy-$version.tar.gz"
tar -C "$work" --owner=1000 --group=1000 --numeric-owner --sort=name -czf "$tarball" arrgo
echo "$tarball"
