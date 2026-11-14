#!/usr/bin/env bash
# Push one of Yeeef/pm's refs to Yeeef/pm-public, the public repo that holds pm's main, its pm-v* tags, its releases
# and its website (release/README.md), never forced, judged by what pm-public then holds rather than by the push's exit:
#
#   push_public.sh main COMMIT   COMMIT to pm-public's main: done once pm-public's main contains it, so a push
#                                rejected because pm-public's main is already past it is done too
#   push_public.sh tag TAG       the tag: done once pm-public's TAG is the same object as here; a TAG there that names
#                                anything else fails hard, since a release tag never moves
#
# Both are repeat-safe: a second run finds the ref already there. Run in a full clone (fetch-depth: 0). The token,
# $PM_PUBLIC_TOKEN (a fine-grained PAT on Yeeef/pm-public with Contents and Workflows write, since main carries the
# workflow files), goes in the remote's URL; the checkout must not keep GITHUB_TOKEN's credentials
# (persist-credentials: false), whose header git would send in its place.
set -euo pipefail

[ $# -eq 2 ] || { echo "usage: push_public.sh main COMMIT | tag TAG" >&2; exit 2; }
[ -n "${PM_PUBLIC_TOKEN:-}" ] || {
  echo "::error::secret PM_PUBLIC_TOKEN is not set: add Yeeef/pm-public's PAT as Yeeef/pm's Actions secret"; exit 1; }
case $PM_PUBLIC_TOKEN in *[[:space:]]*)
  echo "::error::secret PM_PUBLIC_TOKEN holds a space or line break, which git rejects in the push URL; re-set it to the token alone"
  exit 1 ;;
esac
public="https://x-access-token:${PM_PUBLIC_TOKEN}@github.com/Yeeef/pm-public"

case $1 in
  main)
    sha=$(git rev-parse --verify "$2^{commit}")
    git push "$public" "$sha:refs/heads/main" || true
    git fetch -q "$public" refs/heads/main
    git merge-base --is-ancestor "$sha" FETCH_HEAD || {
      echo "::error::Yeeef/pm-public's main, $(git rev-parse FETCH_HEAD), does not contain $sha after the push"; exit 1; }
    echo "Yeeef/pm-public's main contains $sha"
    ;;
  tag)
    want=$(git rev-parse --verify "refs/tags/$2")
    git push "$public" "refs/tags/$2" || true
    got=$(git ls-remote "$public" "refs/tags/$2" | awk -v ref="refs/tags/$2" '$2 == ref { print $1 }')
    [ "$got" = "$want" ] || {
      echo "::error::Yeeef/pm-public's tag $2 is ${got:-missing}, not $want as here; a release tag never moves, so check which is right"
      exit 1; }
    echo "Yeeef/pm-public's tag $2 is $want"
    ;;
  *) echo "usage: push_public.sh main COMMIT | tag TAG" >&2; exit 2 ;;
esac
