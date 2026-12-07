package mongodb

import (
	"context"
	"errors"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Select and Exclude replace the previous projection. MongoDB includes _id by
// default when selecting fields. Use Project to explicitly exclude it.
func (q Query[T]) Select(fields ...string) Query[T] {
	return q.projectFields(1, fields)
}

func (q Query[T]) Exclude(fields ...string) Query[T] {
	return q.projectFields(0, fields)
}

func (q Query[T]) projectFields(mode int, fields []string) Query[T] {
	projection := make(bson.D, 0, len(fields))
	for _, field := range fields {
		projection = append(projection, bson.E{Key: field, Value: mode})
	}
	return q.Project(projection)
}

// Project accepts only field inclusion/exclusion (0/1). Mixing modes is allowed
// only for _id. Projected structs are partial models, not complete documents.
func (q Query[T]) Project(projection bson.D) Query[T] {
	if len(projection) == 0 {
		return q.invalid("empty projection")
	}
	mode := -1
	seen := map[string]bool{}
	out := make(bson.D, 0, len(projection))
	for _, entry := range projection {
		if !validField(entry.Key) || seen[entry.Key] {
			return q.invalid("invalid projection field")
		}
		for field := range seen {
			if strings.HasPrefix(field, entry.Key+".") || strings.HasPrefix(entry.Key, field+".") {
				return q.invalid("projection path collision")
			}
		}
		seen[entry.Key] = true
		value, ok := entry.Value.(int)
		if !ok || (value != 0 && value != 1) {
			return q.invalid("projection requires integer 0 or 1")
		}
		if entry.Key != "_id" {
			if mode != -1 && mode != value {
				return q.invalid("mixed projection modes")
			}
			mode = value
		}
		out = append(out, entry)
	}
	q.projection = out
	return q
}

// Stream visits documents one at a time and closes the cursor on all exit paths.
// Unlike Get, it has no implicit limit. An explicit Limit still applies.
// Returning an error from visit stops iteration; context cancellation is propagated.
func (q Query[T]) Stream(ctx context.Context, batchSize int32, visit func(T) error) error {
	if err := q.checkContext(ctx); err != nil {
		return err
	}
	if visit == nil || batchSize < 1 || batchSize > 10000 {
		return ErrInvalidQuery
	}
	opts := options.Find().SetBatchSize(batchSize).SetSkip(q.skip)
	if q.limit != 0 {
		opts.SetLimit(q.limit)
	}
	if len(q.sort) != 0 {
		opts.SetSort(q.sort)
	}
	if len(q.projection) != 0 {
		opts.SetProjection(q.projection)
	}
	cursor, err := q.repo.collection.Find(ctx, q.filter(), opts)
	if err != nil {
		return err
	}
	defer closeCursor(ctx, cursor)
	for cursor.Next(ctx) {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row T
		if err := cursor.Decode(&row); err != nil {
			return err
		}
		if err := visit(row); err != nil {
			return err
		}
	}
	return cursor.Err()
}

type atomicWriteResult struct {
	acknowledged bool
	matched      int64
}

// FindAndUpdate atomically selects and updates one matching document. The caller
// chooses the before/after image; upserts are intentionally not supported here.
// Sort and projection are honored; skip/limit are refused. An explicit predicate
// is mandatory. The returned image may be partial if a projection was supplied.
func (q Query[T]) FindAndUpdate(ctx context.Context, update bson.D, returnAfter bool) (T, error) {
	var row T
	if err := q.checkContext(ctx); err != nil {
		return row, err
	}
	if len(q.filters) == 0 {
		return row, ErrUnsafeWrite
	}
	if q.skip != 0 || q.limit != 0 {
		return row, ErrInvalidQuery
	}
	prepared, err := q.repo.prepareUpdate(update, nowUTC())
	if err != nil {
		return row, err
	}
	opts := options.FindOneAndUpdate()
	if returnAfter {
		opts.SetReturnDocument(options.After)
	}
	if len(q.sort) != 0 {
		opts.SetSort(q.sort)
	}
	if len(q.projection) != 0 {
		opts.SetProjection(q.projection)
	}
	filter := q.filter()
	_, err = observeWrite(ctx, q.repo, WriteIntent{Kind: FindingAndUpdating}, filter, prepared, nil, func() (atomicWriteResult, error) {
		result := q.repo.collection.FindOneAndUpdate(ctx, filter, prepared, opts)
		if err := result.Err(); err != nil {
			return atomicWriteResult{acknowledged: errors.Is(err, mongo.ErrNoDocuments)}, err
		}
		// The write has already happened even if BSON decoding fails.
		err := result.Decode(&row)
		return atomicWriteResult{acknowledged: true, matched: 1}, err
	})
	return row, err
}
