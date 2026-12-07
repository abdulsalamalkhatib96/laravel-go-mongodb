package mongodb

import (
	"context"
	"errors"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

var (
	ErrUnsafeWrite  = errors.New("mongodb: empty mutation filter is forbidden")
	ErrInvalidQuery = errors.New("mongodb: invalid query")
	ErrNotFound     = mongo.ErrNoDocuments
)

// Repository maps BSON documents to T. T should be a struct or BSON document type.
// It preserves driver errors, including duplicate keys and context cancellation.
type Repository[T any] struct {
	collection *mongo.Collection
	policy     collectionPolicy
}

func Collection[T any](s *Service, name string, opts ...CollectionOption) (*Repository[T], error) {
	if s == nil || strings.TrimSpace(name) == "" || strings.ContainsRune(name, 0) {
		return nil, ErrInvalidQuery
	}
	policy := collectionPolicy{}
	for _, opt := range opts {
		if opt == nil {
			return nil, ErrInvalidQuery
		}
		if err := opt(&policy); err != nil {
			return nil, err
		}
	}
	db, err := s.Database()
	if err != nil {
		return nil, err
	}
	return &Repository[T]{collection: db.Collection(name), policy: policy}, nil
}

// Raw returns the driver collection for features not covered by this package.
// Raw calls bypass all package-level safeguards.
func (r *Repository[T]) Raw() *mongo.Collection { return r.collection }
func (r *Repository[T]) Query() Query[T]        { return Query[T]{repo: r} }
func (r *Repository[T]) Find(ctx context.Context, id any) (T, error) {
	if id == nil {
		var zero T
		return zero, ErrInvalidQuery
	}
	return r.Query().Where("_id", id).First(ctx)
}
func (r *Repository[T]) Create(ctx context.Context, doc T) (any, error) {
	value, err := r.prepareInsert(doc, nowUTC())
	if err != nil {
		return nil, err
	}
	result, err := observeWrite(ctx, r, WriteIntent{Kind: Creating, BatchSize: 1}, nil, nil, []any{value}, func() (*mongo.InsertOneResult, error) {
		return r.collection.InsertOne(ctx, value)
	})
	if result == nil {
		return nil, err
	}
	return result.InsertedID, err
}
func (r *Repository[T]) InsertMany(ctx context.Context, docs []T) ([]any, error) {
	if len(docs) == 0 {
		return nil, ErrInvalidQuery
	}
	values := make([]any, len(docs))
	now := nowUTC()
	for i, doc := range docs {
		value, err := r.prepareInsert(doc, now)
		if err != nil {
			return nil, err
		}
		values[i] = value
	}
	result, err := observeWrite(ctx, r, WriteIntent{Kind: Creating, Many: true, BatchSize: len(values)}, nil, nil, values, func() (*mongo.InsertManyResult, error) {
		return r.collection.InsertMany(ctx, values)
	})
	if err != nil {
		if result != nil {
			return result.InsertedIDs, err
		}
		return nil, err
	}
	return result.InsertedIDs, nil
}
func (r *Repository[T]) Aggregate(ctx context.Context, pipeline mongo.Pipeline) ([]T, error) {
	return AggregateAs[T, T](ctx, r, pipeline)
}

// AggregateAs allows pipeline output to have a different shape from the input model.
// Callers must bound result size and trust pipelines (which may contain $out/$merge).
func AggregateAs[Out, In any](ctx context.Context, r *Repository[In], pipeline mongo.Pipeline) ([]Out, error) {
	return AggregateQueryAs[Out](ctx, r.Query(), pipeline)
}

// AggregateQueryAs applies query scopes and soft-delete visibility as an initial $match.
// Sort, pagination, and first-stage-only operators are deliberately not silently rewritten.
func AggregateQueryAs[Out, In any](ctx context.Context, q Query[In], pipeline mongo.Pipeline) ([]Out, error) {
	if err := q.checkContext(ctx); err != nil {
		return nil, err
	}
	if q.limit != 0 || q.skip != 0 || len(q.sort) != 0 || len(q.projection) != 0 {
		return nil, ErrInvalidQuery
	}
	filter := q.filter()
	if len(filter) > 0 {
		for _, stage := range pipeline {
			for _, op := range stage {
				switch op.Key {
				case "$geoNear", "$search", "$searchMeta", "$vectorSearch", "$changeStream", "$documents", "$collStats", "$indexStats", "$currentOp", "$out", "$merge":
					return nil, ErrInvalidQuery
				}
			}
		}
		pipeline = append(mongo.Pipeline{bson.D{{Key: "$match", Value: filter}}}, pipeline...)
	}
	cursor, err := q.repo.collection.Aggregate(ctx, pipeline)
	if err != nil {
		return nil, err
	}
	defer closeCursor(ctx, cursor)
	result := make([]Out, 0)
	err = cursor.All(ctx, &result)
	return result, err
}
func (r *Repository[T]) CreateIndexes(ctx context.Context, indexes ...mongo.IndexModel) ([]string, error) {
	if len(indexes) == 0 {
		return nil, ErrInvalidQuery
	}
	return r.collection.Indexes().CreateMany(ctx, indexes)
}
func (r *Repository[T]) UpdateByID(ctx context.Context, id any, update bson.D) (*mongo.UpdateResult, error) {
	if id == nil {
		return nil, ErrInvalidQuery
	}
	return r.Query().Where("_id", id).UpdateOne(ctx, update)
}
func (r *Repository[T]) DeleteByID(ctx context.Context, id any) (*mongo.DeleteResult, error) {
	if id == nil {
		return nil, ErrInvalidQuery
	}
	return r.Query().Where("_id", id).DeleteOne(ctx)
}
