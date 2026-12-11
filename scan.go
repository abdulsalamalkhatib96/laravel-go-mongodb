package mongodb

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ForEach streams the query's bounded result set through a visitor instead of
// allocating a result slice. It honors filters, scopes, projection, sort,
// skip and the same default/maximum limit as Get. The batch size is explicit
// (1..1000). The visitor runs synchronously; any error stops iteration and
// closes the cursor. Previously completed visitor side effects are not undone.
// Never perform concurrent operations on a driver session.
func (q Query[T]) ForEach(ctx context.Context, batchSize int32, visit func(context.Context, T) error) error {
	if err := q.checkContext(ctx); err != nil {
		return err
	}
	if batchSize < 1 || int64(batchSize) > MaxLimit || visit == nil {
		return ErrInvalidQuery
	}
	opts := options.Find().SetLimit(q.effectiveLimit()).SetSkip(q.skip).SetBatchSize(batchSize)
	if len(q.sort) > 0 {
		opts.SetSort(q.sort)
	}
	if len(q.projection) > 0 {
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
		var value T
		if err := cursor.Decode(&value); err != nil {
			return err
		}
		if err := visit(ctx, value); err != nil {
			return err
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return cursor.Err()
}
