# Java-to-Go comparison

These development features inventory Java source and compare selected methods
against a separately written candidate. They do not translate code, discover
every runtime dependency, or establish application, deployment or release
equivalence. Run only trusted code in explicitly authorized, isolated test
environments. Java methods, constructors and class initializers can write data
or call external systems; the oracle is not a sandbox.

## Read-only source inventory

```sh
parity java-inventory --root /path/to/java-repository > inventory.json
```

The command compiles its fixed parser helper in a private temporary directory;
annotation processing is disabled and the subprocess environment excludes
inherited classpaths, Java agents and JVM option variables. This does not make
an arbitrary supplied Java executable a sandbox.
it parses source without compiling or loading the inventoried application and
never writes to its source tree. A JDK with `java` and `javac` is required;
`--java` and `--javac` select them explicitly. Java 8 `tools.jar` is supported.
The JSON output is `paritygate/java-inventory@1`: root-relative paths, source
SHA-256, nearest Maven/Gradle module, main/test/other source set, package,
named types, fields, method signatures, modifiers, annotations and line
numbers. Annotation arguments, initializers and method bodies are omitted.

The list is **candidate discovery**, not coverage or proof of deployment.
Reflection, generated sources, dynamic registration, callers, method effects,
Git revisions and deployed artifacts need separate review. The output names
candidate directory names and the concrete root-relative `excludedDirectories`,
and counts skipped symlinks. Conventional build directories are excluded at the
repository root or a detected module root; Java source packages with the same
names are retained. The scan does not
apply `.gitignore`, so ignored or untracked source files can be included. An empty
inventory or any unreadable, oversized, changed or syntactically invalid Java
file returns exit 2. A JDK too old for the source syntax can report parse
errors. Retain partial output only as an incomplete inventory. Review source
and target revisions and worktree state independently, and protect inventory
output: identifiers can themselves be sensitive.

## Java oracle and candidate adapter

Compile [ParityOracle.java](../adapters/java/ParityOracle.java) together with,
or against, the fixed original Java classes and reviewed dependencies in an
isolated build directory. The original repository remains read-only. Use an
explicit classpath; do not substitute extracted methods or stubs without
recording their scope and justification. The oracle accepts public static
methods, or public instance methods with a public no-argument constructor and
an explicit list of instance fields to observe:

```text
java -cp CLASSPATH ParityOracle CLASS METHOD static TYPE...
java -cp CLASSPATH ParityOracle CLASS METHOD instance:FIELD,FIELD TYPE...
```

There is one input line per argument. Each line is standard Base64: primitive
numbers and booleans encode their ASCII text; `byte[]` encodes the raw bytes;
`String` and `char` encode UTF-16 big-endian code units. A line containing
only `-` means null for a supported reference type. No arguments means empty
stdin. For example, `Mg==\nNQ==\n` supplies the two integers 2 and 5.

Supported argument, return and observed-field types are Java primitives,
`String`, `byte[]`, `java.math.BigDecimal` and `java.util.Date`; `void` is
supported as a return. Unsupported types, invalid input, missing methods or
fields, an unobservable instance, and adapter failures exit nonzero. For
objects or constructors needing richer setup, write a narrow, reviewed static
Java bridge that calls the real class and exposes the meaningful state. Do
not treat the bridge's projection as proof of unobserved state or side effects.

The JSON result distinguishes return from thrown exception and includes typed
post-call arguments, explicitly selected post-call receiver fields, and Base64
stdout/stderr. Strings preserve UTF-16 code units, including unpaired
surrogates. Floating-point values are raw IEEE bits; `BigDecimal` includes
unscaled value and scale; `Date` uses epoch milliseconds. These representations
do not silently equate different values. Other object state, global state,
files, databases, messages and asynchronous outcomes need separate assertions.
The helper uses the startup stream-encoding properties of standard OpenJDK
streams for each captured channel; its JSON envelope is UTF-8. A JVM agent or
embedding application that replaces the original streams or changes these
properties before the oracle starts is not identified by this mechanism. The
runtime and stream configuration must be reviewed for the intended baseline.

The Go candidate adapter must accept the same input and output the same
envelope while calling the real Go implementation. Set the following on each
case:

```json
{"id":"add","compare":"json","adapter_contract":"java-oracle-v1","require_exit_zero":true,"stdin":"Mg==\nNQ==\n","inputs":["legacy/LegacyProbe.java","adapter/ParityOracle.java"],"candidate_inputs":["candidate/main.go","candidate/bin"],"baseline":{"argv":["/absolute/path/to/java","-cp","/absolute/path/to/classes","ParityOracle","LegacyProbe","add","static","int","int"]},"candidate":{"argv":["/absolute/path/to/candidate/bin"]}}
```

Paths are placeholders. `adapter_contract` validates both envelopes before
comparison: malformed, empty, ambiguous or unsupported output is an execution
error, not `DIFF` or `PASS`. It requires `json` and `require_exit_zero`, and
does not permit ignored paths or array sorting. Genuine output differences
remain `DIFF`. Captures contain raw results and must remain private. A
synthetic end-to-end Java/Go example and its executable test are in
[examples/java-demo](../examples/java-demo/README.md).

## Process and artifact identity

For a strict process-only run, a version-2 runtime contract binds each exact
baseline and candidate command, executable SHA-256, declared
artifact files or directory trees, and the exact non-inherited environment for
each side. Use `parity artifact-digest --path FILE_OR_DIRECTORY` to calculate a
`kind` and `sha256` for a regular file or a nonempty directory tree. Tree hashes
include sorted relative names, directories and file content hashes; symlinks
and special files are refused. Every classpath entry of a Java oracle must be
an explicit absolute path declared as a file or complete tree artifact.

```json
{
  "version": 2,
  "processes": [
    {
      "role": "baseline",
      "argv": ["/absolute/path/to/java", "-cp", "/absolute/path/to/classes", "ParityOracle", "LegacyProbe", "add", "static", "int", "int"],
      "sha256": "REPLACE_WITH_EXECUTABLE_SHA256",
      "artifacts": [{"path": "/absolute/path/to/classes", "kind": "tree", "sha256": "REPLACE_WITH_TREE_SHA256"}],
      "environment": {"TZ": "UTC"}
    },
    {
      "role": "candidate",
      "argv": ["/absolute/path/to/candidate/bin"],
      "sha256": "REPLACE_WITH_EXECUTABLE_SHA256",
      "artifacts": [{"path": "/absolute/path/to/candidate/bin", "kind": "file", "sha256": "REPLACE_WITH_EXECUTABLE_SHA256"}],
      "environment": {"TZ": "UTC"}
    }
  ]
}
```

Replace all placeholders with reviewed values. Contract environment variables
are the complete environment passed to each comparison process; case-level
environment overrides are rejected. Never put credentials in a contract.
Every selected case must use the exact declared commands; a Java oracle uses
the direct `java -cp CLASSPATH ParityOracle ...` form. Version-2 contracts do
not bind HTTP cases. Neither runtime contract can be combined with `--offline`:
existing captures do not identify the runtime that produced them. Version-1 HTTP contracts bind
both case origins to separately role-declared probes; they cannot bind command
cases or prove process and artifact identity.

Add another process entry for each distinct baseline or candidate command,
including different Java methods or Go adapter arguments. Each role must have
at least one entry, and duplicate role/command pairs are rejected. The
contract supports up to 256 entries within its 64 KiB size limit; repeated
artifact paths are fingerprinted once per verification.

The contract and every declared executable and artifact are checked before and
after execution and again by `verify-run`. It does **not** discover undeclared
JVM libraries, agents, configuration, native libraries, databases or external
state, or prove that a binary was built from the declared source. Inventory and
bind the relevant JDK runtime files, adapter, classes/JARs, candidate and
build provenance separately. A process can start other processes or mutate
state; exact command binding is not a sandbox. An input that changes and is
restored between checks may evade these checks.

The case file digest covers the same bytes parsed during runtime validation;
the run snapshot and executed cases must match it. The manifest digest likewise
covers the bytes used to select units. Replacement between validation, snapshot
and execution is rejected; a full-run verification reselects the full manifest.
These checks do not bind arbitrary external test code to a service or detect a
change that occurs and is restored entirely between checks.

`gate --full` still requires a complete declared manifest, source and target
references, fresh nonempty test evidence and a new private run-evidence
directory. `parity tests` must run real tests that write a JUnit report; a
fabricated or empty report is not evidence. A full manifest pass is not full
migration coverage, user acceptance or deployment identity.

```sh
parity tests --root PROJECT --config parity.yaml --runtime-contract CONTRACT \
  --test-input TEST_SOURCE --evidence-dir NEW_TEST_DIR -- TEST_COMMAND '{report}'
parity gate --root PROJECT --full --runtime-contract CONTRACT \
  --test-evidence NEW_TEST_DIR --run-evidence NEW_RUN_DIR
parity verify-run --root PROJECT --dir NEW_RUN_DIR --runtime-contract CONTRACT
```

`TEST_COMMAND` must actually execute the intended tests and write their JUnit
report to the substituted `{report}` argument. Declare every relevant test
source and dependency; command success or a test name alone cannot establish
assertion quality or coverage.

## Aggregate nodes

Use `kind: aggregate` only for a genuine rollup of explicitly declared
dependencies. It must have at least one dependency and cannot have cases or
claim feature states. With provenance required, its source and target
declarations are still required. In a gate, it reports `AGGREGATE_PASS` only
when every selected prerequisite passed; it has no case of its own and is not
counted among passing behavior units. Failed, pending, excluded, stale or
unrun prerequisites block it. Selection also selects its transitive
prerequisites. An aggregate cannot make an empty run pass.

Capture reports `AGGREGATE_CAPTURED` after its prerequisites are captured and
does not create a capture for the aggregate. Do not reclassify a behavior that
lacks evidence as an aggregate merely to pass a gate. The reviewer remains
responsible for the completeness of the declared dependencies.
