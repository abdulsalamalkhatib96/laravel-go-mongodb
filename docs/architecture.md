# Architecture and release gates

## Design

`Laravel Package -> application-scoped Service -> pooled official Driver -> Repository[T] -> Query[T]`.

Keep the BSON/driver semantics intact. No global default connection, no SQL translation, no reflection-based active record, and no hidden writes. Core repositories are explicit about database errors and operation types. Query branches copy the outer filter and sort slices; BSON values are immutable by caller contract. Explicit contexts flow through transactions and driver calls. The service lazily initializes its pool to avoid opening connections during repeated framework registration.

## Roadmap

| Phase | Scope | Release gate |
|---|---|---|
| 0.1 | Typed CRUD, filters, indexes, aggregation, transactions, ObjectID pages, service registration | Compile with real dependencies; unit/integration tests; verify Laravel registration, replica-set transaction tests, shutdown lifecycle; commit go.sum |
| 0.2 | Named connections, scopes, soft deletes, timestamps, bulk writes (including restricted ID upsert) | Concurrency and query behavior tests; verify CI on this commit |
| 0.3 | Projections, streaming, atomic find-and-update; explicit relationships and batch eager loading; model events and hooks | Avoid N+1, define transaction hook semantics |
| 0.4 | Mongo-specific migrations with distributed lease, schema/index reconciliation, rollback policy | Crash/retry and concurrent migration testing |
| 1.0 | Stable API, real-world migration examples, compatibility and security review | Race tests, performance baselines, version matrix, documented limitations |

No release tag until compilation and the relevant checks pass. MongoDB driver compatibility is not equivalent to full PHP ODM compatibility. Do not automatically create/drop indexes at application boot or silently rewrite model IDs. For financial operations, document idempotency, write concern, Decimal128 arithmetic/rounding and transaction boundaries before production use.
