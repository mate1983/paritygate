# paritygate

[![CI](https://github.com/mate1983/paritygate/actions/workflows/ci.yml/badge.svg)](https://github.com/mate1983/paritygate/actions/workflows/ci.yml)

**Compare selected behaviors of an original and a port, one unit at a time.**

`paritygate` runs the original implementation and your port against the same
recorded cases, diffs the results, and returns a gate exit code you can wire
into a Makefile, CI or an AI coding agent. A passing unit means that its listed
cases matched; completeness, deployment identity and acceptance require their
own evidence.

It is language-agnostic by design: a baseline or candidate is a command or an
HTTP request. That makes it usable for Java→Go, Python→Go,
legacy-service→rewrite, device-protocol replays, or any migration where the old
behavior is still runnable.

## Status

The working-tree v0.3.0-dev adds a source-to-target ledger, scope states and
stricter gates. It supports five comparators, offline capture and an MCP server:

| comparator | compares |
|---|---|
| `exec` (default) | exit status, stdout bytes, stderr bytes |
| `json` | exit status, stderr bytes, stdout as JSON (numbers compare by value, so `1`, `1.0` and `1e0` are equal) |
| `frame` | exit status, stderr, stdout as binary bytes with a hex offset |
| `image` | decoded PNG dimensions and every RGBA pixel, without tolerance or masks |
| `http` | status, selected headers, JSON or byte body |

`json` and `http` also support ignored paths and order-insensitive arrays.
`capture` records baselines once so `gate --offline` can replay them.
The working tree also includes a read-only Java source inventory, an explicit
Java method oracle, process/artifact identity contracts and dependency-only
aggregate nodes. See [Java-to-Go comparison](docs/java-migration.md) for their
scope and limitations.
This is a development version; an install of an existing published version does
not include these changes until a release is made.

## Install

To use the development changes described here, build this working tree:

```sh
make build      # bin/parity
```

The published version can be installed with
`go install github.com/mate1983/paritygate/cmd/parity@latest`; it may not yet
include the development features described in this working tree.

## Quick start

```sh
cd examples/exec-demo
parity doctor                       # check that commands resolve
parity units                        # dependency-ordered unit list
parity gate --unit demo-echo        # exit 0
parity gate --unit demo-mismatch    # exit 1, on purpose

cd ../frame-demo
parity gate --unit demo-frame-json  # binary frame -> JSON projection

cd ../ledger-demo
parity ledger                       # source/target inventory; nothing runs
parity gate --unit telemetry-value --require-provenance --report
# The report also shows the pending and excluded units.
```

Use it in a project:

```sh
cd /path/to/project
parity init                         # writes parity.yaml, cases/, and an ignore rule
$EDITOR parity.yaml                 # add units
parity ledger                       # inspect scope and mappings before running
parity gate --require-provenance --report
```

## Exit codes

| code | meaning |
|---|---|
| `0` | at least one selected unit ran and every selected in-scope case matched |
| `1` | at least one case differs |
| `2` | invalid input, missing or stale evidence, pending scope, a blocked prerequisite, or a case did not run |

Gate and verification commands use these three codes. `parity tests` preserves
the test command's nonzero exit code; an invalid, missing or incomplete report
after a successful command returns `2`.

## Manifest

`parity.yaml` lives at the project root and must contain one YAML document:

```yaml
version: 1
units:
  - id: device-projection
    title: Device projection
    component: device-gateway
    sources:
      - repository: legacy-platform
        revision: legacy-commit-or-artifact-digest
        paths: [src/DeviceDecoder.java]
    targets:
      - repository: rewrite
        revision: candidate-commit-or-worktree-digest
        paths: [internal/device/decoder.go]
    cases: cases/device-projection.jsonl
    evidence: [docs/evidence/device-projection.md]

  - id: alarm-list
    title: Alarm list JSON contract
    component: business-api
    deps: [device-projection]
    cases: cases/alarm-list.jsonl

  - id: legacy-admin
    scope: pending
    reason: The deployed version and product scope are not confirmed.

  - id: old-demo
    scope: excluded
    reason: Outside the approved migration scope.
```

`sources` and `targets` are declared references, not automatic repository or
deployment discovery. Record actual commits or artifact digests and relevant
paths; use a worktree digest when uncommitted changes matter. Do not put
credentials or personal data in the manifest. `--require-provenance` requires
each included unit to declare source **and target** repository, revision and
paths; it checks presence, not whether the declaration matches the deployed
service. Add baseline source files, executable artifacts and fixtures to each
case's `inputs` to fingerprint their contents. Add files used by the live
candidate to `candidate_inputs` to detect changes during a gate run.

`scope` defaults to `included`. `pending` and `excluded` require a reason;
neither runs or counts as passed. A selected pending unit makes the gate return
`2`. Excluded units are listed, but a selection in which nothing runs also
returns `2`. An included unit without cases is `NOT_RUN` and returns `2` when
selected. `parity ledger` is a read-only inventory: included units are always
`NOT_RUN` there, because it does not execute tests. `gate --report` records a
point-in-time result and includes unselected units as `NOT_RUN`.

Selecting a unit also selects its transitive prerequisites. A failed, blocked,
pending or excluded prerequisite blocks dependent execution. Cycles, unknown
dependencies, unsafe IDs and case-insensitive duplicate unit IDs are rejected.
IDs use letters, digits, dots, dashes and underscores; they start with a letter
or digit and cannot contain `..` or end in a dot.

## Cases

One JSON object per line:

```json
{"id":"default-page","compare":"json","timeout_ms":5000,"inputs":["fixtures/alarm.json"],
 "baseline":{"argv":["./legacy/bin/alarm-api","--page","1"]},
 "candidate":{"argv":["./bin/alarm-api","--page","1"]}}
```

- `compare` is `exec` (default), `json`, `frame`, `image` or `http`.
- JSON object keys must be unique for structural comparison; ambiguous
  duplicate-key objects are rejected in `json` mode and compared as bytes in
  `http` mode.
- `argv[0]` without `/` is resolved on `PATH`; with `/` it is resolved against
  the project root (or `dir`).
- `inputs` lists baseline source, fixture and artifact files whose SHA-256 is
  recorded with the evidence. `stdin_file` is fingerprinted automatically.
  For a live gate, changed fingerprints require an explicit
  `--refresh-evidence`. For offline replay, refresh the baseline with a new
  `capture`; `--offline --refresh-evidence` is rejected.
- `candidate_inputs` lists candidate files to check for changes during the
  current gate. Unlike baseline inputs, they can change between runs without
  invalidating a capture. A gate or capture fails if its case file or declared
  inputs change while it is executing. Declare all relevant dependencies: the
  tool cannot infer undeclared files or a remote process's actual version.
- `ignore_paths` skips JSON paths during `json`/`http` comparison. A trailing
  `*` matches a prefix: `$.data.serverTime` or `$.data.trace*`. Keys with
  punctuation use bracket notation, for example `$["a.b"]`; this is distinct
  from the nested path `$.a.b`.
- `sort_paths` treats only the named arrays as unordered, for example
  `"sort_paths":["$.data.rows"]`. Other arrays keep their order. Indexed
  `ignore_paths` refer to input positions before sorting, so prefer stable
  element-independent rules when a collection's input order can vary.
- `sort_arrays: true` recursively treats **all** arrays as multisets. Do not use
  it when ordering matters, such as telemetry or a sorted result list.
- `timeout_ms` defaults to 30000. A timeout is an execution error, not a match.
  On supported POSIX systems, ordinary subprocess groups are terminated on
  timeout; detached processes and other platforms require separate isolation.
- `require_exit_zero: true` makes a nonzero command exit an execution error;
  use it for adapters whose output is only valid when the command succeeds.
  By default, nonzero exit codes remain comparable behavior.
- Command stdin files, stdout and stderr are each limited to 32 MiB; exceeding
  a limit is an error. Fingerprinted inputs must be regular files. Unknown JSON
  fields and invalid or duplicate IDs are rejected.

### Feeding binary frames

Both commands receive the same stdin bytes:

```json
{"id":"report-0x11","compare":"json","stdin_hex":"01 02 03",
 "baseline":{"argv":["./legacy/bin/replay","--stdin"]},
 "candidate":{"argv":["./bin/field-replay"]}}
```

Use `stdin_file` for real fixtures, `stdin_hex` for short frames, or
`stdin_base64`. Only one of `stdin`, `stdin_file`, `stdin_hex`, `stdin_base64`
may be set. `compare: frame` byte-compares the output and reports
`first difference at 3 (0x3)`.

### PNG screenshots

Use `compare: image` when both commands emit a PNG on stdout. It compares
decoded dimensions and every RGBA pixel exactly, so differing PNG compression
or metadata alone cannot produce a mismatch. A mismatch reports dimensions or
the number and percentage of changed pixels and their first location. This is
zero-tolerance comparison: it does not mask timestamps, data, usernames, maps,
fonts or other dynamic content. Normalize the environment or diagnose those
differences explicitly; a pixel match is not a business or visual acceptance.
During comparison, invalid PNG data and images larger than 16 million pixels are execution errors.
Use `require_exit_zero: true` for screenshot adapters that must succeed.

### HTTP cases

```json
{"id":"alarm-list","compare":"http",
 "baseline":{"http":{"method":"GET","url":"http://127.0.0.1:8081/api/alarm?page=1","headers":{"Accept":"application/json"}}},
 "candidate":{"http":{"method":"GET","url":"http://127.0.0.1:8082/api/alarm?page=1","headers":{"Accept":"application/json"}}},
 "compare_headers":["content-type"],
 "ignore_paths":["$.data.serverTime","$.trace*"],
 "sort_paths":["$.data.rows"]}
```

Headers are compared only when listed in `compare_headers`, which avoids
`Date`, `ETag` and other volatile noise. Selected header values are compared
individually in order, without merging repeated fields. A non-2xx status is
data, not an error.
A non-JSON body is compared as bytes. Redirects are compared without following
them; a response over 32 MiB is an error, never a silently truncated match.
Request methods, bodies and side effects are configured separately for each
side: the author must verify they represent the same intended scenario.

## Capture and offline replay

`gate` normally executes both sides. To record the original once and replay it
later:

```sh
parity capture --unit alarm-list     # runs baselines, writes .parity/captured/<unit>.json
parity gate --offline                # candidate live, baseline from the capture
```

Captures bind the baseline definition, declared source references, comparison
options, explicit inputs and `stdin_file` contents. Offline replay rejects a
changed or missing fingerprint, a changed case set, a missing capture, and a
version-1 capture. Candidate commands can change while the baseline stays fixed.
List all source files and executable dependencies needed to identify the old
implementation in `inputs`; the tool cannot infer undeclared dependencies or
verify a remote service's deployed version. A failed capture does not overwrite
the last successful capture.

**Captures contain raw output and HTTP response headers.** Base64 is not
redaction. Use synthetic or explicitly sanitized cases, never put credentials
in case files, and keep `.parity/` private and outside version control.
`parity init` adds a root `.gitignore` rule; when using an existing manifest,
ensure the directory is ignored yourself. Capture and evidence files are
created with owner-only permissions on Unix. Review generated reports before
sharing: JSON object keys and user-provided unit metadata may themselves be
sensitive even when values are omitted.

## MCP server (stdio)

```sh
parity mcp --root /path/to/project
```

It speaks newline-delimited JSON-RPC over stdio and exposes four tools:

| tool | purpose |
|---|---|
| `units` | list units in dependency order |
| `ledger` | list source/target mappings and scope without running cases |
| `compare` | run one unit (optionally one case) and its prerequisites; supports `offline` and `require_provenance` |
| `gate` | run units and return exit `0`/`1`/`2`; supports `offline` and `require_provenance` |

The MCP server itself never writes fingerprints, captures or reports. The
configured commands and HTTP requests can have side effects, so run them in an
isolated environment. A selected case does not execute other cases in its unit;
all prerequisite cases still run.

Claude Desktop / Cursor style configuration:

```json
{
  "mcpServers": {
    "paritygate": {
      "command": "parity",
      "args": ["mcp", "--root", "/path/to/project"]
    }
  }
}
```

## What a diff contains

Diffs omit recorded values. They include stream names, JSON paths, byte
lengths, hashes and type names:

```text
stdout: bytes 12 != 13, first difference at 11, sha256 a948904f/ecf701f7
frame stdout: bytes 2 != 3, first difference at 2 (0x2), sha256 3e3f4a/9b9c0d
json $.data.rows[0].temp: number != string
json $.data.rows: array length 2 != 3
header content-type: header differs
```

`mismatches.jsonl` omits raw error text, but object keys, metadata and hashes
can still be sensitive. Review reports before sharing; captures are not reports
and contain raw data.

## Commands

```text
parity init    [--root DIR] [--force]
parity units   [--root DIR] [--config FILE] [--json]
parity ledger  [--root DIR] [--config FILE] [--json]
parity java-inventory [--root DIR] [--java PATH] [--javac PATH] [--timeout SECONDS]
parity artifact-digest --path FILE_OR_DIR
parity capture [--root DIR] [--config FILE] [--unit ID ...]
parity gate    [--root DIR] [--config FILE] [--unit ID ... | --full] [--feature ID] [--runtime-contract FILE] [--test-evidence DIR] [--run-evidence DIR] [--report] [--require-provenance] [--refresh-evidence] [--no-evidence-write] [--offline]
parity tests   [--root DIR] [--config FILE] [--runtime-contract FILE] [--test-input FILE ...] [--min N] [--evidence-dir DIR] -- COMMAND ... {report}
parity verify-tests --dir DIR --runtime-contract FILE [--root DIR] [--config FILE]
parity verify-run --dir DIR --runtime-contract FILE [--root DIR] [--config FILE]
parity doctor  [--root DIR] [--config FILE]
parity mcp     [--root DIR] [--config FILE]
parity version
```

`--root` defaults to `.`; the manifest defaults to `parity.yaml` under it.

## Migration programs

Read [Migration governance and evidence constraints](docs/migration-governance.md)
before using paritygate to drive a multi-component migration. It defines
coverage ownership, scenario comparability, independent status dimensions,
immutable run evidence, vertical workflow acceptance and the difference between
a selected gate and a full-release gate. Current tool limits and future
enforcement priorities are listed separately.

## Design rules

1. **Identify the reference.** Source code and an observed deployment can be
   different versions; record which is under comparison.
2. **Keep scope and status explicit.** Unrun, pending and excluded are not pass.
3. **Only matching cases count.** A pass is limited to the cases actually run.
4. **Bind evidence to inputs.** Offline captures become stale when their
   declared baseline definition, sources or input files change.
5. **Protect evidence.** Capture output may contain credentials or business data.
6. **Honor prerequisites.** Dependencies run first and block dependents on failure.

## Roadmap

- DOM/state comparator for UI parity.
- A dedicated GitHub Action and CI integration examples.
- Protocol-aware frame projections (field tables, not only raw bytes).

## Development

```sh
make check      # vet, tests, gofmt
make demo       # passing example
make demo-fail  # failing example (exit 1)
make demo-frame # binary frame -> JSON projection
```

## Acknowledgments

The unit/case/gate model was inspired by
[rust-anything](https://github.com/erkamyaman/rust-anything) and
[anything-go](https://github.com/fedeclavero/anything-go), both MIT licensed.
`paritygate` shares no code with either project.

## 中文简介

`paritygate` 按单元记录旧新源码映射、范围、依赖、用例与证据，并比较命令、
JSON、二进制帧、PNG 或 HTTP 结果。`ledger` 只列清单，`gate` 只证明已运行用例的
结果；未运行、阻塞和范围待定不算通过。`capture` 可供离线回放，但录制文件
包含原始响应，必须使用安全数据并保存在私有位置。多组件迁移的覆盖、可比性、
证据时效和全量验收约束见[迁移治理与证据约束](docs/migration-governance.md)。

## License

MIT. See [LICENSE](LICENSE).

### Invocation evidence and strict manifest gate

The development CLI supports an explicit strict manifest gate. A strict run
requires every unit in its declared manifest to pass; pending and excluded
units make the strict gate fail. It refuses `--unit` selection, requires source/target provenance
declarations, a bound runtime contract (loopback HTTP or process), a fresh
nonempty test report and a new invocation-owned evidence directory. It still does **not** discover missing
business requirements or prove equal data, authorization, untracked runtime
dependencies, external state or user acceptance. Use a dedicated reviewed
manifest containing all requirements for one vertical feature; a `--full`
result is full only for that manifest, not for the entire migration program.

For one-feature-at-a-time work, add `feature: {id: ..., required_states: [...]}`
and assign every unit a nonempty `states` list. Every listed state must be
covered, and units may not name unlisted states. Close it with `gate --full
--feature ID` and the usual fresh test, runtime and run evidence. Pending and
excluded units still prevent a full pass. A feature may additionally declare `required_tests` as exact JUnit testcase `name` attributes. A full gate and `verify-run` reject missing or duplicate required names, regardless of the test command's `--min` value. Selection-only test bundles remain useful for iteration but cannot satisfy a feature requiring other names. Test names prove reported execution only: authors must independently review the test implementation, fixture, service identity, assertions and completeness of the list. Partial `--unit` gates remain useful
for fast iteration, but are not feature completion. Reviewers must determine
whether the required state list is complete; this mechanism cannot discover an
omitted requirement or stop work outside paritygate.

`parity tests --root DIR --config parity.yaml --runtime-contract FILE --test-input FILE ... --min N
--evidence-dir NEW_DIR -- COMMAND ... {report}` runs a command that writes a
fresh JUnit XML file to `{report}`. It rejects zero tests, fewer than `--min`,
any reported skip/failure/error, missing/malformed reports, failed commands or
changes to declared inputs. `--config` binds the tests to the manifest, and at least one
`--test-input` is required when the test evidence is used for a strict gate.
List the test adapter and its relevant dependencies
with `--test-input`; unlisted dependencies are not automatically discovered.
Output and JUnit XML may contain sensitive data; use isolated synthetic data
and protect the owner-only evidence directory. `parity verify-tests --dir TEST_DIR --root DIR --config parity.yaml
--runtime-contract FILE` checks that the test report, declared test sources,
manifest inputs, engine and bound runtime still match before running any gate.
JUnit validation requires testcases directly inside a testsuite and checks
declared counts for every nested suite. Suite-level errors and failures,
disabled cases, unknown statuses and ambiguous duplicate attributes cannot be
silently treated as a successful test run.

A version-1 HTTP runtime contract is JSON with `probes` containing unique `id`,
credential-free literal loopback HTTP `url` (no query or fragment), and the
lowercase SHA-256 of the complete expected response. Each compared HTTP side
must match the origin of a probe with its explicit `role` (`baseline` or
`candidate`) and `base_env`: the named environment variable must equal that
probe's origin during both tests and gate execution. Probe-only contracts cannot
bind command cases. Existing contracts without both roles must be updated before
they can bind cases or satisfy a full gate. This checks the declared variable
and case origin; it cannot prove that arbitrary test code actually uses that
variable or that a probe identifies the deployed binary. The response must be HTTP
200, at most 8 MiB, without redirects. The same contract is checked before and
after the gate; the response digest is a narrowly scoped identity check, not
proof of the executable, database, permissions, or a trusted remote deployment.
Do not derive an expected digest from an unverified service and call it proof.
Version-2 process contracts instead bind exact commands, explicit artifacts and
non-inherited environments; their classpath and offline limitations are in
[Java-to-Go comparison](docs/java-migration.md#process-and-artifact-identity).
Neither runtime contract can be combined with `--offline`: existing captures
do not bind the runtime that produced the baseline.
Runtime-bound gates bind the exact parsed case bytes and manifest to validation,
the run snapshot and execution. A replacement between these steps is an
execution error, not a match. `parity tests` and evidence verification also
reject a case or manifest snapshot different from what was validated.

For example, the two case URLs in the HTTP example above can be bound with:

```json
{"version":1,"probes":[
  {"id":"old","role":"baseline","url":"http://127.0.0.1:8081/identity","base_env":"PARITY_OLD_URL","sha256":"REPLACE_WITH_REVIEWED_RESPONSE_SHA256"},
  {"id":"new","role":"candidate","url":"http://127.0.0.1:8082/identity","base_env":"PARITY_NEW_URL","sha256":"REPLACE_WITH_REVIEWED_RESPONSE_SHA256"}
]}
```

Set each environment variable to the corresponding origin and replace both
placeholder digests with independently verified lowercase SHA-256 values.

`parity gate --full --root DIR --config parity.yaml --runtime-contract FILE
--test-evidence TEST_DIR --run-evidence NEW_DIR` binds the current engine,
manifest, declared baseline/candidate inputs, test report and runtime contract
to reports in a new private directory. Every included case needs declared
baseline and candidate inputs. A command case must set `require_exit_zero` or
an explicit `allow_nonzero_reason` when a nonzero exit is the behavior under
comparison. `--no-evidence-write` preserves the existing baseline evidence cache.
`parity verify-run --dir NEW_DIR --root
DIR --config parity.yaml --runtime-contract FILE` rechecks these declarations,
report digests and the runtime and returns the original gate result. The
bundles detect ordinary drift, not malicious rewriting or an input that changes
and is restored between checks. Selected runs remain available without
`--full`; legacy root reports remain available with `--report`.
