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

source "${root}/scripts/model_test_helpers.sh"

expect_pass() {
  local config="${module}$1" floor="$2" result states
  result="$(run "${config}")"
  [[ "${result}" == 0 ]] || fail 'expected no violation' "${config}"
  states="$(grep 'distinct states found' "${config}.log" | tail -1 | sed -E 's/.* ([0-9]+) distinct states found.*/\1/')"
  [[ "${states}" -ge "${floor}" ]] || fail "explored ${states} states, fewer than ${floor}" "${config}"
  echo "${config}: passed (${states} distinct states)"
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
