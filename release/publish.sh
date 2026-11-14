#!/usr/bin/env bash
# publish.sh REPO: the GitHub release $TAG, titled "pm $X", on REPO (Yeeef/pm, then Yeeef/pm-public), with the four
# assets in dist/ (both tarballs, SHA256SUMS, install.sh) and the notes in notes.md, a pre-release when $PRERELEASE is
# true; gh takes GH_TOKEN, a token that may write REPO's releases. pm-release.yml's publish job runs it once per repo
# with the same files, so both releases hold the same bytes; none is ever rebuilt.
#
# Repeat-safe, for `gh run rerun --failed`: a release already on REPO whose assets are these four with the same bytes
# is left as it is; one whose assets differ fails hard, since launchers keep each binary's sha256 and a release's
# assets never change.
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: publish.sh REPO (with X, TAG, PRERELEASE set, dist/ and notes.md here)" >&2; exit 2; }
repo=$1
assets=("pm-$X-darwin-arm64.tar.gz" "pm-$X-linux-amd64.tar.gz" SHA256SUMS install.sh)

found=true
if ! out=$(gh release view "$TAG" --repo "$repo" --json tagName 2>&1); then
  case $out in
    *"release not found"*) found=false ;;
    *) echo "$out" >&2; echo "::error::cannot read $repo's release $TAG, so whether it exists is not known"; exit 1 ;;
  esac
fi
if [ "$found" = true ]; then
  have=$(mktemp -d)
  gh release download "$TAG" --repo "$repo" --dir "$have"
  if [ "$(ls -A "$have" | sort)" != "$(printf '%s\n' "${assets[@]}" | sort)" ]; then
    echo "::error::$repo's release $TAG holds the assets $(ls -A "$have" | tr '\n' ' ')but this run has ${assets[*]}; a release's assets never change, so check which is right"
    exit 1
  fi
  for a in "${assets[@]}"; do
    cmp -s "$have/$a" "dist/$a" || {
      echo "::error::$repo's release $TAG has an asset $a that differs from this run's; a release's assets never change, so check which is right"
      exit 1; }
  done
  echo "$repo already has release $TAG with these assets, byte for byte"
  exit 0
fi
pre=()
if [ "$PRERELEASE" = true ]; then pre=(--prerelease); fi
gh release create "$TAG" --repo "$repo" --verify-tag "${pre[@]}" --title "pm $X" --notes-file notes.md \
  "${assets[@]/#/dist/}"
echo "published release $TAG on $repo"
