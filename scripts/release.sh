#!/usr/bin/env bash
# Tags a release of the four published modules: the root, veloxvet,
# contrib/graphql and contrib/veloxotel. In the tree the contrib modules reach
# the root through a replace, which Go ignores in a dependency, so each tag's
# go.mod must require a real version of the root. That takes three steps, with a
# push between them, as Go must be able to download the root's tag before
# contrib can require it. veloxvet requires nothing of the root, so it is tagged
# with the root. This script never pushes; it prints what to push.
#
#   scripts/release.sh root v1.2.3     tags the root and veloxvet
#   scripts/release.sh contrib v1.2.3  commits contrib's requires, tags contrib
#   scripts/release.sh dev v1.2.3      puts the replaces back for development
#
# examples and bench/compare are not published, and keep their replaces. examples
# requires contrib, so it is tidied with it at each step; bench/compare needs nothing.
set -euo pipefail
cd "$(dirname "$0")/.."

root=github.com/syssam/velox
contribs=(contrib/graphql contrib/veloxotel)
# What the tree requires of the root between releases, with a replace.
placeholder=v0.0.0-00010101000000-000000000000

usage() { echo "usage: $0 root|contrib|dev vMAJOR.MINOR.PATCH" >&2; exit 2; }
[ $# = 2 ] || usage
step=$1 version=$2
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]] || usage
# The checksum database holds another project's contents at v0.1.0, v0.2.0,
# v0.2.1 and v0.3.0 of this module path, so no v0 tag is ever made: the first
# is v1.0.0.
if [[ $version == v0.* ]]; then
  echo "release: $version is a v0 version; velox's first tag is v1.0.0, as the checksum database holds another project's v0.1.0 to v0.3.0" >&2
  exit 1
fi

clean() {
  [ -z "$(git status --porcelain)" ] || { echo "release: the tree is not clean" >&2; exit 1; }
}

# The steps run go with -C, not in a subshell: a failed subshell under set -e
# exits without running the ERR trap that puts the tree back.
case $step in
root)
  clean
  git tag -a "$version" -m "$version"
  git tag -a "veloxvet/$version" -m "veloxvet/$version"
  echo "Next: git push origin $version veloxvet/$version, then $0 contrib $version"
  ;;
contrib)
  clean
  git rev-parse -q --verify "refs/tags/$version" >/dev/null || { echo "release: no tag $version; run $0 root $version" >&2; exit 1; }
  # A failed tidy, such as of a tag not pushed yet, leaves the tree as it was.
  trap 'git checkout -- contrib examples' ERR
  tags=()
  for m in "${contribs[@]}"; do
    go -C "$m" mod edit -dropreplace="$root" -require="$root@$version"
    GOWORK=off go -C "$m" mod tidy
    git add "$m/go.mod" "$m/go.sum"
    tags+=("$m/$version")
  done
  GOWORK=off go -C examples mod tidy
  git add examples/go.mod examples/go.sum
  trap - ERR
  git commit -q -m "release: contrib requires the root's $version"
  for t in "${tags[@]}"; do git tag -a "$t" -m "$t"; done
  echo "Next: git push origin HEAD ${tags[*]}, then $0 dev $version"
  ;;
dev)
  clean
  trap 'git checkout -- contrib examples' ERR
  for m in "${contribs[@]}"; do
    go -C "$m" mod edit -require="$root@$placeholder" -replace="$root=../.."
    GOWORK=off go -C "$m" mod tidy
    git add "$m/go.mod" "$m/go.sum"
  done
  go -C examples mod edit -require="$root@$placeholder"
  GOWORK=off go -C examples mod tidy
  git add examples/go.mod examples/go.sum
  trap - ERR
  git commit -q -m "release: contrib builds against the tree again, after $version"
  echo "Next: git push origin HEAD"
  ;;
*) usage ;;
esac
