package mongodb

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// WriteKind describes the logical write, not necessarily the wire command.
type WriteKind string

const (
	Creating           WriteKind = "create"
	Updating           WriteKind = "update"
	FindingAndUpdating WriteKind = "find_and_update"
	Deleting           WriteKind = "delete"
	SoftDeleting       WriteKind = "soft_delete"
	Restoring          WriteKind = "restore"
	ForceDeleting      WriteKind = "force_delete"
	Upserting          WriteKind = "upsert"
	BulkWriting        WriteKind = "bulk_write"
)

// WriteIntent is a detached BSON snapshot of a validated managed write.
// Bulk writes expose the logical kinds in order, not individual documents.
// Sensitive data may be present; do not log the payload indiscriminately.
type WriteIntent struct {
	Kind       WriteKind
	Database   string
	Collection string
	Many       bool
	BatchSize  int
	Ordered    bool
	Filter     bson.Raw
	Update     bson.Raw
	Documents  []bson.Raw
	Operations []WriteKind
}

// WriteOutcome reports the driver's completion, not transaction commit.
// A non-nil Err can coexist with partial counts (e.g. bulk failures).
// Soft deletes report matched/modified counts because they are updates.
type WriteOutcome struct {
	Acknowledged bool
	Inserted     int64
	Matched      int64
	Modified     int64
	Deleted      int64
	Upserted     int64
	Err          error
}

// ModelObserver callbacks run synchronously in registration order.
// Before may veto a write; After runs once the driver returns, including on error.
// No After callback is fired on local validation failure or a Before veto.
// Callbacks may run again on a transaction retry and must be concurrency-safe.
// After is NOT after-commit. AfterCommit runs after acknowledged successful writes
// outside sessions, or after the managed transaction commits. It is not durable;
// use a transactional outbox for reliable external side effects.
// Do not recursively write through the same observer-enabled repository.
type ModelObserver struct {
	Before      func(context.Context, WriteIntent) error
	After       func(context.Context, WriteIntent, WriteOutcome)
	AfterCommit func(context.Context, WriteIntent, WriteOutcome) error
}

func WithModelObserver(observer ModelObserver) CollectionOption {
	return func(p *collectionPolicy) error {
		if observer.Before == nil && observer.After == nil && observer.AfterCommit == nil {
			return ErrInvalidQuery
		}
		p.observers = append(p.observers, observer)
		return nil
	}
}

func (i WriteIntent) clone() WriteIntent {
	i.Filter = slices.Clone(i.Filter)
	i.Update = slices.Clone(i.Update)
	i.Operations = slices.Clone(i.Operations)
	i.Documents = slices.Clone(i.Documents)
	for n := range i.Documents {
		i.Documents[n] = slices.Clone(i.Documents[n])
	}
	return i
}

func makeIntent[T any](r *Repository[T], intent WriteIntent, filter, update bson.D, docs []any) (WriteIntent, error) {
	intent.Database = r.collection.Database().Name()
	intent.Collection = r.collection.Name()
	var err error
	if filter != nil {
		intent.Filter, err = bson.Marshal(filter)
		if err != nil {
			return intent, err
		}
	}
	if update != nil {
		intent.Update, err = bson.Marshal(update)
		if err != nil {
			return intent, err
		}
	}
	for _, doc := range docs {
		data, err := bson.Marshal(doc)
		if err != nil {
			return intent, err
		}
		intent.Documents = append(intent.Documents, bson.Raw(data))
	}
	return intent, nil
}

func observeWrite[T, R any](ctx context.Context, r *Repository[T], intent WriteIntent, filter, update bson.D, docs []any, run func() (R, error)) (R, error) {
	var zero R
	attempt := transactionFrom(ctx)
	if attempt != nil && (attempt.client != r.collection.Database().Client() || !attempt.active() || mongo.SessionFromContext(ctx) == nil) {
		return zero, ErrTransactionContext
	}
	if len(r.policy.observers) == 0 {
		return run()
	}
	for _, observer := range r.policy.observers {
		if observer.AfterCommit != nil && attempt == nil && mongo.SessionFromContext(ctx) != nil {
			return zero, ErrUnmanagedSession
		}
	}
	intent, err := makeIntent(r, intent, filter, update, docs)
	if err != nil {
		return zero, err
	}
	for _, observer := range r.policy.observers {
		if observer.Before != nil {
			if err := observer.Before(ctx, intent.clone()); err != nil {
				return zero, fmt.Errorf("mongodb: %s observer veto: %w", intent.Kind, err)
			}
		}
	}
	result, err := run()
	outcome := writeOutcome(result, err)
	for _, observer := range r.policy.observers {
		if observer.After != nil {
			observer.After(ctx, intent.clone(), outcome)
		}
	}
	if err == nil && outcome.Acknowledged {
		var failures []error
		for _, observer := range r.policy.observers {
			if observer.AfterCommit == nil {
				continue
			}
			callback := observer.AfterCommit
			snapshot := intent.clone()
			hook := func(ctx context.Context) error { return callback(ctx, snapshot, outcome) }
			if attempt != nil {
				if e := attempt.add(hook); e != nil {
					failures = append(failures, e)
				}
			} else if e := runCommitHook(ctx, hook); e != nil {
				failures = append(failures, e)
			}
		}
		if len(failures) > 0 {
			if attempt != nil {
				// No commit has occurred. Let the transaction callback abort.
				return result, errors.Join(failures...)
			}
			return result, &PostCommitError{Err: errors.Join(failures...)}
		}
	}
	return result, err
}

func writeOutcome(result any, err error) WriteOutcome {
	out := WriteOutcome{Err: err}
	switch v := result.(type) {
	case atomicWriteResult:
		out.Acknowledged, out.Matched = v.acknowledged, v.matched
	case *mongo.InsertOneResult:
		if v != nil {
			out.Acknowledged = v.Acknowledged
			if v.Acknowledged && err == nil {
				out.Inserted = 1
			}
		}
	case *mongo.InsertManyResult:
		if v != nil {
			out.Acknowledged = v.Acknowledged
			out.Inserted = int64(len(v.InsertedIDs))
		}
	case *mongo.UpdateResult:
		if v != nil {
			out.Acknowledged = v.Acknowledged
			out.Matched, out.Modified, out.Upserted = v.MatchedCount, v.ModifiedCount, v.UpsertedCount
		}
	case *mongo.DeleteResult:
		if v != nil {
			out.Acknowledged, out.Deleted = v.Acknowledged, v.DeletedCount
		}
	case *mongo.BulkWriteResult:
		if v != nil {
			out.Acknowledged = v.Acknowledged
			out.Inserted, out.Matched, out.Modified, out.Deleted, out.Upserted = v.InsertedCount, v.MatchedCount, v.ModifiedCount, v.DeletedCount, v.UpsertedCount
		}
	}
	return out
}

func (op BulkOperation[T]) eventKind(softDeletes bool) WriteKind {
	switch op.kind {
	case bulkInsert:
		return Creating
	case bulkUpdateOne, bulkUpdateMany:
		return Updating
	case bulkDeleteOne, bulkDeleteMany:
		if softDeletes {
			return SoftDeleting
		}
		return Deleting
	case bulkRestoreOne, bulkRestoreMany:
		return Restoring
	case bulkForceDeleteOne, bulkForceDeleteMany:
		return ForceDeleting
	case bulkUpsertOne:
		return Upserting
	default:
		return ""
	}
}
