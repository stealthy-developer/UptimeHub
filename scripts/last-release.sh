#!/usr/bin/env bash
# Prints the newest release that has an image. A tag comes before its image: the
# run that builds the image starts with the checks, and they ask for a release.
#
#   ./scripts/last-release.sh           any release
#   ./scripts/last-release.sh 1.4.1     any but this one
set -euo pipefail
for version in $(git ls-remote --tags --refs https://github.com/stealthy-developer/UptimeHub 'v*' | sed 's|.*/v||' | grep -v -- - | sort -rV); do
  [ "$version" != "${1:-}" ] || continue
  if docker manifest inspect "ghcr.io/stealthy-developer/uptimehub-master:$version" > /dev/null 2>&1; then
    echo "$version"
    exit
  fi
  echo "UptimeHub $version has no image (yet)" >&2
done
echo "::error::no release with an image was found" >&2
exit 1
