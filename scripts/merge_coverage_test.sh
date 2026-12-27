#!/usr/bin/env bash
set -euo pipefail
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

cat >"$work/first" <<'PROFILE'
mode: atomic
example.com/module/a.go:1.1,3.2 2 0
example.com/module/a.go:4.1,7.2 3 5
PROFILE
cat >"$work/second" <<'PROFILE'
mode: atomic
example.com/module/a.go:1.1,3.2 2 4
example.com/module/a.go:4.1,7.2 3 0
example.com/module/b.go:1.1,2.2 1 0
PROFILE
cat >"$work/expected" <<'PROFILE'
mode: atomic
example.com/module/a.go:1.1,3.2 2 4
example.com/module/a.go:4.1,7.2 3 5
example.com/module/b.go:1.1,2.2 1 0
PROFILE
bash "$root/scripts/merge_coverage.sh" "$work/first" "$work/second" >"$work/actual"
cmp "$work/expected" "$work/actual"
bash "$root/scripts/merge_coverage.sh" "$work/second" "$work/first" "$work/first" >"$work/repeated"
cmp "$work/expected" "$work/repeated"

module=github.com/CaliLuke/loom-mcp/v2
echo 'mode: atomic' >"$work/support"
for dir in registry/gen/grpc features/stream/pulse/clients/pulse/mocks \
  codegen/agent/tests/testscenarios eval/testfixture eval/control/testfixture \
  integration_tests/framework codegen/testhelpers testutil runtime/agent/engine/enginetest \
  runtime/agent/runstore/runstoretest runtime/agent/session/sessiontest; do
  echo "$module/$dir/support.go:1.1,2.2 7 1" >>"$work/support"
done
echo 'mode: atomic' >"$work/product"
for dir in agenttest codegen/agent codegen/mcp expect runtime/agent/engine testutility; do
  echo "$module/$dir/product.go:1.1,2.2 1 0" >>"$work/product"
done
bash "$root/scripts/merge_coverage.sh" "$work/product" "$work/support" >"$work/actual"
cmp "$work/product" "$work/actual"
if bash "$root/scripts/merge_coverage.sh" "$work/support" >"$work/actual" 2>"$work/error"; then
  echo "accepted a coverage total with no product code" >&2
  exit 1
fi
grep -q 'no coverage blocks remain' "$work/error"

reject() {
  if bash "$root/scripts/merge_coverage.sh" "$work/first" "$work/invalid" >"$work/rejected" 2>"$work/error"; then
    echo "invalid profile accepted: $1" >&2
    exit 1
  fi
  if ! grep -q "$1" "$work/error"; then
    cat "$work/error" >&2
    exit 1
  fi
}
printf 'mode: count\n' >"$work/invalid"
reject 'expected atomic'
printf 'mode: atomic\n' >"$work/invalid"
reject 'no blocks'
printf 'mode: atomic\nexample.com/module/a.go:1.1,3.2 99 1\n' >"$work/invalid"
reject 'inconsistent statement count'
printf 'mode: atomic\nexample.com/module/a.go:1.1,3.2 2 -1\n' >"$work/invalid"
reject 'malformed coverage block'
printf 'mode: atomic\nexample.com/module/a.go:1.1,3.2 2 1 extra\n' >"$work/invalid"
reject 'malformed coverage block'
: >"$work/invalid"
reject 'missing or empty'
rm "$work/invalid"
reject 'missing or empty'
echo 'coverage union, stable denominator and invalid-input checks passed'
