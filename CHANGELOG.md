# Changelog

## v0.11.0-beta.1 — Beta

Managed transactions now check ownership and session state before running after-commit callbacks. The driver rejects unacknowledged connections and redacts service diagnostics. Migrations distinguish an existing collection from one created by the current operation and support reconciliation after a lost acknowledgement.

Use acknowledged writes. Rehearse migrations with the target role grants and migration history on staging. After-commit callbacks are process-local. MongoDB 7 and 8 are the integration targets with Go driver v2.10.1.

## v0.10.0 — Public beta

- Typed cursor streaming, eager-loaded ObjectID pages, cancellation, bounded concurrent scans and comparative driver benchmarks. Updated security dependencies.
- Tested by the full existing CI matrix on the release commit, including vulnerability checks.
- Pre-1.0 API; not an independent security audit or production certification.

## v0.9.0 — First public beta

Independent MongoDB ODM for Laravel Go v0.2.0, using the official MongoDB Go Driver v2.10.1.

### Included

- Typed repositories, BSON models, fluent filters, CRUD, bulk writes, conditional atomic updates, projections, streaming and ObjectID keyset pagination.
- Named connections, connection pooling, opt-in soft deletes, timestamps and global/local scopes.
- Batched HasOne, HasMany, BelongsTo, BelongsToMany and polymorphic relationship loaders.
- Model write observers and transaction-aware in-process after-commit callbacks.
- Schema and index planning, MongoDB migrations, persistent locking, rollback, dirty recovery and Laravel console commands.
- Managed host lifecycle, documented security boundaries and PHP migration guide.

### Compatibility and validation

Go 1.27.x, Laravel Go v0.2.0, MongoDB Driver v2.10.1 and MongoDB Server 7.0/8.0. CI includes dependency checks, vet, race and integration tests, replica-set transaction tests, benchmark smoke runs and dependency vulnerability scanning.

### Beta limitations

API stability is not promised until v1.0. No independent security audit or production certification. Global scopes are not authorization. Raw driver operations bypass policy and observers. In-process callbacks are not durable; use a transactional outbox for critical external effects. Migration callbacks may perform non-atomic DDL; recovery requires explicit operator review. See README and security guidance.
