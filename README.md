# ![Laravel Go MongoDB • Typed document queries](https://raw.githubusercontent.com/abdulsalamalkhatib96/abdulsalamalkhatib96/main/banners/mongodb.png)

[![Tagged v0.11.0-beta.1](https://img.shields.io/badge/tag-v0.11.0--beta.1-096879?style=flat-square)](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/tree/v0.11.0-beta.1)
[![CI on main](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/actions/workflows/ci.yml)
[![License MIT](https://img.shields.io/badge/license-MIT-14324c?style=flat-square)](LICENSE)
[![Go Reference](https://pkg.go.dev/badge/github.com/abdulsalamalkhatib96/laravel-go-mongodb.svg)](https://pkg.go.dev/github.com/abdulsalamalkhatib96/laravel-go-mongodb)

[Example](#example) · [All 14 packages](https://github.com/abdulsalamalkhatib96/abdulsalamalkhatib96/blob/main/PACKAGES.md) · [Releases](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/releases) · [Issues](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/issues)

| Tagged version | Go module | Laravel Go target | Status |
| --- | --- | --- | --- |
| [v0.11.0-beta.1](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/tree/v0.11.0-beta.1) | 1.27+ | v0.3.0 | Public beta |

> **v0.11.0-beta.1** targets Laravel Go v0.3.0. The previous v0.10.0 beta targets v0.2.0. Review the [upgrade notes](docs/current-release.md) before changing versions.

An independent, early-stage, typed MongoDB ODM foundation for the official Laravel Go framework (`go.laravel.com`). Built on the official MongoDB Go Driver v2; not affiliated with Laravel or MongoDB. The current public version is v0.11.0-beta.1 (beta). Laravel Go is itself pre-1.0. The API may change before v1.0; validate on staging before production. This is not a drop-in replacement for the PHP MongoDB integration.

## Requirements

- Go 1.27; Laravel Go v0.3.0; MongoDB Go Driver v2.10.1.
- MongoDB 7.0 and 8.0 are tested targets, including replica-set transaction checks. Other versions are not certified.
- A replica set or sharded deployment for transactions.

## Install v0.11.0-beta.1

```sh
go get github.com/abdulsalamalkhatib96/laravel-go-mongodb@v0.11.0-beta.1
```

In `.env`:

```dotenv
MONGODB_URI=mongodb://localhost:27017
MONGODB_DATABASE=my_app
```

Register in `bootstrap/app.go` alongside your existing options:

```go
import (
    mongodb "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
    laravel "go.laravel.com"
)

// Inside laravel.Options:
// Packages: []laravel.Package{mongodb.New()},
```

The package registers an application-local `*mongodb.Service`. Resolve it from a Laravel request/job context using `mongodb.From(ctx)`. The client is initialized lazily and reused. Keep the service for the application lifetime; call `service.Close(shutdownCtx)` explicitly after draining requests and workers. Use RunApplication for automatic host-owned shutdown; see the lifecycle section below. You can also construct a service directly with `NewService(Config{...})`.

## Example

```go
package example

import (
    "context"
    mongodb "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
    "go.mongodb.org/mongo-driver/v2/bson"
)

type Wallet struct {
    ID bson.ObjectID `bson:"_id,omitempty" json:"id"`
    Currency string `bson:"currency" json:"currency"`
    Balance bson.Decimal128 `bson:"balance" json:"-"`
}

func Wallets(ctx context.Context) ([]Wallet, error) {
    repo, err := mongodb.Collection[Wallet](mongodb.From(ctx), "wallets")
    if err != nil { return nil, err }
    return repo.Query().Where("currency", "AED").OrderBy("_id", 1).Limit(50).Get(ctx)
}
```

### Supported initial API

- Bounded streaming reads via `Query.ForEach(ctx, batchSize, visitor)` avoid materializing the result slice, preserve query policies and close cursors on cancellation or callback failure.
- Typed collection repository: Create, InsertMany, Find, UpdateByID, DeleteByID.
- Fluent filtering, allowlisted comparison operators, raw BSON, sort, limit, skip, First, Get, Count.
- Explicit UpdateOne/Many and DeleteOne/Many; empty filters are refused. Sort/skip/limit on writes are refused instead of silently ignored.
- ObjectID keyset pagination (ascending `_id`, explicit ID extractor), aggregation with independently typed output, index creation, raw driver escape hatch.
- Driver session transactions, cancellation through context, Decimal128 and ObjectID via native BSON.

## Correctness and security

- Never pass arbitrary request JSON into WhereRaw, update documents, or aggregation pipelines. Allowlist public field names and validate values. Nonempty filters can still match all records; application authorization and tenant predicates remain mandatory.
- Use Decimal128 or exact decimal arithmetic for money; never float64. Decimal128 JSON encoding is not an API money contract; serialize explicitly as strings and validate rounding/scale.
- Return every database error from transaction callbacks. Callbacks may be retried; keep external side effects out. Do not execute operations in parallel on the same session. The package cannot make SQL and MongoDB operations atomic together.
- `Create` returns the inserted ID; it does not mutate the supplied model. Timestamps and soft deletes are opt-in collection policies; synchronous model write observers are opt-in. `Get` defaults to 100, max 1000; aggregation is caller-bounded and can perform writes via `$out`/`$merge`.
- `Count` ignores paging and sort; no snapshot guarantee across pages. This package does not claim Laravel SQL model compatibility or tenant isolation.
- Treat BSON arguments as immutable after passing them into a query. Use driver errors and `errors.Is(err, mongodb.ErrNotFound)` for missing documents.
- Configure MongoDB TLS/authentication and least-privilege roles in deployment. Do not commit real credentials.

## Development

```sh
go mod tidy
go vet ./...
go test -race ./...
# Optional integration tests against a disposable local database:
MONGODB_TEST_URI=mongodb://localhost:27017 go test -race ./...
```

Integration tests create and remove a uniquely named temporary database. Never use production credentials. The CI workflow provisions MongoDB and runs unit/integration tests; check the Actions run for the specific commit before using it. Dependencies are locked in `go.mod` and `go.sum`; CI verifies that tidying does not change either file.

## Named connections and collection policies

Configure named pools at registration (the default still uses the original environment variables):

```go
mongodb.New(func(c *mongodb.Config) {
    c.Connections = map[string]mongodb.ConnectionConfig{
        "analytics": {
            URI: os.Getenv("ANALYTICS_MONGODB_URI"),
            Database: "analytics",
        },
    }
})
```

Resolve a named service with `s.Connection("analytics")`, then call
`mongodb.Collection[T](named, "events")`. An omitted named timeout inherits the default.
Unknown names return `ErrUnknownConnection`. Closing the root service closes all
its named pools after application drain. Transactions must stay within one connection.

### Policies

```go
repo, err := mongodb.Collection[Wallet](mongodb.From(ctx), "wallets",
    mongodb.WithTimestamps(),
    mongodb.WithSoftDeletes(),
    mongodb.WithGlobalScope("currency", bson.D{{Key: "currency", Value: "AED"}}),
)
if err != nil { return err }

active := repo.Query()
trashed := repo.Query().OnlyTrashed()
all := repo.Query().WithTrashed()
_ = active
_ = trashed
_ = all
```

- Opt-in timestamps use BSON dates in UTC, millisecond precision. On insert the package sets both `created_at` and `updated_at`; on update it sets `updated_at`. On bulk insert/update they share a batch timestamp. Managed fields cannot be changed directly by update operators or renamed over. The input model is not mutated. Model structs can expose these fields with BSON tags.
- Opt-in soft delete stores `deleted_at` as a BSON date; null or missing means active. Reads, count, ObjectID pagination, updates and compatible aggregation automatically exclude deleted documents. `WithTrashed` includes both; `OnlyTrashed` selects deleted documents. `DeleteOne/Many` soft-delete only active matches; `RestoreOne/Many` select deleted matches regardless of default visibility; `ForceDeleteOne/Many` permanently delete records matching the chosen visibility. Include an explicit filter for every mutation; a default scope never counts as that filter. Do not use broad untrusted filters.
- Global scopes are fixed named BSON predicates, copied at registration. Reusable local scopes are closures returning trusted `bson.D`: `repo.Query().Scope(func() bson.D { return bson.D{{Key: "active", Value: true}} })`. `WithoutGlobalScope("currency")` is an explicit, query-local privileged bypass. Scopes do not constrain inserts or protect against malicious raw pipelines/lookup stages; enforce authorization separately. Use `AggregateQueryAs[Output](ctx, query, pipeline)` for filtered aggregation; first-stage-only operators and write stages are rejected when a filter must be prepended.
- For soft-delete unique keys, consider a partial unique index on the active predicate; restoring may fail with a duplicate key and that error is returned.

### Bulk writes

```go
result, err := repo.BulkWrite(ctx, true,
    repo.BulkInsert(wallet),
    repo.Query().Where("_id", walletID).BulkUpdateOne(
        bson.D{{Key: "$inc", Value: bson.D{{Key: "balance", Value: delta}}}},
    ),
    repo.Query().Where("_id", obsoleteID).BulkDeleteOne(),
)
```

The boolean controls ordered execution. Also available: `BulkUpdateMany`,
`BulkDeleteMany`, `BulkRestoreOne/Many`, `BulkForceDeleteOne/Many`.
`BulkUpsertOne` supports a single explicit ObjectID/string ID equality on a
repository without soft deletes or global scopes, and initializes managed creation
time if enabled. Operations are tied to the repository that built them. The entire
batch is validated for package invariants before submission; server-side failures
can still yield partial results, even with ordered execution. Use a transaction
for all-or-nothing behavior. Soft deletes and restores count as updates in the
native bulk result, not deletes. Arbitrary replacement writes, update pipelines,
and unrestricted upserts are not part of the managed API; use Raw only with
deliberate handling of policies.

## Relationships and model events

Relationships use explicit typed keys and separate indexed queries, rather than
reflective lazy loading. The supplied child and pivot queries retain global
scopes, soft-delete visibility and ordering. Key types must match the BSON scalar
fields (string, int32, int64 or ObjectID); return false from the extractor for a
missing key. Index the foreign/pivot keys; uniqueness is recommended for singular
relations.

```go
ordersByUser, err := mongodb.HasMany(ctx, users, orders.Query().OrderBy("_id", 1),
    "user_id",
    func(u User) (string, bool) { return u.ID, u.ID != "" },
    func(o Order) (string, bool) { return o.UserID, o.UserID != "" },
    mongodb.RelationOptions{},
)
```

- `HasMany`, `HasOne`, `BelongsTo`, and pivot-based `BelongsToMany` are available.
- Result slices align with the input parent slice, even for duplicated parents.
  Missing singular relations are nil; missing plural relations are empty slices.
  Multiple singular matches return ErrRelationCardinality.
- Eager loading deduplicates keys and batches at 500 by default, using one Find
  per batch; many-to-many adds a pivot read. No per-parent queries are issued
  by built-in loaders. Related query Limit/Skip are rejected, not applied globally
  by accident. The default 10,000-row cap (configurable up to 100,000) fails
  explicitly rather than truncating results.
- `EagerLoad(ctx, parentQuery, loaders...)` loads parents once then invokes
  typed loader callbacks sequentially. Attach results to slice elements explicitly.
  Nested relations can be loaded in a callback using the same batched functions.
  No automatic relationship persistence or cascade. Polymorphic loaders are described below.
  Use consistent connection/session for transactional reads; cross-collection
  reads outside a transaction are not an atomic snapshot.

Example observer:

```go
repo, err := mongodb.Collection[Wallet](service, "wallets",
    mongodb.WithModelObserver(mongodb.ModelObserver{
        Before: func(ctx context.Context, intent mongodb.WriteIntent) error {
            // Validate trusted business invariants; returning an error vetoes the write.
            return nil
        },
        After: func(ctx context.Context, intent mongodb.WriteIntent, outcome mongodb.WriteOutcome) {
            // Observe driver completion; outcome.Err may be non-nil.
            // Do not publish external messages here.
        },
    }),
)
```

Observers are repository-local, synchronous and concurrency-safe by caller
contract. Before receives detached BSON snapshots for create/update/delete/restore;
it runs after local validation and may veto. After fires on driver completion
(including errors and partial results), not on a veto or invalid query. Its
counts summarize the driver result, not durable committed changes. Batch
operations emit one event per batch; BulkWrite exposes logical operation kinds
but not per-item payloads or callbacks. Raw driver writes and aggregation write
stages bypass observers. Do not recursively write through the same observer.
Callbacks can repeat on transaction retries; use a transactional outbox for
external effects. AfterCommit callbacks are available as described below. Observer mutation of model
payloads and Laravel-wide event bus integration are not provided.

## Schema, migrations and advanced queries

### Schema and indexes

```go
schema, err := mongodb.NewSchema(service)
if err != nil { return err }
plan, err := schema.ReconcileIndexes(ctx, "wallets",
    mongodb.IndexSpec{
        Name: "player_currency",
        Keys: bson.D{{Key: "player_id", Value: 1}, {Key: "currency", Value: 1}},
        Unique: true,
    },
)
```

`CreateCollection` optionally accepts a BSON validator; `SetValidator` explicitly
uses collMod. `PlanIndexes` is read-only and classifies missing, unchanged,
conflicting and extra indexes. `ReconcileIndexes` creates/validates desired
indexes and never drops extras. A same-name conflicting definition stops
reconciliation before creation. MongoDB is authoritative for server conflicts,
equivalent index names and concurrent DDL; a failed server command can have
partial effects. Comparison is conservative for partial filters and unknown
options. Supported keys are ascending/descending, with optional unique, sparse,
TTL and partial filters. Use explicit `DropIndex` or `DropCollection` only
after reviewing data loss and deployment impact. Neither wildcard drops nor
drops of internal migration collections are permitted by this API.

### Migrations

```go
m, err := mongodb.NewMigrator(service, mongodb.Migration{
    ID: "20261207_000001_wallets",
    Checksum: "wallets-v1",
    Up: func(ctx context.Context, s *mongodb.Schema) error {
        return s.CreateCollection(ctx, "wallets", nil)
    },
    // Omit Down for data-bearing collections. Restore from a reviewed backup.
})
if err != nil { return err }
return m.Up(ctx)
```

Use one exclusive DDL writer. CreateCollection now requires permission to
list collections on the primary and rejects existing names. A migration lock
does not exclude external schema writers or protect a later replacement of a
collection with the same name. Never attach a destructive Down by name alone.
Review the collection identity and backup before any destructive change.
Default and named connections require acknowledged writes. Remove w=0.

Run from a deployment command, never every application boot. Use immutable
lexically ordered IDs and application-provided immutable checksums (prefer a
digest of the migration definition). Each database has its own majority-written
journal and unique persistent lock. `Status` returns history, and `Rollback(ctx,
n)` reverses the latest n migrations in reverse order; missing Down callbacks
are rejected before reversal. DDL is not atomic with the journal. Applying and
rolling_back states are persisted before callbacks. The lock is deliberately
non-expiring: errors or crashes retain it rather than risking concurrent DDL.
A caller must not run migrations inside a session.

**Recovery:** inspect `LockInfo`, confirm the old process and server-side
commands have stopped, then `RecoverLock(ctx, owner)` with the exact owner
token. Inspect the history and actual database; manually repair partial effects.
`ResolveDirty(ctx, id, applied)` changes the last dirty record only after
verification (true = Up effects present, false = absent). Never use recovery
as an automatic timeout mechanism. A migration error, including a preflight
error, retains the lock. Recovery is an operator-only action and should be
serialized with deployment. Callbacks must be synchronous; do not spawn DDL
workers. Application-defined rollback logic may destroy data: back up first.

### Projections, streaming and atomic update

```go
rows, err := repo.Query().Select("currency", "balance").Limit(50).Get(ctx)
err = repo.Query().Where("currency", "AED").Stream(ctx, 500, func(w Wallet) error {
    // process one document
    return nil
})
updated, err := repo.Query().Where("_id", id).WhereOp("balance", "$gte", debit).
    FindAndUpdate(ctx, bson.D{{Key: "$inc", Value: bson.D{{Key: "balance", Value: negativeDebit}}}}, true)
```

Select/Exclude replace the previous projection; Project allows 0/1 and the
_id exception to mixed modes. Projected structs are partial. Relationship
loaders, aggregate input queries and ObjectID pagination reject projections
to avoid missing keys or ambiguous semantics. Stream has no implicit limit
and closes its cursor on cancellation, decoding failure or callback error.
FindAndUpdate is a single atomic MongoDB command, respects scopes, timestamps,
soft deletes and observers, and returns the requested pre/post image. It does
not support upsert; an explicit filter is required. A decode error can follow
a successful write. Observer events report matched count, not modified count
(which the command does not expose); use an outbox for after-commit effects.

## Transactions and Laravel integration

Use `mongodb.New().WithMigrations("default", migrations...)` in Laravel's
package list. Commands: `go run . mongodb:migrate --connection=default`,
`go run . mongodb:status --connection=default`, and
`go run . mongodb:rollback --connection=default --steps=1 --confirm`.
These commands use the independent MongoDB journal rather than SQL migrations.

For a host constructed with `laravel.New`, call
`mongodb.CloseApplication(ctx, app)` after draining requests/workers; the helper
closes both the ODM and Laravel. Use `mongodb.RunApplication(ctx, opts)` instead of `laravel.Run(opts)` for automatic host-owned closure. It calls the real App.Run and closes pools after host exit. Laravel Go v0.2 does not expose a general package shutdown hook; the original `laravel.Run` alone does not close the ODM.
Do not use periodic ticks to close live pools.

`Service.Transaction` rejects nested sessions. A managed transaction context
is bound to one client; use it for every operation and do not share it across
goroutines. `mongodb.AfterCommit(tx, callback)` and
`ModelObserver.AfterCommit` run only after successful acknowledged completion
(outside a session) or after the managed transaction commits. Failed/retried
attempts discard queued callbacks. Callbacks are in-process, synchronous and
not durable. On callback failure a `*mongodb.PostCommitError` is returned:
the database write is already committed, so do not blindly retry it. A driver
commit error may itself represent an ambiguous outcome; reconcile before retry.
Use a transactional outbox for durable external effects.

`WhereAny` adds grouped OR filters without bypassing global predicates;
`WhereIn`, `WhereExists`, and `Exists` provide additional query helpers.
`MorphTo` loads polymorphic references in batches using an explicit
discriminator-to-query allowlist and a shared result DTO.

Inverse polymorphic relationships use `MorphOne`, `MorphMany` and
`MorphToMany` with an explicit discriminator predicate. See the
[API guide](docs/api.md) for signatures and contracts.

See [migration guide](docs/php-migration.md), [security](SECURITY.md), and
[release checklist](docs/release.md) and [benchmark procedure](docs/benchmarks.md). See [architecture and roadmap](docs/architecture.md). License: MIT.

## Feedback and contributions

This beta is intended for real-world evaluation. Report bugs and compatibility issues through [GitHub Issues](https://github.com/abdulsalamalkhatib96/laravel-go-mongodb/issues/new/choose). See [CONTRIBUTING.md](CONTRIBUTING.md) for reproduction and test guidance; use [SECURITY.md](SECURITY.md) for private vulnerability reports. See [CHANGELOG.md](CHANGELOG.md) for release scope.

## Configuration logging

Formatting a connection or provider configuration with `fmt` or encoding it as JSON now produces a redacted value. Use explicit application configuration fields for persistence. Never log individual credentials or URLs.
