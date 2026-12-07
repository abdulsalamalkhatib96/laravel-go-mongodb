# Release gates

Do not publish v1.0.0 until the following are confirmed:

- All CI checks on the exact release commit; commit go.sum and verify module graph.
- Standalone and replica-set integration tests; cancellation and transaction retries.
- Framework command registration and host lifecycle integration tests.
- API compatibility review (Go module semver), documented breaking changes.
- Security review and dependency vulnerability scan.
- Performance benchmarks with representative data and query plans.
- Tested compatibility matrix for supported Go, Laravel Go and MongoDB versions.
- Review migration recovery procedure and run the PHP migration guide on a staging copy.

Baseline declared in go.mod: Go 1.27, Laravel Go v0.2.0, MongoDB Go driver
v2.10.1. CI targets MongoDB 8.0. Other combinations are not certified.
