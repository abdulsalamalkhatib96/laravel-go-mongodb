package mongodb

import (
	"context"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// EagerLoadObjectIDPage loads relations only for the returned keyset page,
// never the look-ahead row. Loaders run sequentially with the original context.
// An invalid loader, cancellation or loader error returns no partial page.
func EagerLoadObjectIDPage[T any](ctx context.Context, parents Query[T], after string, size int64, id func(T) bson.ObjectID, loaders ...EagerLoader[T]) (ObjectIDPage[T], error) {
	var zero ObjectIDPage[T]
	for _, loader := range loaders {
		if loader == nil {
			return zero, ErrInvalidQuery
		}
	}
	page, err := parents.PaginateObjectID(ctx, after, size, id)
	if err != nil {
		return zero, err
	}
	for _, loader := range loaders {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		if err := loader(ctx, page.Items); err != nil {
			return zero, err
		}
	}
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	return page, nil
}
