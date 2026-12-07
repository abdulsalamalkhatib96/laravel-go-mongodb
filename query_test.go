package mongodb

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestBuilderBranches(t *testing.T) {
	base := Query[bson.M]{}.Where("currency", "AED")
	a := base.WhereOp("balance", "$gt", 100).OrderBy("balance", -1)
	b := base.Where("active", true).OrderBy("_id", 1)
	if len(base.filters) != 1 || len(base.sort) != 0 || len(a.filters) != 2 || len(b.filters) != 2 {
		t.Fatal("builder mutated its parent")
	}
	if reflect.DeepEqual(a.filter(), b.filter()) {
		t.Fatal("branches share filters")
	}
	if a.filter()[0].Key != "$and" {
		t.Fatal("filters not conjoined")
	}
}
func TestInvalidQuery(t *testing.T) {
	q := Query[bson.M]{}.WhereOp("balance", "$where", true)
	if !errors.Is(q.check(), ErrInvalidQuery) {
		t.Fatal("invalid operator accepted")
	}
	if !errors.Is(Query[bson.M]{}.Limit(0).check(), ErrInvalidQuery) {
		t.Fatal("invalid limit accepted")
	}
}
func TestMutationGuards(t *testing.T) {
	q := Query[bson.M]{repo: &Repository[bson.M]{collection: &mongo.Collection{}}}
	if !errors.Is(q.writeCheck(), ErrUnsafeWrite) {
		t.Fatal("unfiltered mutation allowed")
	}
	if !errors.Is(q.Where("x", 1).Limit(1).writeCheck(), ErrInvalidQuery) {
		t.Fatal("write silently ignores limit")
	}
	if err := q.Where("x", 1).writeCheck(); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(checkUpdate(bson.D{{Key: "x", Value: 1}}), ErrInvalidQuery) {
		t.Fatal("replacement accepted as update")
	}
}
func TestConfig(t *testing.T) {
	if err := (Config{URI: "https://example.com", Database: "test", OperationTimeout: time.Second}).validate(); err == nil {
		t.Fatal("bad URI accepted")
	}
	s, err := NewService(Config{URI: "mongodb://localhost:27017", Database: "test", OperationTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Client(); !errors.Is(err, ErrClosed) {
		t.Fatal("closed service reopened")
	}
}
