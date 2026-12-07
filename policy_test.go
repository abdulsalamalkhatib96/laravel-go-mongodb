package mongodb

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestNamedConnections(t *testing.T) {
	cfg := Config{URI: "mongodb://localhost:27017", Database: "main", OperationTimeout: time.Second,
		Connections: map[string]ConnectionConfig{"reports": {URI: "mongodb://localhost:27017", Database: "reports"}}}
	s, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.Connection("reports")
	if err != nil || child == s || child.cfg.Database != "reports" || child.cfg.OperationTimeout != time.Second {
		t.Fatalf("named connection: %v", err)
	}
	cfg.Connections["reports"] = ConnectionConfig{}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.Connection("reports")
			if err != nil || got != child {
				t.Error("unstable named connection")
			}
		}()
	}
	wg.Wait()
	if _, err := s.Connection("missing"); !errors.Is(err, ErrUnknownConnection) {
		t.Fatalf("unknown connection: %v", err)
	}
	if got, err := s.Connection("default"); err != nil || got != s {
		t.Fatalf("default: %v", err)
	}
	if err := s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := child.Client(); !errors.Is(err, ErrClosed) {
		t.Fatalf("child remained open: %v", err)
	}
	if _, err := s.Connection("reports"); !errors.Is(err, ErrClosed) {
		t.Fatalf("root remained open: %v", err)
	}
	cfg.Connections = map[string]ConnectionConfig{"default": {URI: cfg.URI, Database: "invalid"}}
	if _, err := NewService(cfg); err == nil {
		t.Fatal("accepted reserved connection name")
	}
}

func testPolicy(t *testing.T) *Repository[bson.D] {
	t.Helper()
	p := collectionPolicy{}
	filter := bson.D{{Key: "tenant", Value: bson.D{{Key: "$eq", Value: "a"}}}}
	for _, opt := range []CollectionOption{WithSoftDeletes(), WithTimestamps(), WithGlobalScope("tenant", filter)} {
		if err := opt(&p); err != nil {
			t.Fatal(err)
		}
	}
	filter[0].Value.(bson.D)[0].Value = "b"
	return &Repository[bson.D]{collection: &mongo.Collection{}, policy: p}
}

func TestPolicyFiltersAndGuards(t *testing.T) {
	r := testPolicy(t)
	base := r.Query()
	if len(base.allFilters(activeOnly)) != 2 {
		t.Fatal("missing default filters")
	}
	if !errors.Is(base.writeCheck(), ErrUnsafeWrite) {
		t.Fatal("implicit scopes permitted unrestricted mutation")
	}
	local := base.Scope(func() bson.D { return bson.D{{Key: "active", Value: true}} })
	branch := local.WithoutGlobalScope("tenant").WithTrashed()
	if len(branch.allFilters(branch.visibility)) != 1 || len(local.allFilters(local.visibility)) != 3 {
		t.Fatal("scope branch leaked into original query")
	}
	want := bson.D{{Key: "tenant", Value: bson.D{{Key: "$eq", Value: "a"}}}}
	if !reflect.DeepEqual(base.allFilters(withTrashed)[0], want) {
		t.Fatal("global filter alias leaked")
	}
	if !errors.Is(base.WithoutGlobalScope("missing").check(), ErrInvalidQuery) {
		t.Fatal("unknown scope accepted")
	}
	if _, _, err := base.trashUpdate(false, nowUTC()); !errors.Is(err, ErrUnsafeWrite) {
		t.Fatal("unfiltered restore accepted")
	}
	if _, _, err := local.OnlyTrashed().trashUpdate(true, nowUTC()); err == nil {
		t.Fatal("only-trashed delete accepted")
	}
}

func TestManagedFieldsAndBulkValidation(t *testing.T) {
	r := testPolicy(t)
	now := time.Date(2026, 12, 7, 1, 2, 3, 0, time.UTC)
	input := bson.D{{Key: "amount", Value: 10}, {Key: CreatedAtField, Value: "ignored"}}
	doc, err := r.prepareInsert(input, now)
	if err != nil {
		t.Fatal(err)
	}
	fields := doc.(bson.D)
	if !reflect.DeepEqual(fields, bson.D{{Key: "amount", Value: int32(10)}, {Key: CreatedAtField, Value: now}, {Key: UpdatedAtField, Value: now}, {Key: DeletedAtField, Value: nil}}) {
		t.Fatalf("unexpected insert: %#v", fields)
	}
	if input[1].Value != "ignored" {
		t.Fatal("mutated input")
	}
	update := bson.D{{Key: "$inc", Value: bson.D{{Key: "amount", Value: 1}}}}
	prepared, err := r.prepareUpdate(update, now)
	if err != nil || len(prepared) != 2 || prepared[1].Key != "$set" || len(update) != 1 {
		t.Fatalf("update: %v %v", prepared, err)
	}
	for _, bad := range []bson.D{
		{{Key: "$set", Value: bson.D{{Key: UpdatedAtField, Value: now}}}},
		{{Key: "$unset", Value: bson.D{{Key: DeletedAtField, Value: ""}}}},
		{{Key: "$rename", Value: bson.D{{Key: "x", Value: CreatedAtField}}}},
	} {
		if _, err := r.prepareUpdate(bad, now); !errors.Is(err, ErrInvalidQuery) {
			t.Fatalf("managed field mutation: %v", err)
		}
	}
	if _, err := r.bulkModel(r.Query().BulkDeleteMany(), now); !errors.Is(err, ErrUnsafeWrite) {
		t.Fatalf("unguarded bulk: %v", err)
	}
	if _, err := r.bulkModel(testPolicy(t).BulkInsert(input), now); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("foreign repository: %v", err)
	}
	op := r.Query().Where("_id", "a").BulkDeleteOne()
	if model, err := r.bulkModel(op, now); err != nil {
		t.Fatal(err)
	} else if _, ok := model.(*mongo.UpdateOneModel); !ok {
		t.Fatal("soft delete compiled to physical delete")
	}
	if _, err := r.bulkModel(r.Query().Where("_id", "a").BulkUpsertOne(update), now); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("scoped upsert: %v", err)
	}
}
