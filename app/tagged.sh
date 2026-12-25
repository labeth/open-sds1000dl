#!/bin/sh
# Builds, vets and tests the app as it ships, once a clock: with every FPGA
# image embedded, at 125 MHz and at 100 MHz (the bench100 tag). A plain
# `go test ./...` compiles neither the embedded images nor clock_100.go.
#
# A package that has no test files, or whose filter matches none, reports
# "ok" or "no test files" and exits 0: that is a failure here, by name.
#
#   ./tagged.sh            both clocks
#   ./tagged.sh 100        one of them
set -eu
cd "$(dirname "$0")"
GO=${GO:-go}
# the packages whose code or numbers depend on the tags
packages="./internal/sramcapture ./internal/fpgaload ./internal/board/acq ./internal/board/streams ./internal/webscope"
images="general packet line frame qualify fast"
out=$(mktemp)
copied=
cleanup() { rm -f "$out"; for f in $copied; do rm -f "$f"; done; }
trap cleanup EXIT

for clock in ${1:-125 100}; do
  tags=
  suffix=125
  if [ "$clock" = 100 ]; then tags=bench100 suffix=; fi
  for i in $images; do
    cp "../fpga/bitstreams/$i$suffix.rbf" "internal/fpgaload/$i.rbf"
    copied="$copied internal/fpgaload/$i.rbf"
    tags="$tags with${i}bitstream"
  done
  echo "== $clock MHz: -tags '$tags'"
  $GO vet -tags "$tags" ./...
  CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 $GO build -tags "$tags" -o /dev/null ./cmd/app
  for p in $packages; do
    # the images' simulations and the browser suites have their own lanes
    if ! $GO test -v -count=1 -timeout 30m -tags "$tags" -skip 'RTL|Browser' "$p" >"$out" 2>&1; then
      cat "$out"
      exit 1
    fi
    n=$(grep -c '^--- PASS' "$out" || true)
    if [ "$n" -eq 0 ]; then
      cat "$out"
      echo "$p at $clock MHz: no test ran" >&2
      exit 1
    fi
    echo "$p: $n tests passed"
  done
done
