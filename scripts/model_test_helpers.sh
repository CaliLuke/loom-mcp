#!/usr/bin/env bash
# Sourced by the TLC drivers after setting jar, work and the active module.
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

expect_violation() {
  local config="${module}$1" invariant="$2" result
  result="$(run "${config}")"
  if [[ "${result}" != 12 ]] || ! grep -q "Invariant ${invariant} is violated" "${config}.log"; then
    fail "expected a ${invariant} counterexample" "${config}"
  fi
  echo "${config}: expected ${invariant} counterexample"
}
