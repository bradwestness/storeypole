# Roadmap

## Full VerifiedMark Core 0.2 conformance

- Expand structural validation and the release-fixture gate for portable expressions, typed example cells, and diagrams. Add end-to-end Go implementations for the release fixtures and verify the required stages in CI.
- Extend named-type refinement to additional Go method call forms and define the Go boundary for executable federated calls. Extend dependency checks to the chosen ABI, profile manifests, and imported named types.
- Extend the Go execution and proof model for additional SSA operations and record and wrapper mappings. Add concurrency and raw network bindings with deterministic fixtures.
- Complete the conformance matrix and verify every required stage before removing the partial marker. Track the [upstream Go profile draft](https://github.com/bradwestness/verifiedmark/blob/main/profiles/go.md) as it develops.
