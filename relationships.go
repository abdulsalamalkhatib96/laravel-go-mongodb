package mongodb

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// RelationID deliberately limits joins to scalar keys with stable Go/BSON equality.
// Use the actual BSON key type on both sides, not stringified ObjectIDs.
type RelationID interface {
	string | int32 | int64 | bson.ObjectID
}

// RelationKey extracts a scalar key; false represents a missing/nullable key.
type RelationKey[T any, K RelationID] func(T) (K, bool)

const (
	DefaultRelationBatch = 500
	DefaultRelationLimit = 10000
	MaxRelationBatch     = 1000
	MaxRelationLimit     = 100000
)

var (
	ErrRelationLimit       = errors.New("mongodb: relationship result limit exceeded")
	ErrRelationCardinality = errors.New("mongodb: relationship is not singular")
	ErrRelationKey         = errors.New("mongodb: relationship key mismatch")
)

// RelationOptions bounds the number of distinct parents/rows and keys per $in.
// Zero uses defaults. Limit applies separately to each collection read.
type RelationOptions struct {
	BatchSize int
	MaxRows   int
}

func (o RelationOptions) normalized() (RelationOptions, error) {
	if o.BatchSize == 0 {
		o.BatchSize = DefaultRelationBatch
	}
	if o.MaxRows == 0 {
		o.MaxRows = DefaultRelationLimit
	}
	if o.BatchSize < 1 || o.BatchSize > MaxRelationBatch || o.MaxRows < 1 || o.MaxRows > MaxRelationLimit {
		return o, ErrInvalidQuery
	}
	return o, nil
}

func collectKeys[T any, K RelationID](rows []T, key RelationKey[T, K], max int) ([]K, error) {
	if key == nil {
		return nil, ErrInvalidQuery
	}
	if len(rows) > max {
		return nil, ErrRelationLimit
	}
	keys := make([]K, 0)
	seen := make(map[K]struct{})
	for _, row := range rows {
		k, ok := key(row)
		if !ok {
			continue
		}
		if _, exists := seen[k]; !exists {
			seen[k] = struct{}{}
			keys = append(keys, k)
		}
	}
	return keys, nil
}

func checkRelationQuery[T any](q Query[T], field string) error {
	if err := q.check(); err != nil {
		return err
	}
	if !validField(field) || q.limit != 0 || q.skip != 0 || len(q.projection) != 0 {
		return ErrInvalidQuery
	}
	return nil
}

// loadRelated performs one Find per batch, not per parent. It deliberately does
// not use Query.Get's default limit: exceeding the explicit cap returns an error
// rather than silently truncating relationships.
func loadRelated[T any, K RelationID](ctx context.Context, q Query[T], field string, keys []K, key RelationKey[T, K], cfg RelationOptions) (map[K][]T, error) {
	if err := checkRelationQuery(q, field); err != nil {
		return nil, err
	}
	if err := q.checkContext(ctx); err != nil {
		return nil, err
	}
	if key == nil {
		return nil, ErrInvalidQuery
	}
	grouped := make(map[K][]T)
	total := 0
	for batch := range slices.Chunk(keys, cfg.BatchSize) {
		allowed := make(map[K]struct{}, len(batch))
		for _, k := range batch {
			allowed[k] = struct{}{}
		}
		filter := q.WhereOp(field, "$in", batch).filter()
		opts := options.Find().SetLimit(int64(cfg.MaxRows - total + 1))
		if len(q.sort) != 0 {
			opts.SetSort(q.sort)
		}
		cursor, err := q.repo.collection.Find(ctx, filter, opts)
		if err != nil {
			return nil, err
		}
		err = func() error {
			defer closeCursor(ctx, cursor)
			for cursor.Next(ctx) {
				total++
				if total > cfg.MaxRows {
					return ErrRelationLimit
				}
				var row T
				if err := cursor.Decode(&row); err != nil {
					return err
				}
				k, ok := key(row)
				_, expected := allowed[k]
				if !ok || !expected {
					return ErrRelationKey
				}
				grouped[k] = append(grouped[k], row)
			}
			return cursor.Err()
		}()
		if err != nil {
			return nil, err
		}
	}
	return grouped, nil
}

// HasMany loads related rows in parent input order. Missing keys and no matches
// produce empty (non-nil) slices. Child sort applies within each parent group.
// Parent/child key extractors must be pure and must match the scalar BSON fields.
func HasMany[P, C any, K RelationID](ctx context.Context, parents []P, children Query[C], foreignField string, parentKey RelationKey[P, K], childKey RelationKey[C, K], opts RelationOptions) ([][]C, error) {
	cfg, err := opts.normalized()
	if err != nil {
		return nil, err
	}
	keys, err := collectKeys(parents, parentKey, cfg.MaxRows)
	if err != nil {
		return nil, err
	}
	rows, err := loadRelated(ctx, children, foreignField, keys, childKey, cfg)
	if err != nil {
		return nil, err
	}
	out := make([][]C, len(parents))
	attached := 0
	for i, parent := range parents {
		k, ok := parentKey(parent)
		out[i] = make([]C, 0)
		if ok {
			attached += len(rows[k])
			if attached > cfg.MaxRows {
				return nil, ErrRelationLimit
			}
			out[i] = append(out[i], rows[k]...)
		}
	}
	return out, nil
}

// HasOne is a strict singular relation; duplicate matches are errors, not an
// arbitrary first document. Use a unique index when the data model requires it.
func HasOne[P, C any, K RelationID](ctx context.Context, parents []P, children Query[C], foreignField string, parentKey RelationKey[P, K], childKey RelationKey[C, K], opts RelationOptions) ([]*C, error) {
	groups, err := HasMany(ctx, parents, children, foreignField, parentKey, childKey, opts)
	if err != nil {
		return nil, err
	}
	out := make([]*C, len(groups))
	for i, group := range groups {
		if len(group) > 1 {
			return nil, fmt.Errorf("%w: parent index %d", ErrRelationCardinality, i)
		}
		if len(group) == 1 {
			value := group[0]
			out[i] = &value
		}
	}
	return out, nil
}

// BelongsTo is the inverse singular relation: parentForeignKey supplies the
// foreign key, relatedField/relatedKey identify the related document.
func BelongsTo[P, C any, K RelationID](ctx context.Context, parents []P, related Query[C], relatedField string, parentForeignKey RelationKey[P, K], relatedKey RelationKey[C, K], opts RelationOptions) ([]*C, error) {
	return HasOne(ctx, parents, related, relatedField, parentForeignKey, relatedKey, opts)
}

// BelongsToMany loads a pivot collection and then the related collection in
// batches. Duplicate pivot edges are deduplicated per parent, preserving pivot
// order. Missing related documents (including scoped/soft-deleted) are omitted.
// Supply a pivot OrderBy for deterministic ordering; related keys must be unique.
func BelongsToMany[P, J, C any, PK, CK RelationID](ctx context.Context, parents []P, pivot Query[J], related Query[C], pivotParentField, relatedField string, parentKey RelationKey[P, PK], pivotParentKey RelationKey[J, PK], pivotRelatedKey RelationKey[J, CK], relatedKey RelationKey[C, CK], opts RelationOptions) ([][]C, error) {
	cfg, err := opts.normalized()
	if err != nil {
		return nil, err
	}
	if pivotRelatedKey == nil {
		return nil, ErrInvalidQuery
	}
	parentKeys, err := collectKeys(parents, parentKey, cfg.MaxRows)
	if err != nil {
		return nil, err
	}
	edges, err := loadRelated(ctx, pivot, pivotParentField, parentKeys, pivotParentKey, cfg)
	if err != nil {
		return nil, err
	}
	keys := make([]CK, 0)
	seen := make(map[CK]struct{})
	for _, pk := range parentKeys {
		for _, edge := range edges[pk] {
			k, ok := pivotRelatedKey(edge)
			if !ok {
				return nil, ErrRelationKey
			}
			if _, exists := seen[k]; !exists {
				seen[k] = struct{}{}
				keys = append(keys, k)
			}
		}
	}
	targets, err := loadRelated(ctx, related, relatedField, keys, relatedKey, cfg)
	if err != nil {
		return nil, err
	}
	for _, rows := range targets {
		if len(rows) > 1 {
			return nil, ErrRelationCardinality
		}
	}
	out := make([][]C, len(parents))
	total := 0
	for i, parent := range parents {
		out[i] = make([]C, 0)
		pk, ok := parentKey(parent)
		if !ok {
			continue
		}
		attached := make(map[CK]struct{})
		for _, edge := range edges[pk] {
			k, _ := pivotRelatedKey(edge)
			if _, exists := attached[k]; exists {
				continue
			}
			attached[k] = struct{}{}
			if rows := targets[k]; len(rows) == 1 {
				total++
				if total > cfg.MaxRows {
					return nil, ErrRelationLimit
				}
				out[i] = append(out[i], rows[0])
			}
		}
	}
	return out, nil
}

// EagerLoader attaches one relation to a page of models. Loaders execute
// sequentially using the original context (safe for driver session use).
type EagerLoader[T any] func(context.Context, []T) error

func EagerLoad[T any](ctx context.Context, parents Query[T], loaders ...EagerLoader[T]) ([]T, error) {
	for _, loader := range loaders {
		if loader == nil {
			return nil, ErrInvalidQuery
		}
	}
	rows, err := parents.Get(ctx)
	if err != nil {
		return nil, err
	}
	for _, loader := range loaders {
		if err := loader(ctx, rows); err != nil {
			return nil, err
		}
	}
	return rows, nil
}
