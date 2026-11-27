# paritygate

[![CI](https://github.com/mate1983/paritygate/actions/workflows/ci.yml/badge.svg)](https://github.com/mate1983/paritygate/actions/workflows/ci.yml)

**Prove a port behaves like the original — one unit at a time.**

`paritygate` runs the original implementation and your port against the same
recorded cases, diffs the results, and returns a gate exit code you can wire
into a Makefile, CI or an AI coding agent. A unit is done only when every case
matches.

It is language-agnostic by design: a baseline or candidate is a command or an
HTTP request. That makes it usable for Java→Go, Python→Go,
legacy-service→rewrite, device-protocol replays, or any migration where the old
behavior is still runnable.

## Status

v0.2 ships four comparators, offline capture and a read-only MCP server:

| comparator | compares |
|---|---|
| `exec` (default) | exit status, stdout bytes, stderr bytes |
| `json` | exit status, stderr bytes, stdout as JSON (numbers compare by value, so `1`, `1.0` and `1e0` are equal) |
| `frame` | exit status, stderr, stdout as binary bytes with a hex offset |
| `http` | status, selected headers, JSON or byte body |

`json` and `http` also support ignored paths and order-insensitive arrays.
`capture` records baselines once so `gate --offline` can replay them.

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

cd ../frame-demo
parity gate --unit demo-frame-json  # binary frame -> JSON projection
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

- `compare` is `exec` (default), `json`, `frame` or `http`.
- `argv[0]` without `/` is resolved on `PATH`; with `/` it is resolved against
  the project root (or `dir`).
- `inputs` lists files whose sha256 is recorded in
  `.parity/evidence/<unit>.json`. If an input changes, the case is reported as
  stale and the gate returns `2` until you rerun with `--refresh-evidence` or
  `parity capture`.
- `ignore_paths` skips JSON paths during `json`/`http` comparison. A trailing
  `*` matches a prefix: `$.data.serverTime` or `$.data.trace*`.
- `sort_arrays: true` compares arrays as multisets, hiding incidental row order.
- `timeout_ms` defaults to 30000.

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

### HTTP cases

```json
{"id":"alarm-list","compare":"http",
 "baseline":{"http":{"method":"GET","url":"http://127.0.0.1:8081/api/alarm?page=1","headers":{"Accept":"application/json"}}},
 "candidate":{"http":{"method":"GET","url":"http://127.0.0.1:8082/api/alarm?page=1","headers":{"Accept":"application/json"}}},
 "compare_headers":["content-type"],
 "ignore_paths":["$.data.serverTime","$.trace*"],
 "sort_arrays":true}
```

Headers are compared only when listed in `compare_headers`, which avoids
`Date`, `ETag` and other volatile noise. A non-2xx status is data, not an error.
A non-JSON body is compared as bytes.

## Capture and offline replay

`gate` normally executes both sides. To record the original once and replay it
later:

```sh
parity capture --unit alarm-list     # runs baselines, writes .parity/captured/<unit>.json
parity gate --offline                # candidate live, baseline from the capture
```

`capture` also refreshes input fingerprints. `gate --offline` returns `2` when
a unit has no capture or a captured case is missing, so you cannot silently
pass without evidence. HTTP and command cases are both supported.

## MCP server (read-only)

```sh
parity mcp --root /path/to/project
```

It speaks newline-delimited JSON-RPC over stdio and exposes three tools:

| tool | purpose |
|---|---|
| `units` | list units in dependency order |
| `compare` | run one unit (optionally one case) and return diffs |
| `gate` | run units and return exit `0`/`1`/`2` |

The tools never write fingerprints, captures or reports. They do execute the
configured commands, so point them at an isolated candidate.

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

Diffs never include recorded values. You get the stream name, JSON path, byte
lengths, hashes and type names:

```text
stdout: bytes 12 != 13, first difference at 11, sha256 a948904f/ecf701f7
frame stdout: bytes 2 != 3, first difference at 2 (0x2), sha256 3e3f4a/9b9c0d
json $.data.rows[0].temp: number != string
json $.data.rows: array length 2 != 3
header content-type: header differs
```

`mismatches.jsonl` follows the same rule, so reports can be committed without
leaking the business data used during recording.

## Commands

```text
parity init    [--root DIR] [--force]
parity units   [--root DIR] [--config FILE] [--json]
parity capture [--root DIR] [--config FILE] [--unit ID ...]
parity gate    [--root DIR] [--config FILE] [--unit ID ...] [--report] [--refresh-evidence] [--offline]
parity doctor  [--root DIR] [--config FILE]
parity mcp     [--root DIR] [--config FILE]
parity version
```

`--root` defaults to `.`; the manifest defaults to `parity.yaml` under it.

## Design rules

1. **The original is the oracle.** Cases encode observed behavior, not opinions.
2. **Only matching cases count.** A unit passes when every case matches.
3. **Evidence has a fingerprint.** Recordings go stale; stale gates return `2`.
4. **Diffs are safe to share.** No values, only locations and shapes.
5. **Units are ordered.** Dependencies decide what runs next.
6. **Captured baselines are replayable.** Offline gates compare against
   recorded evidence, never against a missing original.

## Roadmap

- DOM/state comparator for UI parity.
- Per-unit report card and a GitHub Action.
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

`paritygate` 用同一组录制用例同时运行原实现和迁移后的实现，按单元比较结果，
用 0/1/2 三种退出码把"迁移是否完成"变成可执行的门禁。支持命令输出、JSON、
二进制帧和 HTTP 响应四种比较方式；可以先用 `capture` 录制原实现，再用
`gate --offline` 离线回放。比较结果只记录位置、长度、哈希和类型，不记录业务
值，可以安全入库。只读 MCP 服务让 agent 必须先过门禁再声称完成。

## License

MIT. See [LICENSE](LICENSE).