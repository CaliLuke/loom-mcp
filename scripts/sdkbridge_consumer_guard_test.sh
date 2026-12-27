#!/usr/bin/env bash
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"
mkdir -p scripts runtime/mcp/sdkbridge integration_tests/fixtures/sdkbridge_consumer/gen/mcp_consumer
cp "$root/scripts/sdkbridge_consumer_guard.sh" scripts/
echo 'const CompatibilityVersion = 1' >runtime/mcp/sdkbridge/bridge.go
echo 'CompatibilityVersion: 1,' >integration_tests/fixtures/sdkbridge_consumer/gen/mcp_consumer/sdk_server.go

cat >git <<'GIT'
#!/bin/bash
case "$1" in
  rev-parse) echo HEAD ;;
  show) cat runtime/mcp/sdkbridge/bridge.go ;;
  diff) exit "$DIFF_STATUS" ;;
  ls-files) echo "$UNTRACKED" | tr -d '\n'; exit "$LIST_STATUS" ;;
  *) exit 128 ;;
esac
GIT
chmod +x git
export PATH="$work:$PATH" VERIFY_GENERATED_BASE_REF=HEAD
export DIFF_STATUS=0 LIST_STATUS=0 UNTRACKED=""

check() {
  local mode="$1" expected="$2" status=0
  bash scripts/sdkbridge_consumer_guard.sh "$mode" >log 2>&1 || status=$?
  if [[ "$status" != "$expected" ]]; then
    cat log >&2
    echo "$mode: expected status $expected, got $status" >&2
    exit 1
  fi
}

check changed 1
check verify 0
UNTRACKED=file check changed 0
UNTRACKED=file check verify 1
DIFF_STATUS=1 check changed 0
DIFF_STATUS=2 check verify 2
LIST_STATUS=128 check changed 2
LIST_STATUS=128 check verify 2
