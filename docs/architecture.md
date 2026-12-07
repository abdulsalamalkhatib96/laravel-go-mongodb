# Architecture and release gates

## Design

`Laravel Package -> application-scoped Service -> pooled official Driver -> Repository[T] -> Query[T]`.

Keep the BSON/driver semantics intact. No global default connection, no SQL translation, no reflection-based active record, and no hidden writes. Core repositories are explicit about database errors and operation types. Query branches copy the outer filter and sort slices; BSON values are immutable by caller contract. Explicit contexts flow through transactions and driver calls. The service lazily initializes its pool to avoid opening connections during repeated framework registration.

## Roadmap

| Phase | Scope | Release gate |
|---|---|---|
| 0.1 | Typed CRUD, filters, indexes, aggregation, transactions, ObjectID pages, service registration | Compile with real dependencies; unit/integration tests; verify Laravel registration, replica-set transaction tests, shutdown lifecycle; commit go.sum |
| 0.2 | Named connections, scopes, soft deletes, timestamps, bulk writes (including restricted ID upsert) | Concurrency and query behavior tests; verify CI on this commit |
| 0.3 | HasMany, HasOne, BelongsTo, pivot BelongsToMany, explicit batched eager loading, synchronous before/after model write observers | Verify relation batching, scope visibility, cardinality, event veto/partial results and transaction semantics |
| 0.4 | Projections, cursor streaming, atomic find-and-update; Mongo-specific migrations with persistent distributed lock, dirty journal, explicit recovery, schema/index reconciliation and rollback | Verify concurrent migration exclusion, dirty recovery, index conflict handling, and atomic query behavior |
| 1.0 candidate | After-commit callbacks, command integration, explicit host close helper, grouped filters, morph-to relationships, migration/security docs | Replica-set CI, gofmt, go.sum, framework lifecycle verification, benchmarks, version matrix and release review |

No release tag until compilation and the relevant checks pass. MongoDB driver compatibility is not equivalent to full PHP ODM compatibility. Do not automatically create/drop indexes at application boot or silently rewrite model IDs. For financial operations, document idempotency, write concern, Decimal128 arithmetic/rounding and transaction boundaries before production use.
