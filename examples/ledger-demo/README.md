# Source-to-target ledger example

This example uses synthetic data and two small demonstration scripts. It does
not contain a real device protocol or production baseline.

`telemetry-value` has declared source and target references plus two cases.
`device-history` has pending scope, and `legacy-admin` is excluded with a
reason. List the inventory without running anything:

```sh
parity ledger --root examples/ledger-demo
```

Run only the included unit and generate a report that still lists the other
units:

```sh
parity gate --root examples/ledger-demo --unit telemetry-value --require-provenance --report
```

The entire manifest cannot pass while `device-history` is pending. Passing this
example proves only the two synthetic cases; it does not prove protocol,
database, UI, device or production compatibility.
