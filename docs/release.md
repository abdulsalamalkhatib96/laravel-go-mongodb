# Release gates

The first public release is planned as v0.9.0 (beta). Do not publish v1.0.0 before reviewing
the exact commit and checking all required CI jobs.

- Go module dependencies must be committed and go mod tidy must produce no diff.
- Vet, race, formatting, standalone MongoDB and replica-set transaction tests.
- Laravel command/lifecycle integration, retry/cancellation tests.
- Dependency vulnerability scan; triage any findings.
- Benchmarks and documented limits; no performance claims without results.
- Manual review of public API, security boundaries and breaking changes.
- Migration recovery rehearsal and application-specific staging verification.

Compatibility target: Go 1.27.x, Laravel Go v0.2.0, MongoDB Go driver v2.10.1,
MongoDB server 7.0 and 8.0. Only combinations with successful CI evidence
are tested; other versions are not certified. Laravel Go is pre-1.0, so
upstream changes can require integration updates.

The first v0.9.0 release is authorized by the explicit release commit and published only after all jobs in that commit's CI run succeed. Subsequent releases use the manual release workflow, which verifies a successful Go CI run on the selected exact main commit. The operator must complete the appropriate manual review first. Never move or reuse a published tag.

See [benchmark procedure](benchmarks.md) for reproducible measurements.
