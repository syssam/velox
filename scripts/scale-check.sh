#!/usr/bin/env bash
# Runs bench/scale with its arguments against bench/scale/thresholds.json. Its
# keys carry the platform: binary size and link memory differ by platform, so
# each has thresholds of its own, measured on darwin/arm64 and on CI's
# linux/amd64. A measurement over its platform's threshold fails. On a platform
# with none, the run is a warning only. A build or a run that fails is a failure
# everywhere.
set -euo pipefail
cd "$(dirname "$0")/.."

# The thresholds were measured at GOFLAGS=-p=2, and the ratio depends on -p
# (2026-11-24 on main: cold 7.40 at -p=2, 8.61 at the default -p=14), so the
# check builds at -p=2 unless GOFLAGS sets -p itself.
case " ${GOFLAGS:-} " in
  *" -p="*) ;;
  *) export GOFLAGS="${GOFLAGS:+$GOFLAGS }-p=2" ;;
esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
# Built first because go run reports every failure as exit 1, and scale's codes
# differ: 1 is over a threshold, 2 is a run that failed, and 3 is a platform
# with no thresholds.
go build -o "$tmp/scale" ./bench/scale

rc=0
"$tmp/scale" "$@" -check bench/scale/thresholds.json || rc=$?
case $rc in
  0) ;;
  3)
    echo "::warning title=bench/scale::no thresholds for $(go env GOHOSTOS)/$(go env GOHOSTARCH); report-only here"
    ;;
  *) exit "$rc" ;;
esac
