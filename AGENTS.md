# paritygate contributor constraints

Read [README.md](README.md) and [Migration governance and evidence constraints](docs/migration-governance.md) before changing gate behavior or advising a migration. The working tree may contain development features that are not in a published release; check the actual source and worktree instead of inferring capability from a version name.

## Non-negotiable rules

1. **Preserve work and facts.** Do not overwrite existing changes. Distinguish implemented behavior, executed verification, roadmap and acceptance. Never report an unrun, skipped, empty, failed or stale check as passed.
2. **A pass is scoped.** A unit pass covers only its listed cases under the recorded comparison. A selected `--unit --report` run is not a full migration or release gate. Coverage, functional completion, visual acceptance, deployment and release require separate evidence.
3. **Do not manufacture parity.** Do not weaken comparison, add broad normalization, ignore meaningful paths, reorder significant arrays, introduce image masks/tolerances, copy business records, or reclassify a difference solely to obtain a pass. Every normalization requires a semantic justification and regression evidence.
4. **Keep the baseline and candidate comparable.** Account/role/organization, object and authorization scope, input, fixture, time window, clock/timezone, protocol, browser/viewport and expected side effects must be explicitly mapped. If comparability is unproven, keep the unit pending or report an execution error; do not call it a match.
5. **Treat provenance as more than nonempty metadata.** `--require-provenance` checks declaration presence, not repository resolution or deployed identity. Declared input hashes cover only declared files. Release evidence must identify actual source, artifacts, adapters, fixtures and runtime environment.
6. **Preserve evidence boundaries.** A historical report remains evidence for its recorded snapshot but is not automatically current for a later candidate. Never refresh fingerprints merely to make a report green. Refresh only after reviewing the changed baseline inputs and rerunning the comparison.
7. **Fail closed on missing evidence.** Pending, excluded, blocked, unrun, missing reports and zero-test suites are not passes. External test adapters must prove that the intended tests actually ran and that their reports belong to the current run.
8. **Protect secrets and systems.** Cases, manifests, logs, reports and documentation must not contain credentials or private business data. Captures contain raw output and remain private. Commands and HTTP requests may mutate state even through MCP; use explicitly authorized, isolated, disposable environments and never write to production as a test shortcut.
9. **Honor dependencies and component boundaries.** Use the unit DAG for behavioral prerequisites. Do not make device ingestion synchronously depend on a business API for migration test convenience. Protocol, persistence, API, UI and deployment checks may be linked, but a check in one layer does not prove another.
10. **Keep current behavior and roadmap separate.** The current comparators are `exec`, `json`, `frame`, `image` and `http`. DOM/state comparison, complete inventory discovery, dual-stack lifecycle orchestration and full-release governance must not be described as built-in until implemented and tested.

## Development verification

- For Go behavior changes, run `make check` and focused red/green tests covering success, mismatch, execution error, stale evidence, dependency blocking and partial selection as applicable.
- For adapters and external test integrations, assert nonempty execution and preserve the original exit status and report. Do not accept `Ran 0 tests` as success.
- For documentation-only changes, check links and whitespace; a build is not evidence for an unrun behavior.
- Do not commit, tag, push or publish unless the user explicitly requests it. Pin the actual reviewed tool version and artifact digest for migration automation rather than assuming `@latest` contains working-tree features.
