# Conformance

Storeypole ships a portable VerifiedMark Core parser and a verifier for its draft Go profile. The parser tests run against the official VerifiedMark 0.2.0 Core fixture corpus. The verifier checks the supported Go subset and marks its JSON reports with `extensions.partial_conformance`.

Full verification conformance is open. Track the supported checks and remaining Core verification stages in the [conformance notes](https://github.com/bradwestness/storeypole/blob/main/CONFORMANCE.md).
