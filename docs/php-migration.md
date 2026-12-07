# Migrating from Laravel PHP

This is a Go ODM, not a syntax-compatible Eloquent port. Convert one bounded
module at a time; keep production data and index definitions unchanged until
the new behavior is verified.

| Laravel PHP | Laravel Go MongoDB |
| --- | --- |
| MongoDB model | BSON-tagged struct + Collection[T] |
| Model::where(...)->get() | repo.Query().Where(...).Get(ctx) |
| Model::find($id) | repo.Find(ctx, id) |
| with(...) | EagerLoad and typed HasMany/BelongsTo loaders |
| SoftDeletes | WithSoftDeletes() |
| global scope | WithGlobalScope (not authorization) |
| DB::transaction | service.Transaction(ctx, fn) |
| observer after commit | ModelObserver.AfterCommit / transactional outbox |
| migrate | laravel mongodb:migrate |

Preserve existing _id BSON types, tenant filters, decimal scale and rounding,
UTC timestamps, unique/partial indexes, and transaction boundaries. Decode
legacy documents into representative structs before switching writes. Test
dual-read parity, duplicate keys, conditional balance updates, concurrent
withdrawals and rollback behavior. Avoid dual writes without an explicit
idempotency and reconciliation design. Use a replica set for transactions.
Never interpret a post-commit callback error as a failed mutation.
