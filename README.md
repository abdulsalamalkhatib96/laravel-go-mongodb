# Laravel Go MongoDB

An independent, early-stage, typed MongoDB ODM foundation for the official Laravel Go framework (`go.laravel.com`). Built on the official MongoDB Go Driver v2; not affiliated with Laravel or MongoDB. This is a v0.2 development snapshot, not production-ready or a drop-in replacement for the PHP MongoDB integration.

## Requirements

- Go 1.27; Laravel Go v0.2.0; MongoDB Go Driver v2.10.1.
- MongoDB 4.4+ as supported by the driver; MongoDB 8.0 is the proposed CI target.
- A replica set or sharded deployment for transactions.

## Install (after the repository is published)

```sh
go get github.com/abdulsalamalkhatib96/laravel-go-mongodb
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

The package registers an application-local `*mongodb.Service`. Resolve it from a Laravel request/job context using `mongodb.From(ctx)`. The client is initialized lazily and reused. Keep the service for the application lifetime; call `service.Close(shutdownCtx)` explicitly after draining requests and workers. Automatic framework shutdown wiring is not implemented yet. You can also construct a service directly with `NewService(Config{...})`.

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

- Typed collection repository: Create, InsertMany, Find, UpdateByID, DeleteByID.
- Fluent filtering, allowlisted comparison operators, raw BSON, sort, limit, skip, First, Get, Count.
- Explicit UpdateOne/Many and DeleteOne/Many; empty filters are refused. Sort/skip/limit on writes are refused instead of silently ignored.
- ObjectID keyset pagination (ascending `_id`, explicit ID extractor), aggregation with independently typed output, index creation, raw driver escape hatch.
- Driver session transactions, cancellation through context, Decimal128 and ObjectID via native BSON.

## Correctness and security

- Never pass arbitrary request JSON into WhereRaw, update documents, or aggregation pipelines. Allowlist public field names and validate values. Nonempty filters can still match all records; application authorization and tenant predicates remain mandatory.
- Use Decimal128 or exact decimal arithmetic for money; never float64. Decimal128 JSON encoding is not an API money contract; serialize explicitly as strings and validate rounding/scale.
- Return every database error from transaction callbacks. Callbacks may be retried; keep external side effects out. Do not execute operations in parallel on the same session. The package cannot make SQL and MongoDB operations atomic together.
- `Create` returns the inserted ID; it does not mutate the supplied model. Timestamps and soft deletes are opt-in collection policies; no model hooks yet. `Get` defaults to 100, max 1000; aggregation is caller-bounded and can perform writes via `$out`/`$merge`.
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

Integration tests create and remove a uniquely named temporary database. Never use production credentials. The CI workflow provisions MongoDB and runs unit/integration tests; Check the Actions run for the specific commit before using it. Generate and commit `go.sum` after the first successful `go mod tidy`.

## v0.2: named connections and collection policies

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

See [architecture and roadmap](docs/architecture.md). License: MIT.
