# Publish immutable source releases

loom-mcp uses the same release setup as Loom: a trusted GitHub workflow publishes
CI-verified source snapshots. Local commands dispatch that workflow. Publication
never edits source files, creates a version commit, or pushes `main`.

## Write the release notes before selecting a source

Each release train owns `docs/releases/vX.Y.Z.md`. Write and review that file
before publishing its first alpha, and keep it current as the train develops.
The publisher reads it from the **selected source commit**, including when
promoting an alpha. A file in a newer checkout cannot supply notes for an older
source. Missing notes or fewer than 20 words stop publication before a tag or
Release is created; the word minimum preserves the existing metadata check and
does not replace editorial review.

Write for someone deciding whether and how to upgrade from the previous stable
release. Read that release, the complete source comparison, and the current
implementation and migration guides. Group the important changes into a few
short sections explaining new capabilities, meaningful corrections, and upgrade
actions. Use prose for the overview; use lists only when they make actual steps
or choices easier to follow. Link to detailed guides instead of copying their
full API inventories.

Before accepting the notes, check:

- The opening says what users gain, not how an alpha was promoted or CI ran.
- The scope is the full change since the previous stable, not just the latest
  alpha or dependency bump. Both alpha and stable notes use this cumulative view.
- Every claimed capability is shipped in the selected source. Proposals,
  experiments, internal plans, and unmeasured performance claims are excluded.
- Breaking API changes, data migrations, workflow draining, and toolchain
  requirements are explicit, with links to the relevant instructions.
- Commit subjects, hashes, merge history, and routine test commands do not form
  the release body. The generated full-changelog link is the place for history.

Use `{{version}}` wherever installation commands or links need the actual
published version. The publisher substitutes the allocated alpha or stable tag
and appends a comparison with the previous stable. It preserves the authored
prose and adds no promotion boilerplate or commit list. See
[`v2.1.0.md`](releases/v2.1.0.md) for a substantive release narrative.

Read the rendered GitHub body after publication. If an editorial correction is
needed, update only the Release notes and retain the corrected prose in this
directory. Do not move the tag or change evidence. Retrying an already completed
release verifies its existing publication without overwriting editorial changes.

## Alpha releases

Finish code review and local verification, commit, and push normally. Select the
full SHA on canonical `origin/main`, then dispatch:

```bash
make release SOURCE=<full-commit-sha>
```

The publisher reads `internal/release/train.json` from that exact source. The
current train is `v2.2.1`. Tags advance as `v2.2.1-alpha.N`. An optional
`VERSION=v2.2.1-alpha.N` asserts the allocated version without overriding it.
The same source reuses its existing alpha. No new source means no new alpha.

The workflow also requests a daily alpha at 23:47 America/Los_Angeles. It uses
the immutable `GITHUB_SHA` captured for that scheduled run. GitHub may delay or
drop scheduled runs; this is a daily snapshot policy, not a timing guarantee.
A failed source never falls back to an older green commit. After stable
promotion closes a train, publication waits for a reviewed source commit that
updates `train.json` and includes authored notes for the new train.

## Stable promotion

Promote a published alpha explicitly:

```bash
make release-promote ALPHA=v2.2.1-alpha.N VERSION=v2.2.1
```

The stable tag identifies exactly the alpha's source, even if `main` has
advanced. The alpha remains available. Stable releases are latest; alphas are
prereleases and never become latest. A promotion must stay within the same v2
release train. Historical alphas without the train marker and CI eligibility
gate cannot be promoted by this workflow; publish a new eligible alpha first.

## CI and publication

`.github/workflows/release.yml` runs on trusted `main` and serializes manual,
scheduled, and promotion jobs through one repository-wide concurrency group.
Inputs pass through environment variables, not interpolated shell source.
The publisher validates the canonical `CaliLuke/loom-mcp` origin and requires
that the selected source belongs to remote `main`.

New publication requires the latest main-push run of `ci.yml` for the exact
source. Every job must succeed, including the aggregate **Release eligibility**
job. Failed, canceled, skipped, missing, or wrong-source evidence is rejected.
Pending CI waits up to 45 minutes. `ci.yml` runs the routine `make ci` contract
as five parallel jobs: static checks (generation, release regression tests,
build and lint), the complete short unit suite under race detection, the same
suite with atomic coverage, engine/generated application
integration, and Docker contracts/coverage. Release eligibility requires all five
and at least 90.1% whole-framework fast-suite statement coverage. The aggregate
unions root, Docker, and fast fixture profiles by source block so each statement
counts once. [All coverage gates](../scripts/coverage_scope.awk) exclude generated
code, mocks, codegen test scenarios, evaluation fixtures, the integration runner,
test helpers and storage and engine conformance helpers. The generators,
`agenttest` and `expect` still count. The coverage job also runs the fast
integration entry point without race instrumentation to
measure framework code reached from consumer modules. Existing unit package-group
and exact-owner floors, plus Docker owner floors, remain separate gates.
`make coverage-fast-check` verifies the saved profiles locally and writes
`.cache/coverage-fast/combined.out`. Missing or inconsistent profiles fail.
Separating race and coverage avoids instrumenting coverage counters with the race
detector; both passes retain the full short suite.
Each job has a 40-minute ceiling; this is a failure bound, not an expected duration.

Exhaustive longrun scenarios, statistical evidence reproduction, and 1,000-step
payload/recall acceptance run in `qualification.yml` weekly or on manual dispatch
(`make qualification` locally). They retain their full workloads but do not block
every PR, main push or alpha. Run qualification when changing the corresponding
compaction, statistical or growth contracts. Routine CI success alone does not
establish statistical or live-provider qualification. Weekly stress remains
independent. `make itest` retains the combined integration and qualification suite.

The publisher creates an annotated tag, a draft GitHub Release, and a
`release-evidence.json` asset recording the source and successful CI run and
attempt. It then publishes and verifies the Release, evidence, and remote tag.
Notes come from the reviewed release-train document in that source. Update the
release narrative and public migration guidance with implementation changes;
commit subjects are evidence for the author, not release notes.

Keep normal review, hooks, remote Loom pins, generation, and local verification
when changing code. Publishing an unchanged eligible commit reuses its CI; do
not create version-only commits or rerun the entire local suite just to release.
The repository permits direct normal pushes to `main`; force pushes and branch
deletion remain prohibited. Do not introduce a required pre-push main check that
would require CI before the push that triggers it.

## Recovery and completion

A successful dispatch is not completed publication. Follow the workflow run and
verify the non-draft Release, annotated tag source, prerelease state, notes, and
`release-evidence.json`. Report the resulting release URL. Go proxy visibility
can lag publication.

Retry the same source or alpha after interruption. The publisher reuses the
allocated tag and repairs incomplete draft/asset publication. A completed matching
release is a no-op. Conflicting tags, incomplete evidence, or inconsistent
metadata fail closed. Never force-update tags, invent a new version to evade a
partial publication, or manually publish around the CI gate.

## Regression checks

```bash
make release-test
make release-model-test TLA2TOOLS_JAR=/absolute/path/to/tla2tools.jar
```

The Go tests cover allocation, v2 train validation, exact-source CI and jobs,
API failures, retries, promotion, and publication metadata without publishing real
releases. The [TLA+ model](../internal/release/tla/README.md) checks immutable source
ownership under a moving main branch and serialized publication. Its unsafe
configuration must reproduce a counterexample. These are bounded invariants,
not a proof of GitHub availability, credential security, or test coverage.
