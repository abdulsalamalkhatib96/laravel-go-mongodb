package mongodb

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

const (
	CreatedAtField = "created_at"
	UpdatedAtField = "updated_at"
	DeletedAtField = "deleted_at"
)

var ErrSoftDeletesDisabled = errors.New("mongodb: soft deletes not enabled")

type namedScope struct {
	name   string
	filter bson.D
}

type collectionPolicy struct {
	timestamps  bool
	softDeletes bool
	scopes      []namedScope
	observers   []ModelObserver
}

// CollectionOption configures an immutable repository policy. Use the provided constructors.
type CollectionOption func(*collectionPolicy) error

func WithTimestamps() CollectionOption {
	return func(p *collectionPolicy) error { p.timestamps = true; return nil }
}

func WithSoftDeletes() CollectionOption {
	return func(p *collectionPolicy) error { p.softDeletes = true; return nil }
}

// WithGlobalScope installs a fixed trusted BSON predicate. It applies to query reads
// and mutations, not inserts. Scopes are convenience filters, not authorization.
func WithGlobalScope(name string, filter bson.D) CollectionOption {
	return func(p *collectionPolicy) error {
		if strings.TrimSpace(name) == "" || len(filter) == 0 {
			return ErrInvalidQuery
		}
		for _, s := range p.scopes {
			if s.name == name {
				return fmt.Errorf("%w: duplicate scope %q", ErrInvalidQuery, name)
			}
		}
		// Round-trip BSON to prevent later caller mutation of nested map/slice values.
		data, err := bson.Marshal(filter)
		if err != nil {
			return err
		}
		var copy bson.D
		if err := bson.Unmarshal(data, &copy); err != nil {
			return err
		}
		p.scopes = append(p.scopes, namedScope{name: name, filter: copy})
		return nil
	}
}

// Scope is a reusable local query predicate, constructed from trusted values.
type Scope func() bson.D

func (q Query[T]) Scope(scope Scope) Query[T] {
	if scope == nil {
		return q.invalid("nil scope")
	}
	return q.WhereRaw(scope())
}

// WithoutGlobalScope disables exactly one named predicate on this query only.
// This is an explicit privileged escape hatch; soft-delete visibility is separate.
func (q Query[T]) WithoutGlobalScope(name string) Query[T] {
	if q.repo == nil {
		return q.invalid("missing repository")
	}
	for _, s := range q.repo.policy.scopes {
		if s.name == name {
			q.disabledScopes = append(slices.Clone(q.disabledScopes), name)
			return q
		}
	}
	return q.invalid("unknown global scope")
}

type trashVisibility uint8

const (
	activeOnly trashVisibility = iota
	withTrashed
	onlyTrashed
)

func (q Query[T]) WithTrashed() Query[T] {
	if q.repo == nil || !q.repo.policy.softDeletes {
		return q.invalid("soft deletes not enabled")
	}
	q.visibility = withTrashed
	return q
}
func (q Query[T]) OnlyTrashed() Query[T] {
	if q.repo == nil || !q.repo.policy.softDeletes {
		return q.invalid("soft deletes not enabled")
	}
	q.visibility = onlyTrashed
	return q
}

func (q Query[T]) allFilters(visibility trashVisibility) []bson.D {
	filters := slices.Clone(q.filters)
	if q.repo == nil {
		return filters
	}
	for _, scope := range q.repo.policy.scopes {
		if !slices.Contains(q.disabledScopes, scope.name) {
			filters = append(filters, scope.filter)
		}
	}
	if q.repo.policy.softDeletes {
		switch visibility {
		case activeOnly:
			filters = append(filters, bson.D{{Key: DeletedAtField, Value: nil}})
		case onlyTrashed:
			filters = append(filters, bson.D{{Key: DeletedAtField, Value: bson.D{{Key: "$ne", Value: nil}}}})
		}
	}
	return filters
}

func nowUTC() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }

func setField(doc bson.D, key string, value any) bson.D {
	out := make(bson.D, 0, len(doc)+1)
	for _, field := range doc {
		if field.Key != key {
			out = append(out, field)
		}
	}
	return append(out, bson.E{Key: key, Value: value})
}

func (r *Repository[T]) prepareInsert(doc T, now time.Time) (any, error) {
	if !r.policy.timestamps && !r.policy.softDeletes {
		return doc, nil
	}
	data, err := bson.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var fields bson.D
	if err := bson.Unmarshal(data, &fields); err != nil {
		return nil, err
	}
	if r.policy.timestamps {
		fields = setField(fields, CreatedAtField, now)
		fields = setField(fields, UpdatedAtField, now)
	}
	if r.policy.softDeletes {
		fields = setField(fields, DeletedAtField, nil)
	}
	return fields, nil
}

func (r *Repository[T]) managed(path string) bool {
	root, _, _ := strings.Cut(path, ".")
	return (r.policy.timestamps && (root == CreatedAtField || root == UpdatedAtField)) ||
		(r.policy.softDeletes && root == DeletedAtField)
}

func (r *Repository[T]) prepareUpdate(update bson.D, now time.Time) (bson.D, error) {
	if err := checkUpdate(update); err != nil {
		return nil, err
	}
	if !r.policy.timestamps && !r.policy.softDeletes {
		return update, nil
	}
	out := make(bson.D, 0, len(update)+1)
	seen := map[string]bool{}
	hasSet := false
	for _, op := range update {
		if seen[op.Key] {
			return nil, ErrInvalidQuery
		}
		seen[op.Key] = true
		data, err := bson.Marshal(op.Value)
		if err != nil {
			return nil, err
		}
		var fields bson.D
		if err := bson.Unmarshal(data, &fields); err != nil {
			return nil, err
		}
		for _, field := range fields {
			if r.managed(field.Key) {
				return nil, fmt.Errorf("%w: managed field %q", ErrInvalidQuery, field.Key)
			}
			if op.Key == "$rename" {
				target, ok := field.Value.(string)
				if !ok || r.managed(target) {
					return nil, ErrInvalidQuery
				}
			}
		}
		if op.Key == "$set" {
			hasSet = true
			if r.policy.timestamps {
				fields = setField(fields, UpdatedAtField, now)
			}
		}
		out = append(out, bson.E{Key: op.Key, Value: fields})
	}
	if r.policy.timestamps && !hasSet {
		out = append(out, bson.E{Key: "$set", Value: bson.D{{Key: UpdatedAtField, Value: now}}})
	}
	return out, nil
}

func (q Query[T]) trashUpdate(deleted bool, now time.Time) (bson.D, bson.D, error) {
	if err := q.writeCheck(); err != nil {
		return nil, nil, err
	}
	if !q.repo.policy.softDeletes {
		return nil, nil, ErrSoftDeletesDisabled
	}
	if (deleted && q.visibility == onlyTrashed) || (!deleted && q.visibility == activeOnly) {
		if !deleted {
			// Restore is intentionally allowed on a regular query: it selects trashed records.
		} else {
			return nil, nil, q.invalid("cannot soft-delete an only-trashed query").err
		}
	}
	var value any
	visibility := onlyTrashed
	if deleted {
		value = now
		visibility = activeOnly
	}
	fields := bson.D{{Key: DeletedAtField, Value: value}}
	if q.repo.policy.timestamps {
		fields = append(fields, bson.E{Key: UpdatedAtField, Value: now})
	}
	return combineFilters(q.allFilters(visibility)), bson.D{{Key: "$set", Value: fields}}, nil
}

func (q Query[T]) softDelete(ctx context.Context, many bool) (*mongo.DeleteResult, error) {
	filter, update, err := q.trashUpdate(true, nowUTC())
	if err != nil {
		return nil, err
	}
	result, err := observeWrite(ctx, q.repo, WriteIntent{Kind: SoftDeleting, Many: many}, filter, update, nil, func() (*mongo.UpdateResult, error) {
		if many {
			return q.repo.collection.UpdateMany(ctx, filter, update)
		}
		return q.repo.collection.UpdateOne(ctx, filter, update)
	})
	if result == nil {
		return nil, err
	}
	return &mongo.DeleteResult{DeletedCount: result.ModifiedCount, Acknowledged: result.Acknowledged}, err
}

func (q Query[T]) RestoreOne(ctx context.Context) (*mongo.UpdateResult, error) {
	filter, update, err := q.trashUpdate(false, nowUTC())
	if err != nil {
		return nil, err
	}
	return observeWrite(ctx, q.repo, WriteIntent{Kind: Restoring, Many: false}, filter, update, nil, func() (*mongo.UpdateResult, error) {
		return q.repo.collection.UpdateOne(ctx, filter, update)
	})
}

func (q Query[T]) RestoreMany(ctx context.Context) (*mongo.UpdateResult, error) {
	filter, update, err := q.trashUpdate(false, nowUTC())
	if err != nil {
		return nil, err
	}
	return observeWrite(ctx, q.repo, WriteIntent{Kind: Restoring, Many: true}, filter, update, nil, func() (*mongo.UpdateResult, error) {
		return q.repo.collection.UpdateMany(ctx, filter, update)
	})
}

// ForceDeleteOne/Many permanently remove documents matching the selected visibility
// and scopes. Use OnlyTrashed or WithTrashed explicitly when purging trashed documents.
func (q Query[T]) ForceDeleteOne(ctx context.Context) (*mongo.DeleteResult, error) {
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	filter := q.filter()
	return observeWrite(ctx, q.repo, WriteIntent{Kind: ForceDeleting, Many: false}, filter, nil, nil, func() (*mongo.DeleteResult, error) {
		return q.repo.collection.DeleteOne(ctx, filter)
	})
}
func (q Query[T]) ForceDeleteMany(ctx context.Context) (*mongo.DeleteResult, error) {
	if err := q.writeCheck(); err != nil {
		return nil, err
	}
	filter := q.filter()
	return observeWrite(ctx, q.repo, WriteIntent{Kind: ForceDeleting, Many: true}, filter, nil, nil, func() (*mongo.DeleteResult, error) {
		return q.repo.collection.DeleteMany(ctx, filter)
	})
}
