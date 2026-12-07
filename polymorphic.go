package mongodb

import (
	"context"
	"fmt"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MorphReference describes a polymorphic foreign key. Discriminators are
// application-defined allowlisted names, never arbitrary collection names.
type MorphReference[K RelationID] struct {
	Type string
	ID   K
}

type MorphTarget[C any, K RelationID] struct {
	Query Query[C]
	Field string
	Key   RelationKey[C, K]
}

// MorphTo batches each known discriminator independently and preserves parent
// order. C is a shared DTO or interface-compatible document type. Missing
// references and scoped/deleted targets yield nil; unknown types fail closed.
func MorphTo[P, C any, K RelationID](ctx context.Context, parents []P, reference func(P) (MorphReference[K], bool), targets map[string]MorphTarget[C, K], opts RelationOptions) ([]*C, error) {
	cfg, err := opts.normalized()
	if err != nil {
		return nil, err
	}
	if reference == nil || len(targets) == 0 {
		return nil, ErrInvalidQuery
	}
	if len(parents) > cfg.MaxRows {
		return nil, ErrRelationLimit
	}
	type group struct {
		ids       []K
		positions []int
	}
	groups := make(map[string]*group)
	order := make([]string, 0)
	for i, parent := range parents {
		ref, ok := reference(parent)
		if !ok {
			continue
		}
		if _, exists := targets[ref.Type]; !exists {
			return nil, fmt.Errorf("%w: unknown morph type", ErrRelationKey)
		}
		g := groups[ref.Type]
		if g == nil {
			g = &group{}
			groups[ref.Type] = g
			order = append(order, ref.Type)
		}
		g.ids = append(g.ids, ref.ID)
		g.positions = append(g.positions, i)
	}
	out := make([]*C, len(parents))
	for _, kind := range order {
		g := groups[kind]
		target := targets[kind]
		loaded, err := HasOne(ctx, g.ids, target.Query, target.Field,
			func(k K) (K, bool) { return k, true }, target.Key, cfg)
		if err != nil {
			return nil, err
		}
		for i, pos := range g.positions {
			out[pos] = loaded[i]
		}
	}
	return out, nil
}

// MorphMany loads inverse polymorphic relations with both the discriminator
// and foreign key predicates. The discriminator is a trusted registered value.
func MorphMany[P, C any, K RelationID](ctx context.Context, parents []P, children Query[C], typeField, kind, foreignField string, parentKey RelationKey[P, K], childKey RelationKey[C, K], opts RelationOptions) ([][]C, error) {
	if kind == "" || !validField(typeField) || typeField == foreignField {
		return nil, ErrInvalidQuery
	}
	return HasMany(ctx, parents, children.Where(typeField, kind), foreignField, parentKey, childKey, opts)
}

// MorphOne is the singular inverse; multiple matches are errors.
func MorphOne[P, C any, K RelationID](ctx context.Context, parents []P, children Query[C], typeField, kind, foreignField string, parentKey RelationKey[P, K], childKey RelationKey[C, K], opts RelationOptions) ([]*C, error) {
	if kind == "" || !validField(typeField) || typeField == foreignField {
		return nil, ErrInvalidQuery
	}
	return HasOne(ctx, parents, children.Where(typeField, kind), foreignField, parentKey, childKey, opts)
}

// MorphToMany uses a discriminator on the pivot to isolate models sharing IDs.
func MorphToMany[P, J, C any, PK, CK RelationID](ctx context.Context, parents []P, pivot Query[J], related Query[C], typeField, kind, pivotParentField, relatedField string, parentKey RelationKey[P, PK], pivotParentKey RelationKey[J, PK], pivotRelatedKey RelationKey[J, CK], relatedKey RelationKey[C, CK], opts RelationOptions) ([][]C, error) {
	if kind == "" || !validField(typeField) || typeField == pivotParentField {
		return nil, ErrInvalidQuery
	}
	return BelongsToMany(ctx, parents, pivot.Where(typeField, kind), related, pivotParentField, relatedField, parentKey, pivotParentKey, pivotRelatedKey, relatedKey, opts)
}

// MorphKindScope is a reusable discriminator predicate for explicit queries.
func MorphKindScope(field, kind string) Scope {
	return func() bson.D {
		if !validField(field) || kind == "" {
			return nil
		}
		return bson.D{{Key: field, Value: kind}}
	}
}
