# paritygate

[![CI](https://github.com/mate1983/paritygate/actions/workflows/ci.yml/badge.svg)](https://github.com/mate1983/paritygate/actions/workflows/ci.yml)

**Prove a port behaves like the original — one unit at a time.**

`paritygate` runs the original implementation and your port against the same
recorded cases, diffs the results, and returns a gate exit code you can wire
into a Makefile, CI or an AI coding agent. A unit is done only when every case
matches.

It is language-agnostic by design: the baseline and the candidate are just
commands. That makes it usable for Java→Go, Python→Go, legacy-service→rewrite,
or any migration where the old behavior is still runnable.

## Status

v0.1 ships two comparators:

| comparator | compares |
|---|---|
| `exec` (default) | exit status, stdout bytes, stderr bytes |
| `json` | exit status, stderr bytes, stdout as JSON (numbers compare by value, so `1`, `1.0` and `1e0` are equal) |

HTTP, DOM and binary-frame comparators are on the roadmap.

## Install

```sh
go install github.com/mate1983/paritygate/cmd/parity@latest
```

Or build from source:

```sh
git clone https://github.com/mate1983/paritygate
cd paritygate
make build      # bin/parity
```

## Quick start

```sh
cd examples/exec-demo
parity doctor                       # check that commands resolve
parity units                        # dependency-ordered unit list
parity gate --unit demo-echo        # exit 0
parity gate --unit demo-mismatch    # exit 1, on purpose
```

Use it in a project:

```sh
cd /path/to/project
parity init                         # writes parity.yaml and cases/
$EDITOR parity.yaml                 # add units
parity gate --report                # runs every unit, writes a report
```

## Exit codes

| code | meaning |
|---|---|
| `0` | every selected case matched |
| `1` | at least one case differs |
| `2` | invalid input, missing or stale evidence, or a case did not run |

The same three codes apply to every command that gates work, so a shell script
or an agent can branch on them without parsing output.

## Manifest

`parity.yaml` lives at the project root:

```yaml
version: 1
units:
  - id: alarm-list
    title: alarm list JSON contract
    deps: [device-projection]        # units must pass first
    cases: cases/alarm-list.jsonl
    evidence: [docs/evidence/alarm-list.md]

  - id: device-projection
    cases: cases/device-projection.jsonl
```

Units are gated in dependency order. Cycles, unknown dependencies and duplicate
ids are rejected before anything runs.

## Cases

One JSON object per line:

```json
{"id":"default-page","compare":"json","timeout_ms":5000,"inputs":["fixtures/alarm.json"],
 "baseline":{"argv":["./legacy/bin/alarm-api","--page","1"]},
 "candidate":{"argv":["./bin/alarm-api","--page","1"]}}
```

- `argv[0]` without `/` is resolved on `PATH`; with `/` it is resolved against
  the project root (or `dir`).
- `inputs` lists files whose sha256 is recorded in `.parity/fingerprints.json`.
  If an input changes, the case is reported as stale and the gate returns `2`
  until you rerun with `--refresh-evidence`.
- `compare` is `exec` or `json`.

## What a diff contains

Diffs never include recorded values. You get the stream name, JSON path, byte
lengths, hashes and type names:

```text
stdout: bytes 12 != 13, first difference at 11, sha256 a948904f/ecf701f7
json $.data.rows[0].temp: number != string
json $.data.rows: array length 2 != 3
```

`mismatches.jsonl` follows the same rule, so reports can be committed without
leaking the business data used during recording.

## Commands

```text
parity init   [--root DIR] [--force]
parity units  [--root DIR] [--config FILE] [--json]
parity gate   [--root DIR] [--config FILE] [--unit ID ...] [--report] [--refresh-evidence]
parity doctor [--root DIR] [--config FILE]
parity version
```

`--root` defaults to `.`; the manifest defaults to `parity.yaml` under it.

## Design rules

1. **The original is the oracle.** Cases encode observed behavior, not opinions.
2. **Only matching cases count.** A unit passes when every case matches.
3. **Evidence has a fingerprint.** Recordings go stale; stale gates return `2`.
4. **Diffs are safe to share.** No values, only locations and shapes.
5. **Units are ordered.** Dependencies decide what runs next.

## Roadmap

- HTTP comparator: method, URL, status, selected headers, JSON body.
- Binary-frame comparator for device protocol migrations.
- DOM/state comparator for UI parity.
- `capture` / `compare` split so evidence can be recorded once and replayed
  offline.
- Read-only MCP server (`units`, `compare`, `gate`) so agents cannot claim a
  unit is done without running the gate.
- Per-unit report card and a GitHub Action.

## Development

```sh
make check      # vet, tests, gofmt
make demo       # passing example
make demo-fail  # failing example (exit 1)
```

## Acknowledgments

The unit/case/gate model was inspired by
[rust-anything](https://github.com/erkamyaman/rust-anything) and
[anything-go](https://github.com/fedeclavero/anything-go), both MIT licensed.
`paritygate` shares no code with either project.

## 中文简介

`paritygate` 用同一组录制用例同时运行原实现和迁移后的实现，按单元比较结果，
用 0/1/2 三种退出码把"迁移是否完成"变成可执行的门禁。比较结果只记录位置、
长度、哈希和类型，不记录业务值，可以安全入库。

## License

MIT. See [LICENSE](LICENSE).