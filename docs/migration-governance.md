# Migration governance and evidence constraints

Status: normative guidance for migration projects using paritygate. This document distinguishes the tool's current behavior from controls that a consuming project must provide and capabilities that may later be enforced by the tool. It does not claim that those future controls already exist.

The key words **MUST**, **MUST NOT**, **SHOULD** and **MAY** are intentional. Project-specific business rules, credentials and private evidence do not belong in this repository.

## 1. Purpose and boundaries

Paritygate is a comparison and evidence primitive, not a migration project manager, deployment system or substitute for component tests. A migration program SHOULD use it as the common gate below a broader control process:

```text
authoritative inventory
  -> comparable baseline and candidate scenarios
  -> implementation and component verification
  -> selected parity gates during development
  -> vertical workflow acceptance
  -> frozen full-scope gate on an immutable candidate
  -> user acceptance and independent release verification
```

The migration project owns business scope, adapters, fixtures, service lifecycle and implementation. Paritygate owns generic manifest/case execution, comparison, dependency ordering and evidence primitives. Old repositories and production systems remain read-only unless a separately authorized change says otherwise.

A green frontend scope is not a whole-system migration. A protocol test is not an API contract test. An API response match is not a UI match. A build, deployment or user acceptance is a distinct result.

## 2. Current tool contract

Consumers MUST account for the following current behavior rather than assuming stronger guarantees:

| Area | Current guarantee | What it does not prove |
|---|---|---|
| Manifest | Explicit source/target references, `included`/`pending`/`excluded` scope and a manually declared unit DAG | Inventory completeness or automatically discovered dependencies |
| Selection | Selected units plus transitive prerequisites run in stable topological order | Reverse-dependent selection from changed files or full-program acceptance |
| Comparators | `exec`, `json`, `frame`, `image` and `http` | Built-in browser actions, DOM/state comparison or protocol-field semantics |
| Provenance | `--require-provenance` requires repository, revision and paths to be nonempty | That revisions resolve, paths are complete, the worktree is clean or the deployed process uses that source |
| Evidence | Declared baseline definitions and input files are fingerprinted; declared files are checked for mutation during a run | Undeclared dependencies, remote deployment identity or a persistent candidate identity across runs |
| Offline capture | A baseline can be replayed with stale-input and case-set checks; failed capture does not replace the last good capture | Candidate freshness, equivalent live environments or safe replay of side effects |
| Reports | Point-in-time listed unit/case results and a gate exit code | Full migration coverage, user acceptance or release readiness |
| MCP | The server does not write evidence or reports | Configured commands and HTTP requests can still mutate external systems |

Important selection rule: `gate --unit ... --report` calculates its exit from the selected run and then adds unselected units to the report as `NOT_RUN`, `PENDING_SCOPE` or `EXCLUDED`. Therefore a selected run can exit `0` while its report still shows unfinished migration work. A release decision MUST NOT use that exit code as a full-program result.

`parity ledger` is an inventory view, not an execution result. `doctor` checks manifest/case structure, declared inputs and command resolution; it does not establish fixture equivalence, connectivity, deployed identity or acceptance.

## 3. Status dimensions that MUST NOT be conflated

A migration program SHOULD track these dimensions independently. The current manifest does not encode all of them, so consumers MUST NOT overload `scope`, `reason` or a comparator result to pretend otherwise.

| Dimension | Examples | Owner |
|---|---|---|
| Inventory coverage | declared, undiscovered, approved not-applicable | Migration program |
| Implementation | not started, in progress, implemented, explicitly blocked | Component Change/task |
| Functional verification | not run, passed, failed, blocked | Component tests and workflow runner |
| Comparability | comparable, missing baseline, identity/data/input/authorization mismatch | Scenario and fixture owners |
| Parity result | `PASS`, `DIFF`, `ERROR`, `BLOCKED`, `NOT_RUN`, `PENDING_SCOPE`, `EXCLUDED` | Paritygate |
| Freshness | valid for recorded snapshot, current for candidate, stale, unknown | Run/evidence identity check |
| Acceptance | pending, accepted, rejected, accepted with explicit exception | Authorized reviewer/user |
| Release | not deployed, deployed, verified, failed, rolled back | Release record |

A unit `PASS` means only that its selected listed cases matched. It does not set implementation, functional, acceptance or release status. A change from `DIFF` to `PENDING_SCOPE` is an evidence-classification change, not a fix. Increasing the number of declared states is coverage growth, not regression or completion by itself.

Counts from different inventories or comparison rules MUST NOT be merged into one completion percentage. In particular, page snapshots, routes, page states, DOM cases, PNG cases, API cases, protocol messages and workflow scenarios are different units of account.

## 4. Non-negotiable comparison rules

1. **Use an identified oracle.** Record whether the baseline is source, a static archive, a recorded response, a running test deployment or an observed production behavior. A source checkout MUST NOT be presented as the deployed version without evidence.
2. **Preserve meaningful differences.** Do not add broad normalization, ignore meaningful JSON paths, sort significant arrays, mask screenshots or relax comparison merely to obtain a pass.
3. **Justify every normalization.** Dynamic identifiers, timestamps, ordering and other normalization require a semantic equivalence argument, a narrow rule and positive/negative regression cases. A failed experiment MUST be reverted rather than retained for a better score.
4. **Adapter success is separate from behavior comparison.** Use `require_exit_zero: true` when an adapter must succeed for its output to be valid, such as browser capture or screenshot generation. When a nonzero exit is the legacy behavior under comparison, it MAY remain comparable data.
5. **No empty success.** A missing report, skipped scenario, adapter that never ran, truncated output or `Ran 0 tests` result is not a pass. External test integrations MUST assert the expected test/case count or another explicit nonempty execution contract.
6. **Errors remain errors.** An adapter failure is not `DIFF`, and a missing baseline is not a mismatch. A comparison in which both adapters failed is not equality.
7. **Pending and excluded require reviewable reasons.** The reason SHOULD identify the missing evidence or approved scope decision and what would unblock it. Neither status counts as passed.
8. **Do not copy private records to force equality.** Use synthetic or explicitly authorized and sanitized scenario data with an explicit old/new semantic mapping. Unknown values remain unknown.

## 5. Comparability contract

Every included scenario MUST have a comparability record before its result can support acceptance. The record MAY be project-owned metadata until paritygate provides a native schema. It MUST cover the applicable dimensions below:

| Dimension | Required alignment or explicit mapping |
|---|---|
| Identity and authorization | Account, role, permissions, organization/tenant, object ownership and read/write scope; matching usernames alone are insufficient |
| Business objects and data | Device/group/order/warehouse/sharing identities, relationships, row counts, versions and sanitized value mapping |
| Input | Route, action sequence, filters, form values, pagination, request method/body, protocol frame and message ordering |
| Time | Device time, platform receive time, query window, timezone, frozen wall clock and locale |
| UI runtime | Browser and version, viewport, fonts/icons, storage/session state, map/image assets and screenshot timing |
| Runtime identity | Baseline/candidate source, executable artifacts, adapter, migrations and relevant dependency versions |
| State and side effects | Initial database/fixture snapshot, expected writes, audit records, commands, asynchronous outcomes, notifications and receipts |
| Failure semantics | Timeout, unavailable dependency, invalid input, conflict, permission denial, retry, duplicate, reorder and recovery behavior |

If these dimensions cannot be proven comparable, the scenario MUST remain pending or fail as an execution error as appropriate. Source-only reasoning MAY guide implementation but MUST NOT be presented as observed behavioral equivalence.

For stateful cases, the consuming harness MUST reset or isolate both sides from a known fixture snapshot and define side-effect assertions. Paritygate currently does not reset databases, seed dual stacks, control clocks or manage service lifecycle.

## 6. Evidence and run identity

A migration run SHOULD produce an immutable, invocation-owned evidence bundle containing or referencing:

- a unique run identifier and start/end result;
- the complete manifest and selected unit/case set, including unselected units;
- baseline and candidate source revisions or reproducible worktree digests;
- actual executable artifact and adapter digests;
- fixture, migration, browser/runtime and relevant environment identities;
- per-unit and per-case status, including skipped, pending and excluded entries;
- original logs, comparison output and links to component test evidence;
- the comparison/normalization rules and any approved exception;
- a report digest and the identity of the report it supersedes, when applicable.

Credentials and private record values MUST NOT be used as run metadata. References to private evidence SHOULD be logical run/evidence identifiers, not machine-specific session metadata.

A historical report remains valid evidence **for its recorded snapshot**. It is not automatically current for a later candidate. Status reporting SHOULD distinguish `valid_for_snapshot` from `current_for_candidate` instead of deleting history or carrying old passes forward.

`candidate_inputs` currently detects declared candidate changes during a run; it does not create a persistent candidate-result identity. `--require-provenance` currently checks declaration presence. Consumers therefore need an additional current-candidate and deployed-artifact check for acceptance and release.

Baseline refreshes require review of the changed definition/source/input and a new comparison. `--refresh-evidence` is not permission to bless old output. Offline baselines require recapture when their bound inputs or case set change.

Reports written at fixed project-root paths MUST be collected by an invocation-owned runner before another run can overwrite them. Capture files contain raw output and headers and MUST remain private even when reports are shareable.

## 7. Controlled migration workflow

### Phase 0 — Pin the tool and scope

- Record the reviewed paritygate source revision and built artifact digest. Do not assume a published `@latest` binary contains development working-tree features.
- Identify baseline deployments/source, target components, authorized environments, explicit non-goals and external dependencies.
- Keep existing user work and independent component deployment boundaries intact.

### Phase 1 — Establish authoritative coverage

- Build one inventory from actual routes/states, API contracts, persistence behavior, protocol/message matrices and end-to-end workflows.
- Give every item a stable ID, source/target mapping, scope, dependencies and evidence requirement.
- Record unknown coverage explicitly. An item absent from the manifest is not complete.
- Preserve many-to-many mappings between old snapshot IDs and current units; do not force page, state and route counts to match.

### Phase 2 — Make golden scenarios comparable

- Prefer an authorized read-only old test environment or complete, sanitized recorded observations.
- Capture full requests/responses and relevant side effects, not only selected fields that cannot establish the contract.
- Control fixtures, identities, inputs, time and runtime before repairing DOM or pixel differences.
- Maintain a reason-coded backlog for missing baseline, identity mismatch, data mismatch, input mismatch, authorization mismatch and unavailable external service.

Tooling cannot manufacture missing old-system evidence. If comparable evidence cannot be obtained, the scope remains pending or requires an explicit authorized exclusion.

### Phase 3 — Close vertical workflows with limited WIP

Use the existing unit DAG for behavioral prerequisites. Limit concurrently active implementation slices; baseline acquisition for a later slice MAY proceed in parallel.

Each vertical slice SHOULD cover the applicable chain:

```text
protocol/input -> durable result -> service authorization and API
-> persistence and side effects -> UI states -> failure/recovery
```

A slice is not closed while its applicable implementation, functional, parity or authorization evidence remains incomplete. An explicitly blocked slice MAY be left pending while another slice proceeds, but it is not complete.

### Phase 4 — Separate development gates from full gates

- During development, run component tests and explicitly selected affected parity units with prerequisites.
- Unmapped source changes require review; declared input paths alone are not a complete dependency graph.
- After a reviewed batch, run the full relevant manifest on a frozen source/artifact snapshot. Do not update candidate hashes without rerunning.
- Preserve historical results and report current drift separately. Do not require every small edit to rewrite the full migration narrative.

Affected-scope planning and safe resume are optimizations, not prerequisites for correctness. Full release evidence MUST NOT depend on a pass cache whose candidate, environment and side-effect identity is incomplete.

### Phase 5 — Accept and release independently

A release candidate MUST be reproducible and immutable, with identified source and artifact digests. Run the complete required manifest, not only selected units. User acceptance, real-device/service verification, deployment, observation and rollback are separate gates with their own records.

Independent components require independent release evidence. A frontend or business-platform release MUST NOT silently replace or restart a device gateway, and a gateway ingestion check MUST NOT depend synchronously on business API availability merely to simplify the test harness.

## 8. Component-specific constraints

### Frontend

- Drive old and new browsers through the same declared route/action/state/viewport matrix.
- Until a native DOM comparator exists, an adapter MAY emit a documented normalized DOM/state representation as JSON for the existing `json` comparator. This adapter behavior is not built into paritygate.
- DOM, accessibility, functional behavior and zero-tolerance PNG results are separate cases. A DOM pass does not imply visual or functional acceptance.
- Control account, data, time, fonts/icons, assets and map state before interpreting pixel differences. Future masks or tolerances, if ever approved, MUST be narrow, documented and independently reviewed; they MUST NOT become a global relaxation.
- Cover default, loading, empty, no-result, error, forbidden, dialogs/drawers, validation, selection/disabled/expanded states, pagination and important write outcomes where applicable.

#### Source-available contract profile

When an authorized reviewer explicitly chooses source-driven acceptance for a defined set of frontend units, a project MAY use a separately named **source-contract profile** instead of making zero-tolerance pixels the sole blocking criterion. This is a scope decision, not a comparator relaxation:

- Pin and verify the reviewed legacy source revision and worktree state. A source checkout is not automatically the deployed version; observed runtime evidence still governs conflicts.
- Convert source templates, labels, asset identities, URLs, layout/design values and interactions into executable contract assertions.
- Verify the real route, computed styles and geometry, keyboard/accessibility behavior, API/authorization behavior and applicable success/failure paths. Source inspection alone is insufficient.
- Keep strict DOM/PNG reports unchanged as diagnostic evidence. Do not rewrite a `DIFF`, alter an exit code, add a mask, or call the source-contract result a pixel-perfect pass.
- Record the profile name, approved units, decision and evidence separately from strict visual acceptance. It does not automatically extend to other pages, user visual sign-off or release.
- Prefer computed-style and geometry assertions over repeated one-pixel experiments. If a minor raster difference cannot be explained by a maintainable rule, preserve it for review rather than accumulating untested CSS.

### Business API and persistence

- Compare complete status, selected headers and body semantics, plus relevant persisted and asynchronous side effects.
- Verify organization/object authorization on the server. Hiding a UI control is not authorization.
- Distinguish request acceptance, save, command enqueue, delivery, acknowledgment and receipt. One cannot stand in for another.
- Use isolated disposable databases for writes and assert that the intended test cases actually executed.

### Device gateway and protocols

- Reuse `frame` for exact byte sequences and `json` for parsed projections where appropriate; `frame` does not understand protocol fields.
- Keep codec, raw-frame persistence, ACK boundary, deduplication, projection, transport/session behavior and end-to-end business visibility as separate evidence.
- Cover authorized sanitized traces for fragmentation, duplication, ordering, timeout, retry, reconnection, restoration and offline/expired data as applicable.
- Device time and platform receive time are distinct. Synthetic observations must be labeled and MUST NOT be presented as real-device evidence.

## 9. Completion and release criteria

A comparator unit is complete only for its listed cases. A vertical capability is ready for acceptance only when:

1. its required inventory is declared and comparable;
2. applicable implementation and component verification are complete;
3. all required parity units pass on the candidate under review;
4. authorization, persistence, relevant side effects and failure/recovery scenarios have evidence;
5. no unresolved `DIFF`, `ERROR`, `NOT_RUN` or unapproved `PENDING_SCOPE` remains;
6. exclusions and normalization are explicitly approved and reviewable;
7. the evidence is fresh for the exact candidate artifact.

Whole-program migration completion additionally requires zero unknown required coverage and accepted vertical capabilities. Release readiness further requires actual deployment identity, compatibility, backup/rollback and post-deployment verification. These are separate claims.

A full-release profile SHOULD therefore always select the full required manifest, include unselected/pending/excluded entries in its accounting, reject unapproved exclusions and empty evidence, and verify actual run identity. Until the tool implements that profile, the consuming release process MUST enforce these rules externally.

## 10. Experience converted into enforcement

The following rules are lessons that SHOULD become automated checks rather than repeatedly rediscovered:

| Observed failure mode | Required enforcement |
|---|---|
| Selected unit exits `0` while its report lists pending work | Distinguish selected-run exit from full-program acceptance; add a full-release profile |
| Provenance fields exist but the wrong source mapping or running artifact is used | Resolve source mappings and verify actual artifact identity; presence checks are insufficient |
| A page dependency changes without invalidating its report | Maintain reviewed dependency coverage and run-input snapshots; report current drift |
| Old/new accounts, data or filters differ | Mark comparability failure/pending; do not report a visual repair or a match |
| Both adapters fail or a test discovery command runs zero tests | Require successful nonempty execution and preserve original failure evidence |
| A shared source change makes every report non-current | Use affected tests during development and immutable full-run snapshots at checkpoints |
| Static archives and new synthetic records are treated as the same dataset | Use explicit scenario mappings and sanitized fixtures; otherwise keep pending |
| Old counts and new counts are manually synchronized across documents | Generate status from manifests and run evidence; keep historical ledgers read-only |
| A candidate is edited while a gate is running | Freeze the input snapshot and reject in-run mutations; release from immutable artifacts |
| A pass is reused for a later candidate | Bind evidence to actual candidate/runtime identity and report freshness separately |
| A reused local port now serves an unrelated application | Smoke-test the actual application/route and verify environment identity before a full run; uniform adapter errors are invalid execution, not product DIFF |
| Repeated style experiments leave the candidate byte-identical | Confirm declarations are valid and actually computed, compare deterministic captures, preserve the experiment and stop/revert no-effect changes instead of accumulating CSS |
| Source is available but effort is spent on unexplained one-pixel raster differences | Use an explicitly approved source-contract profile with executable design-value and runtime assertions; keep strict pixels as separate diagnostic evidence |
| An external media/resource check fails once and succeeds on retry | Preserve per-item failures and rerun evidence, classify the external dependency, and never replace the failed run with historical success |

## 11. Toolization priorities

These are implementation priorities, not claims of existing capability:

1. **P0 — release semantics and evidence integrity:** immutable machine-readable run bundles, full-release selection/accounting, nonempty external-test contracts and verified candidate/artifact identity.
2. **P1 — comparability and coverage:** native comparability records, reason-coded pending work, authoritative inventory imports and coverage-gap reporting.
3. **P1 — deterministic harness hooks:** isolated reset/seed, frozen clock/runtime configuration and side-effect/async outcome assertions supplied by project adapters.
4. **P2 — planning and efficiency:** changed-file to unit mapping with prerequisites and reverse dependents, selection reasons and unmapped-change failure.
5. **P2 — safe resume:** only after full candidate/environment keys and side-effect safety are defined. Existing offline captures remain baseline caches, not candidate pass caches.

New automation MUST preserve the existing fail-closed semantics and MUST NOT turn a weakly identified cached pass into a release approval.

### Java source and process evidence

The development CLI can produce a read-only, candidate-only Java source
inventory and compare selected methods through the supplied Java oracle. A
version-2 process contract binds exact commands, declared file or tree hashes
and non-inherited environments before and after a run. Aggregate nodes report
only their declared dependencies and do not count as independently executed
behavior cases. See [Java-to-Go comparison](java-migration.md) for usage and
limits. Source discovery, declared classpaths and process hashes do not prove
complete coverage, actual deployment identity, build provenance, external state
or acceptance; those remain separate evidence requirements.

### Feature test execution identity

A feature MAY declare `required_tests` containing exact JUnit testcase `name` attributes. Full gates and run verification reject reports missing a required name or repeating it. This prevents a single selected case from satisfying a declared full-suite contract merely by setting a low test-count minimum. Partial tests and `verify-tests` remain scoped checks, not feature closure. Required names do not prove the quality or completeness of assertions, test data or undeclared dependencies; those remain reviewer responsibilities.
