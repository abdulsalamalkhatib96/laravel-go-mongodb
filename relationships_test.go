package mongodb

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func stringKey(s string) (string, bool) { return s, s != "" }

func TestRelationKeyCollection(t *testing.T) {
	keys, err := collectKeys([]string{"a", "a", "", "b"}, stringKey, 4)
	if err != nil || len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
		t.Fatalf("keys: %v %v", keys, err)
	}
	if _, err := collectKeys([]string{"a", "b"}, stringKey, 1); !errors.Is(err, ErrRelationLimit) {
		t.Fatalf("cap: %v", err)
	}
	if _, err := (RelationOptions{BatchSize: -1}).normalized(); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("invalid options: %v", err)
	}
	r := &Repository[string]{collection: &mongo.Collection{}}
	if _, err := HasMany(context.Background(), []string{}, r.Query().Limit(1), "key", stringKey, stringKey, RelationOptions{}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("limit accepted: %v", err)
	}
	rows, err := HasMany(context.Background(), []string{"", ""}, r.Query(), "key", stringKey, stringKey, RelationOptions{})
	if err != nil || len(rows) != 2 || rows[0] == nil || len(rows[0]) != 0 {
		t.Fatalf("empty relation: %v %v", rows, err)
	}
}

func TestObserverCopiesAndOutcome(t *testing.T) {
	filter, err := bson.Marshal(bson.D{{Key: "x", Value: 1}})
	if err != nil {
		t.Fatal(err)
	}
	i := WriteIntent{Filter: bson.Raw(filter), Documents: []bson.Raw{bson.Raw(filter)}, Operations: []WriteKind{Creating}}
	c := i.clone()
	c.Filter[0] = 0
	c.Documents[0][0] = 0
	c.Operations[0] = Deleting
	if i.Filter[0] == 0 || i.Documents[0][0] == 0 || i.Operations[0] != Creating {
		t.Fatal("observer snapshot aliases original")
	}
	failure := errors.New("partial")
	out := writeOutcome(&mongo.BulkWriteResult{Acknowledged: true, InsertedCount: 2}, failure)
	if !out.Acknowledged || out.Inserted != 2 || !errors.Is(out.Err, failure) {
		t.Fatalf("outcome: %+v", out)
	}
	if err := WithModelObserver(ModelObserver{})(&collectionPolicy{}); !errors.Is(err, ErrInvalidQuery) {
		t.Fatalf("empty observer accepted: %v", err)
	}
}
