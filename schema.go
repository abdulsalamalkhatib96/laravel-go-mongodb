package mongodb

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

var ErrCollectionExists = errors.New("mongodb: collection already exists")

var ErrIndexConflict = errors.New("mongodb: index definition conflict")

// Schema provides explicit MongoDB DDL operations for one named connection.
// It does not execute automatically at application startup.
type Schema struct {
	db *mongo.Database
}

func NewSchema(s *Service) (*Schema, error) {
	if s == nil {
		return nil, ErrInvalidQuery
	}
	db, err := s.Database()
	if err != nil {
		return nil, err
	}
	return &Schema{db: db}, nil
}

func validCollection(name string) bool {
	return strings.TrimSpace(name) == name && name != "" && !strings.ContainsAny(name, "\x00$") &&
		!strings.HasPrefix(name, "system.") && name != migrationCollection && name != migrationLockCollection
}

func (s *Schema) command(ctx context.Context, command bson.D) error {
	if s == nil || s.db == nil {
		return ErrInvalidQuery
	}
	command = append(command, bson.E{Key: "writeConcern", Value: bson.D{{Key: "w", Value: "majority"}}})
	return s.db.RunCommand(ctx, command).Err()
}

// CreateCollection creates a collection, optionally with a MongoDB validator.
// Existing collection names are errors; no validator is silently replaced.
func (s *Schema) CreateCollection(ctx context.Context, name string, validator bson.D) error {
	if !validCollection(name) {
		return ErrInvalidQuery
	}
	if s == nil || s.db == nil {
		return ErrInvalidQuery
	}
	// The server can accept an identical create as a no-op. A migration must
	// not assume ownership of an existing namespace. DDL must be exclusive.
	db := s.db.Client().Database(s.db.Name(), options.Database().SetReadPreference(readpref.Primary()))
	names, err := db.ListCollectionNames(ctx, bson.D{{Key: "name", Value: name}})
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return ErrCollectionExists
	}
	command := bson.D{{Key: "create", Value: name}}
	if len(validator) != 0 {
		command = append(command, bson.E{Key: "validator", Value: validator})
	}
	return s.command(ctx, command)
}

// SetValidator uses collMod. An empty non-nil validator removes validation.
func (s *Schema) SetValidator(ctx context.Context, name string, validator bson.D, level, action string) error {
	if !validCollection(name) || validator == nil ||
		(level != "strict" && level != "moderate" && level != "off") ||
		(action != "error" && action != "warn") {
		return ErrInvalidQuery
	}
	return s.command(ctx, bson.D{
		{Key: "collMod", Value: name},
		{Key: "validator", Value: validator},
		{Key: "validationLevel", Value: level},
		{Key: "validationAction", Value: action},
	})
}

// DropCollection is deliberately explicit and destructive. Never call it
// automatically as part of index reconciliation.
func (s *Schema) DropCollection(ctx context.Context, name string) error {
	if !validCollection(name) {
		return ErrInvalidQuery
	}
	return s.command(ctx, bson.D{{Key: "drop", Value: name}})
}

// IndexSpec supports named ascending/descending compound indexes, unique,
// sparse, TTL and partial filters. Other index types remain available via Raw.
type IndexSpec struct {
	Name    string
	Keys    bson.D
	Unique  bool
	Sparse  bool
	TTL     *int32
	Partial bson.D
}

func (i IndexSpec) document() (bson.D, error) {
	if i.Name == "" || i.Name == "_id_" || i.Name == "*" || strings.ContainsRune(i.Name, 0) || len(i.Keys) == 0 {
		return nil, ErrInvalidQuery
	}
	keys := make(bson.D, 0, len(i.Keys))
	seen := map[string]bool{}
	for _, k := range i.Keys {
		n, ok := indexDirection(k.Value)
		if !validField(k.Key) || seen[k.Key] || !ok {
			return nil, ErrInvalidQuery
		}
		seen[k.Key] = true
		keys = append(keys, bson.E{Key: k.Key, Value: n})
	}
	if i.TTL != nil && (*i.TTL < 0 || len(keys) != 1 || keys[0].Key == "_id") {
		return nil, ErrInvalidQuery
	}
	if i.Sparse && len(i.Partial) != 0 {
		return nil, ErrInvalidQuery
	}
	doc := bson.D{{Key: "key", Value: keys}, {Key: "name", Value: i.Name}}
	if i.Unique {
		doc = append(doc, bson.E{Key: "unique", Value: true})
	}
	if i.Sparse {
		doc = append(doc, bson.E{Key: "sparse", Value: true})
	}
	if i.TTL != nil {
		doc = append(doc, bson.E{Key: "expireAfterSeconds", Value: *i.TTL})
	}
	if len(i.Partial) != 0 {
		doc = append(doc, bson.E{Key: "partialFilterExpression", Value: i.Partial})
	}
	return doc, nil
}

func indexDirection(v any) (int32, bool) {
	switch n := v.(type) {
	case int:
		if n == 1 || n == -1 {
			return int32(n), true
		}
	case int32:
		if n == 1 || n == -1 {
			return n, true
		}
	case int64:
		if n == 1 || n == -1 {
			return int32(n), true
		}
	}
	return 0, false
}

type IndexPlan struct {
	Create    []string
	Unchanged []string
	Conflicts []string
	Extra     []string
}

func indexComparable(doc bson.D) (bson.D, error) {
	// BSON round-trip normalizes int-sized values and nested documents.
	data, err := bson.Marshal(doc)
	if err != nil {
		return nil, err
	}
	var out bson.D
	err = bson.Unmarshal(data, &out)
	return out, err
}

func indexEquivalent(existing bson.D, desired bson.D) bool {
	// Preserve key order and conservatively compare all options. Unknown
	// options (collation, hidden, text, etc.) are conflicts, never ignored.
	normalize := func(doc bson.D) map[string]any {
		out := make(map[string]any)
		for _, e := range doc {
			switch e.Key {
			case "v", "ns", "background":
				continue
			case "unique", "sparse":
				if e.Value == false {
					continue
				}
			case "expireAfterSeconds":
				switch n := e.Value.(type) {
				case int32:
					e.Value = int64(n)
				case int64:
				default:
					return nil
				}
			case "key":
				entries, ok := e.Value.(bson.D)
				if !ok {
					return nil
				}
				keys := make(bson.D, 0, len(entries))
				for _, k := range entries {
					n, ok := indexDirection(k.Value)
					if !ok {
						return nil
					}
					keys = append(keys, bson.E{Key: k.Key, Value: n})
				}
				e.Value = keys
			}
			out[e.Key] = e.Value
		}
		return out
	}
	a, b := normalize(existing), normalize(desired)
	return a != nil && b != nil && reflect.DeepEqual(a, b)
}

func (s *Schema) PlanIndexes(ctx context.Context, collection string, specs ...IndexSpec) (IndexPlan, error) {
	var plan IndexPlan
	if s == nil || s.db == nil || !validCollection(collection) {
		return plan, ErrInvalidQuery
	}
	desired := make(map[string]bson.D, len(specs))
	for _, spec := range specs {
		doc, err := spec.document()
		if err != nil {
			return plan, err
		}
		if _, exists := desired[spec.Name]; exists {
			return plan, ErrInvalidQuery
		}
		desired[spec.Name], err = indexComparable(doc)
		if err != nil {
			return plan, err
		}
	}
	existing := make(map[string]bson.D)
	cursor, err := s.db.Collection(collection).Indexes().List(ctx)
	if err != nil {
		var commandErr mongo.CommandError
		if !errors.As(err, &commandErr) || commandErr.Code != 26 {
			return plan, err
		}
	} else {
		defer closeCursor(ctx, cursor)
		for cursor.Next(ctx) {
			var doc bson.D
			if err := cursor.Decode(&doc); err != nil {
				return plan, err
			}
			for _, field := range doc {
				if field.Key == "name" {
					name, ok := field.Value.(string)
					if !ok {
						return plan, ErrInvalidQuery
					}
					existing[name] = doc
				}
			}
		}
		if err := cursor.Err(); err != nil {
			return plan, err
		}
	}
	for _, spec := range specs {
		old, ok := existing[spec.Name]
		switch {
		case !ok:
			plan.Create = append(plan.Create, spec.Name)
		case indexEquivalent(old, desired[spec.Name]):
			plan.Unchanged = append(plan.Unchanged, spec.Name)
		default:
			plan.Conflicts = append(plan.Conflicts, spec.Name)
		}
	}
	for name := range existing {
		if _, ok := desired[name]; !ok && name != "_id_" {
			plan.Extra = append(plan.Extra, name)
		}
	}
	slices.Sort(plan.Extra)
	return plan, nil
}

// ReconcileIndexes creates missing named indexes and leaves extra indexes
// untouched. A conflict aborts before writes. MongoDB also validates existing
// specs in createIndexes, including conflicts introduced after planning.
func (s *Schema) ReconcileIndexes(ctx context.Context, collection string, specs ...IndexSpec) (IndexPlan, error) {
	plan, err := s.PlanIndexes(ctx, collection, specs...)
	if err != nil {
		return plan, err
	}
	if len(plan.Conflicts) != 0 {
		return plan, fmt.Errorf("%w: %v", ErrIndexConflict, plan.Conflicts)
	}
	if len(specs) == 0 {
		return plan, nil
	}
	docs := make(bson.A, 0, len(specs))
	for _, spec := range specs {
		doc, err := spec.document()
		if err != nil {
			return plan, err
		}
		docs = append(docs, doc)
	}
	err = s.command(ctx, bson.D{{Key: "createIndexes", Value: collection}, {Key: "indexes", Value: docs}})
	return plan, err
}

// DropIndex is explicit; _id_ and wildcard drops are forbidden.
func (s *Schema) DropIndex(ctx context.Context, collection, name string) error {
	if !validCollection(collection) || name == "" || name == "_id_" || name == "*" || strings.ContainsRune(name, 0) {
		return ErrInvalidQuery
	}
	return s.command(ctx, bson.D{{Key: "dropIndexes", Value: collection}, {Key: "index", Value: name}})
}
