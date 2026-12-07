package mongodb

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type bulkKind uint8

const (
	bulkInsert bulkKind = iota + 1
	bulkUpdateOne
	bulkUpdateMany
	bulkDeleteOne
	bulkDeleteMany
	bulkRestoreOne
	bulkRestoreMany
	bulkForceDeleteOne
	bulkForceDeleteMany
	bulkUpsertOne
)

// BulkOperation is built by repository/query methods. It cannot be used with
// another repository, even one that points at the same MongoDB collection.
type BulkOperation[T any] struct {
	kind   bulkKind
	repo   *Repository[T]
	query  Query[T]
	doc    T
	update bson.D
}

func (r *Repository[T]) BulkInsert(doc T) BulkOperation[T] {
	return BulkOperation[T]{kind: bulkInsert, repo: r, doc: doc}
}

func (q Query[T]) bulk(kind bulkKind, update bson.D) BulkOperation[T] {
	return BulkOperation[T]{kind: kind, repo: q.repo, query: q, update: update}
}
func (q Query[T]) BulkUpdateOne(update bson.D) BulkOperation[T] { return q.bulk(bulkUpdateOne, update) }
func (q Query[T]) BulkUpdateMany(update bson.D) BulkOperation[T] {
	return q.bulk(bulkUpdateMany, update)
}
func (q Query[T]) BulkDeleteOne() BulkOperation[T]       { return q.bulk(bulkDeleteOne, nil) }
func (q Query[T]) BulkDeleteMany() BulkOperation[T]      { return q.bulk(bulkDeleteMany, nil) }
func (q Query[T]) BulkRestoreOne() BulkOperation[T]      { return q.bulk(bulkRestoreOne, nil) }
func (q Query[T]) BulkRestoreMany() BulkOperation[T]     { return q.bulk(bulkRestoreMany, nil) }
func (q Query[T]) BulkForceDeleteOne() BulkOperation[T]  { return q.bulk(bulkForceDeleteOne, nil) }
func (q Query[T]) BulkForceDeleteMany() BulkOperation[T] { return q.bulk(bulkForceDeleteMany, nil) }

// BulkUpsertOne is restricted to repositories without soft deletes or global scopes.
// Upsert filters must consist of a single explicit _id equality.
func (q Query[T]) BulkUpsertOne(update bson.D) BulkOperation[T] { return q.bulk(bulkUpsertOne, update) }

func (r *Repository[T]) bulkModel(op BulkOperation[T], now time.Time) (mongo.WriteModel, error) {
	if op.repo != r || r == nil || r.collection == nil {
		return nil, ErrInvalidQuery
	}
	if op.kind == bulkInsert {
		doc, err := r.prepareInsert(op.doc, now)
		if err != nil {
			return nil, err
		}
		return mongo.NewInsertOneModel().SetDocument(doc), nil
	}
	q := op.query
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	switch op.kind {
	case bulkUpdateOne, bulkUpdateMany, bulkUpsertOne:
		update, err := r.prepareUpdate(op.update, now)
		if err != nil {
			return nil, err
		}
		if op.kind == bulkUpsertOne {
			if r.policy.softDeletes || len(r.policy.scopes) != 0 || !singleIDEquality(q.filters) {
				return nil, ErrInvalidQuery
			}
			if r.policy.timestamps {
				found := false
				for i := range update {
					if update[i].Key == "$setOnInsert" {
						update[i].Value = setField(update[i].Value.(bson.D), CreatedAtField, now)
						found = true
					}
				}
				if !found {
					update = append(update, bson.E{Key: "$setOnInsert", Value: bson.D{{Key: CreatedAtField, Value: now}}})
				}
			}
			return mongo.NewUpdateOneModel().SetFilter(q.filter()).SetUpdate(update).SetUpsert(true), nil
		}
		if op.kind == bulkUpdateMany {
			return mongo.NewUpdateManyModel().SetFilter(q.filter()).SetUpdate(update), nil
		}
		return mongo.NewUpdateOneModel().SetFilter(q.filter()).SetUpdate(update), nil
	case bulkDeleteOne, bulkDeleteMany, bulkRestoreOne, bulkRestoreMany, bulkForceDeleteOne, bulkForceDeleteMany:
		restore := op.kind == bulkRestoreOne || op.kind == bulkRestoreMany
		soft := r.policy.softDeletes && (op.kind == bulkDeleteOne || op.kind == bulkDeleteMany)
		many := op.kind == bulkDeleteMany || op.kind == bulkRestoreMany || op.kind == bulkForceDeleteMany
		if restore || soft {
			filter, update, err := q.trashUpdate(soft, now)
			if err != nil {
				return nil, err
			}
			if many {
				return mongo.NewUpdateManyModel().SetFilter(filter).SetUpdate(update), nil
			}
			return mongo.NewUpdateOneModel().SetFilter(filter).SetUpdate(update), nil
		}
		if many {
			return mongo.NewDeleteManyModel().SetFilter(q.filter()), nil
		}
		return mongo.NewDeleteOneModel().SetFilter(q.filter()), nil
	default:
		return nil, ErrInvalidQuery
	}
}

func singleIDEquality(filters []bson.D) bool {
	if len(filters) != 1 || len(filters[0]) != 1 || filters[0][0].Key != "_id" {
		return false
	}
	value, ok := filters[0][0].Value.(bson.D)
	if !ok || len(value) != 1 || value[0].Key != "$eq" {
		return false
	}
	switch id := value[0].Value.(type) {
	case bson.ObjectID:
		return !id.IsZero()
	case string:
		return id != ""
	default:
		return false
	}
}

// BulkWrite validates the entire batch before sending any write to MongoDB.
// Ordered=false may continue after server-side write errors. This is not atomic
// unless executed inside a transaction; partial results and driver errors are preserved.
// Soft deletes and restores are counted as updates in the native bulk result.
func (r *Repository[T]) BulkWrite(ctx context.Context, ordered bool, operations ...BulkOperation[T]) (*mongo.BulkWriteResult, error) {
	if len(operations) == 0 {
		return nil, ErrInvalidQuery
	}
	models := make([]mongo.WriteModel, 0, len(operations))
	now := nowUTC()
	for i, op := range operations {
		model, err := r.bulkModel(op, now)
		if err != nil {
			return nil, fmt.Errorf("mongodb: bulk operation %d: %w", i, err)
		}
		models = append(models, model)
	}
	intent := WriteIntent{Kind: BulkWriting, Many: true, BatchSize: len(models), Ordered: ordered}
	if len(r.policy.observers) != 0 {
		for _, op := range operations {
			intent.Operations = append(intent.Operations, op.eventKind(r.policy.softDeletes))
		}
	}
	return observeWrite(ctx, r, intent, nil, nil, nil, func() (*mongo.BulkWriteResult, error) {
		return r.collection.BulkWrite(ctx, models, options.BulkWrite().SetOrdered(ordered))
	})
}
