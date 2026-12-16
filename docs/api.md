# Public API contract

The package uses BSON-tagged structs, explicit typed repositories and contexts.
It does not implement Eloquent or SQL ORM interfaces.

| Area | API |
| --- | --- |
| Laravel host | New, Package.WithMigrations, From, RunApplication, CloseApplication |
| Connections | NewService, Connection, Client, Database, Ping, Service.Transaction, Close |
| Documents | Collection[T], Create, InsertMany, Find, UpdateByID, DeleteByID, Raw |
| Query | Where, WhereOp, WhereRaw, WhereIn, WhereAny, WhereExists, OrderBy, Limit, Skip, Get, First, Count, Exists |
| Projection and streaming | Select, Exclude, Project, Stream, ForEach, PaginateObjectID, EagerLoadObjectIDPage |
| Writes | UpdateOne/Many, DeleteOne/Many, FindAndUpdate, BulkWrite |
| Policies | WithTimestamps, WithSoftDeletes, WithGlobalScope, Scope, WithoutGlobalScope |
| Trash | WithTrashed, OnlyTrashed, RestoreOne/Many, ForceDeleteOne/Many |
| Relationships | HasOne, HasMany, BelongsTo, BelongsToMany, EagerLoad, MorphTo, MorphOne, MorphMany, MorphToMany |
| Aggregation | Aggregate, AggregateAs, AggregateQueryAs |
| Events | WithModelObserver, ModelObserver.Before/After/AfterCommit, AfterCommit |
| Schema | NewSchema, CreateCollection, SetValidator, PlanIndexes, ReconcileIndexes, DropIndex, DropCollection |
| Migrations | NewMigrator, Up, Status, Rollback, LockInfo, RecoverLock, ResolveDirty |

## Errors and invariants

Use errors.Is for ErrNotFound, ErrInvalidQuery, ErrUnsafeWrite,
ErrUnknownConnection, ErrClosed, ErrRelationKey, ErrRelationLimit,
ErrRelationCardinality, ErrSoftDeletesDisabled, ErrNestedTransaction,
ErrTransactionContext, ErrUnmanagedSession, ErrMigrationLocked,
ErrMigrationDirty, ErrMigrationDrift, ErrCollectionExists, ErrIrreversible and ErrIndexConflict.
Use errors.As for PostCommitError. A non-nil error may accompany a partial
bulk result. Do not retry ambiguous writes without idempotency.

Queries are value builders; supplied BSON values are immutable by caller
contract. Raw bypasses policy and observer guarantees. Projection produces
partial documents. Counts ignore paging. Get is bounded; Stream is unbounded
unless explicitly limited. All write predicates and DDL must be trusted.
Relationships are bounded batch loads; no implicit cascades or persistence.
See README for examples and security requirements.

### Managed transaction ownership

Use the provided context on the callback goroutine only. Return an error to
abort. Never replace its session or call StartTransaction, CommitTransaction,
AbortTransaction or EndSession directly. A replaced session or a manually
ended attempt returns ErrTransactionContext on managed operations. Hooks are
discarded when a transaction is explicitly aborted. If application code
manually commits behind the driver's back, check the persisted state before
taking action. An error cannot undo that commit.
