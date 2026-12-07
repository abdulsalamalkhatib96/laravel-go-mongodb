# Changelog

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
