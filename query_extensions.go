package mongodb

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func checkTransactionContext(ctx context.Context, client *mongo.Client) error {
	if a := transactionFrom(ctx); a != nil && (a.client != client || !a.active() || mongo.SessionFromContext(ctx) == nil) {
		return ErrTransactionContext
	}
	return nil
}

// WhereIn adds a trusted scalar-list predicate. An empty list matches nothing.
func (q Query[T]) WhereIn(field string, values bson.A) Query[T] {
	if values == nil {
		values = bson.A{}
	}
	return q.WhereOp(field, "$in", values)
}

// WhereAny adds a grouped OR predicate, ANDed with all existing filters and
// scopes. Empty branches are rejected. Branches must be trusted BSON.
func (q Query[T]) WhereAny(branches ...bson.D) Query[T] {
	if len(branches) == 0 {
		return q.invalid("empty OR")
	}
	parts := make(bson.A, 0, len(branches))
	for _, branch := range branches {
		if len(branch) == 0 {
			return q.invalid("empty OR branch")
		}
		parts = append(parts, append(bson.D(nil), branch...))
	}
	return q.WhereRaw(bson.D{{Key: "$or", Value: parts}})
}

func (q Query[T]) WhereExists(field string, exists bool) Query[T] {
	return q.WhereOp(field, "$exists", exists)
}

// Exists respects scopes and explicit filters. Pagination and projection are
// intentionally ignored, as with Count. Only one _id is fetched.
func (q Query[T]) Exists(ctx context.Context) (bool, error) {
	if err := q.checkContext(ctx); err != nil {
		return false, err
	}
	q.limit, q.skip, q.sort, q.projection = 0, 0, nil, nil
	_, err := q.Select("_id").First(ctx)
	if err == ErrNotFound {
		return false, nil
	}
	return err == nil, err
}
