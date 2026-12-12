# Java-to-Go synthetic example

`LegacyProbe.add(int, int)` / `subtract(int, int)` and the Go candidate implement
the same synthetic 32-bit operations, including overflow. The integration test compiles the actual
Java class and [ParityOracle](../../adapters/java/ParityOracle.java) in a private
temporary directory, builds the Go candidate, runs a real nonempty JUnit test,
then runs a strict process-bound gate over two methods and three cases. It also
checks stale Java bytecode, an unbound command, a deliberately wrong Go result,
and dependency blocking.

```sh
go test ./internal/cli -run '^TestJavaToGoStrictProcessGateAndStaleEvidence$' -count=1 -v
```

The test requires a JDK with `java` and `javac`. If either is missing, Go marks
the integration test skipped; a skip is not evidence of a Java/Go match. This
synthetic example does not identify a production JVM, deployment, or business
behavior. See [Java-to-Go comparison](../../docs/java-migration.md) for the
adapter protocol, runtime contract and evidence limits.
