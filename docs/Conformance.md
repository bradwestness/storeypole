# Conformance

Storeypole ships a portable VerifiedMark Core parser and a verifier for the upstream Go profile draft `verifiedmark-go/0.1`. The parser accepts all 10 valid fixtures and rejects all 23 invalid fixtures from the VerifiedMark 0.2.0 Core release. Tests also validate emitted ASTs and verification reports against the v0.2 schemas. The verifier checks the supported Go subset and marks its JSON reports with `extensions.partial_conformance`. The documented Go checks include interface refinement, record invariants, state machines, virtual host scenarios, fuzzing, and simulation replay.

Full verification conformance is open. Track the supported checks and remaining Core verification stages in the [conformance notes](https://github.com/bradwestness/storeypole/blob/main/CONFORMANCE.md).
