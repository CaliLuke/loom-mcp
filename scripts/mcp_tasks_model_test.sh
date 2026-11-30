#!/usr/bin/env bash
set -euo pipefail

jar="${1:-}"
if [[ ! -f "${jar}" ]]; then
  echo 'usage: make mcp-tasks-model-test TLA2TOOLS_JAR=/absolute/path/to/tla2tools.jar' >&2
  exit 1
fi
jar="$(cd "$(dirname "${jar}")" && pwd)/$(basename "${jar}")"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
trap 'rm -rf "${work}"' EXIT
module=MCPTasks
cp "${root}/docs/formal/${module}.tla" "${root}/docs/formal/${module}"*.cfg "${work}/"
cd "${work}"

run() {
  local config="$1" result=0
  java -Xmx1g -XX:+UseParallelGC -cp "${jar}" tlc2.TLC -workers 4 \
    -metadir "${work}/states-${config}" -config "${config}.cfg" \
    "${module}.tla" >"${config}.log" 2>&1 || result=$?
  echo "${result}"
}
fail() {
  cat "$2.log" >&2
  echo "$2: $1" >&2
  exit 1
}
expect_pass() {
  local config="${module}$1" floor="$2" result states
  result="$(run "${config}")"
  [[ "${result}" == 0 ]] || fail 'expected no violation' "${config}"
  states="$(grep 'distinct states found' "${config}.log" | tail -1 | sed -E 's/.* ([0-9]+) distinct states found.*/\1/')"
  [[ "${states}" -ge "${floor}" ]] || fail "explored ${states} states, fewer than ${floor}" "${config}"
  echo "${config}: passed (${states} distinct states)"
}
expect_violation() {
  local config="${module}$1" invariant="$2" result
  result="$(run "${config}")"
  if [[ "${result}" != 12 ]] || ! grep -q "Invariant ${invariant} is violated" "${config}.log"; then
    fail "expected a ${invariant} counterexample" "${config}"
  fi
  echo "${config}: expected ${invariant} counterexample"
}

expect_pass '' 3200
expect_violation UnsafeRespondBeforeCreate DurableBeforeResponse
expect_violation UnsafeTaskWithoutOptIn OptInRequired
expect_violation UnsafeUnfencedCommit CommitOncePerGen
expect_violation UnsafeCancelOverwritesTerminal TerminalStable
expect_violation UnsafeAcceptUnissuedKey AnsweredWereIssued
expect_violation UnsafeReissueKey KeysFresh
expect_violation UnsafeCommitAfterExpiry NoResurrection
expect_violation UnsafeSkipOwnerCheck OwnerOnly
expect_violation UnsafeCancelWithoutRequest CancelledOnlyIfRequested
expect_violation UnsafeCancelLostOnInput CancelNotParked
expect_violation WitnessInputRounds NoCompletionAfterInput
expect_violation WitnessCompletionWinsCancel NoCompletionAfterCancel
expect_violation WitnessDuplicateAttempt NoDuplicateAttempt
expect_violation WitnessExpiryWhileRunning NoExpiryWhileRunning
expect_violation WitnessPartialAnswer NoPartialAnswer
