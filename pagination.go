package mongodb

import (
	"context"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ObjectIDPage is an ascending keyset page for collections whose _id is BSON ObjectID.
// It is not a snapshot; concurrent inserts/deletes may change subsequent pages.
type ObjectIDPage[T any] struct {
	Items      []T    `json:"items"`
	NextCursor string `json:"next_cursor,omitempty"`
}

// PaginateObjectID uses a unique indexed key. Existing ordering, skip, and limit
// are rejected; the caller should reuse exactly the same filters on every page.
func (q Query[T]) PaginateObjectID(ctx context.Context, after string, size int64, id func(T) bson.ObjectID) (ObjectIDPage[T], error) {
	var page ObjectIDPage[T]
	if err := q.checkContext(ctx); err != nil {
		return page, err
	}
	if size < 1 || size > MaxLimit || id == nil || q.limit != 0 || q.skip != 0 || len(q.sort) != 0 || len(q.projection) != 0 {
		return page, ErrInvalidQuery
	}
	if after != "" {
		key, err := ParseID(after)
		if err != nil {
			return page, err
		}
		q = q.WhereOp("_id", "$gt", key)
	}
	cursor, err := q.repo.collection.Find(ctx, q.filter(), options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(size+1))
	if err != nil {
		return page, err
	}
	defer closeCursor(ctx, cursor)
	page.Items = make([]T, 0)
	if err = cursor.All(ctx, &page.Items); err != nil {
		return ObjectIDPage[T]{}, err
	}
	if int64(len(page.Items)) > size {
		page.Items = page.Items[:int(size)]
		key := id(page.Items[len(page.Items)-1])
		if key.IsZero() {
			return ObjectIDPage[T]{}, ErrInvalidQuery
		}
		page.NextCursor = key.Hex()
	}
	return page, nil
}
