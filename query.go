package mongodb

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const DefaultLimit int64 = 100
const MaxLimit int64 = 1000

// Query is a value builder. Builder methods do not mutate existing slices.
// Treat supplied BSON values as immutable after passing them to a Query.
// Only construct filters from trusted field names and validated values.
type Query[T any] struct {
	repo           *Repository[T]
	filters        []bson.D
	sort           bson.D
	limit, skip    int64
	err            error
	visibility     trashVisibility
	disabledScopes []string
	projection     bson.D
}

func validField(field string) bool {
	if field == "" || strings.ContainsRune(field, 0) {
		return false
	}
	for _, part := range strings.Split(field, ".") {
		if part == "" || strings.HasPrefix(part, "$") {
			return false
		}
	}
	return true
}
func (q Query[T]) invalid(reason string) Query[T] {
	if q.err == nil {
		q.err = fmt.Errorf("%w: %s", ErrInvalidQuery, reason)
	}
	return q
}
func (q Query[T]) Where(field string, value any) Query[T] {
	if !validField(field) {
		return q.invalid("invalid field")
	}
	return q.WhereOp(field, "$eq", value)
}
func (q Query[T]) WhereOp(field, operator string, value any) Query[T] {
	if !validField(field) {
		return q.invalid("invalid field")
	}
	switch operator {
	case "$eq", "$ne", "$gt", "$gte", "$lt", "$lte", "$in", "$nin", "$exists":
	default:
		return q.invalid("unsupported operator")
	}
	return q.WhereRaw(bson.D{{Key: field, Value: bson.D{{Key: operator, Value: value}}}})
}

// WhereRaw accepts trusted BSON filters, not arbitrary client input.
func (q Query[T]) WhereRaw(filter bson.D) Query[T] {
	if len(filter) == 0 {
		return q.invalid("empty raw filter")
	}
	next := append([]bson.D(nil), q.filters...)
	q.filters = append(next, append(bson.D(nil), filter...))
	return q
}
func (q Query[T]) OrderBy(field string, direction int) Query[T] {
	if !validField(field) || (direction != 1 && direction != -1) {
		return q.invalid("invalid sort")
	}
	next := append(bson.D(nil), q.sort...)
	for i := range next {
		if next[i].Key == field {
			next[i].Value = direction
			q.sort = next
			return q
		}
	}
	q.sort = append(next, bson.E{Key: field, Value: direction})
	return q
}
func (q Query[T]) Limit(n int64) Query[T] {
	if n < 1 || n > MaxLimit {
		return q.invalid("limit out of range")
	}
	q.limit = n
	return q
}
func (q Query[T]) Skip(n int64) Query[T] {
	if n < 0 {
		return q.invalid("negative skip")
	}
	q.skip = n
	return q
}
func (q Query[T]) filter() bson.D {
	return combineFilters(q.allFilters(q.visibility))
}

func combineFilters(filters []bson.D) bson.D {
	switch len(filters) {
	case 0:
		return bson.D{}
	case 1:
		return filters[0]
	}
	parts := make(bson.A, len(filters))
	for i, f := range filters {
		parts[i] = f
	}
	return bson.D{{Key: "$and", Value: parts}}
}
func (q Query[T]) check() error {
	if q.err != nil {
		return q.err
	}
	if q.repo == nil || q.repo.collection == nil {
		return ErrInvalidQuery
	}
	return nil
}
func (q Query[T]) checkContext(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := q.check(); err != nil {
		return err
	}
	if transactionFrom(ctx) == nil {
		return nil
	}
	return checkTransactionContext(ctx, q.repo.collection.Database().Client())
}

func (q Query[T]) effectiveLimit() int64 {
	if q.limit == 0 {
		return DefaultLimit
	}
	return q.limit
}
func closeCursor(ctx context.Context, cursor *mongo.Cursor) {
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = cursor.Close(cleanup)
}

func (q Query[T]) Get(ctx context.Context) ([]T, error) {
	if err := q.checkContext(ctx); err != nil {
		return nil, err
	}
	opts := options.Find().SetLimit(q.effectiveLimit()).SetSkip(q.skip)
	if len(q.sort) > 0 {
		opts.SetSort(q.sort)
	}
	if len(q.projection) > 0 {
		opts.SetProjection(q.projection)
	}
	cursor, err := q.repo.collection.Find(ctx, q.filter(), opts)
	if err != nil {
		return nil, err
	}
	defer closeCursor(ctx, cursor)
	rows := make([]T, 0)
	err = cursor.All(ctx, &rows)
	return rows, err
}
func (q Query[T]) First(ctx context.Context) (T, error) {
	var out T
	if err := q.checkContext(ctx); err != nil {
		return out, err
	}
	opts := options.FindOne().SetSkip(q.skip)
	if len(q.sort) > 0 {
		opts.SetSort(q.sort)
	}
	if len(q.projection) > 0 {
		opts.SetProjection(q.projection)
	}
	err := q.repo.collection.FindOne(ctx, q.filter(), opts).Decode(&out)
	return out, err
}

// Count returns total matches, ignoring limit, skip and sort.
func (q Query[T]) Count(ctx context.Context) (int64, error) {
	if err := q.checkContext(ctx); err != nil {
		return 0, err
	}
	return q.repo.collection.CountDocuments(ctx, q.filter())
}
func (q Query[T]) writeCheck() error {
	if err := q.check(); err != nil {
		return err
	}
	if len(q.filters) == 0 {
		return ErrUnsafeWrite
	}
	if q.skip != 0 || q.limit != 0 || len(q.sort) != 0 || len(q.projection) != 0 {
		return q.invalid("write queries cannot have sort, skip, limit or projection").err
	}
	return nil
}
func checkUpdate(update bson.D) error {
	if len(update) == 0 {
		return ErrInvalidQuery
	}
	for _, op := range update {
		if !strings.HasPrefix(op.Key, "$") {
			return ErrInvalidQuery
		}
	}
	return nil
}

// UpdateOne/Many accept trusted update operators; empty filters are rejected.
func (q Query[T]) UpdateOne(ctx context.Context, update bson.D) (*mongo.UpdateResult, error) {
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	prepared, err := q.repo.prepareUpdate(update, nowUTC())
	if err != nil {
		return nil, err
	}
	filter := q.filter()
	return observeWrite(ctx, q.repo, WriteIntent{Kind: Updating, Many: false}, filter, prepared, nil, func() (*mongo.UpdateResult, error) {
		return q.repo.collection.UpdateOne(ctx, filter, prepared)
	})
}
func (q Query[T]) UpdateMany(ctx context.Context, update bson.D) (*mongo.UpdateResult, error) {
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	prepared, err := q.repo.prepareUpdate(update, nowUTC())
	if err != nil {
		return nil, err
	}
	filter := q.filter()
	return observeWrite(ctx, q.repo, WriteIntent{Kind: Updating, Many: true}, filter, prepared, nil, func() (*mongo.UpdateResult, error) {
		return q.repo.collection.UpdateMany(ctx, filter, prepared)
	})
}
func (q Query[T]) DeleteOne(ctx context.Context) (*mongo.DeleteResult, error) {
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	if q.repo.policy.softDeletes {
		return q.softDelete(ctx, false)
	}
	filter := q.filter()
	return observeWrite(ctx, q.repo, WriteIntent{Kind: Deleting, Many: false}, filter, nil, nil, func() (*mongo.DeleteResult, error) {
		return q.repo.collection.DeleteOne(ctx, filter)
	})
}
func (q Query[T]) DeleteMany(ctx context.Context) (*mongo.DeleteResult, error) {
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	if q.repo.policy.softDeletes {
		return q.softDelete(ctx, true)
	}
	filter := q.filter()
	return observeWrite(ctx, q.repo, WriteIntent{Kind: Deleting, Many: true}, filter, nil, nil, func() (*mongo.DeleteResult, error) {
		return q.repo.collection.DeleteMany(ctx, filter)
	})
}
