package mongodb

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestCanceledRelationshipAndPage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	repo := &Repository[string]{collection: &mongo.Collection{}}
	_, err := HasMany(ctx, []string{}, repo.Query(), "key", stringKey, stringKey, RelationOptions{})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled empty relationship: %v", err)
	}
	if _, err := EagerLoadObjectIDPage(ctx, repo.Query(), "", 10, func(string) bson.ObjectID { return bson.NewObjectID() }); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled page: %v", err)
	}
}

func TestDuplicateParentsDoNotIncreaseFindCount(t *testing.T) {
	repo, parents, finds := relationFixture(t, 51)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	parents = append(parents, parents...)
	finds.Store(0)
	rows, err := HasMany(ctx, parents, repo.Query(), "parent", benchmarkParentKey, benchmarkChildKey, RelationOptions{BatchSize: 50})
	if err != nil || len(rows) != 102 || finds.Load() != 2 {
		t.Fatalf("groups=%d finds=%d err=%v", len(rows), finds.Load(), err)
	}
	for _, group := range rows {
		if len(group) != 2 {
			t.Fatal("wrong duplicate-parent cardinality")
		}
	}
}

func TestEagerLoadedObjectIDPages(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := NewService(Config{URI: uri, Database: "odm_page_" + bson.NewObjectID().Hex(), OperationTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 10*time.Second)
		defer stop()
		if db, err := s.Database(); err == nil {
			if err := db.Drop(cleanup); err != nil {
				t.Error(err)
			}
		}
		if err := s.Close(cleanup); err != nil {
			t.Error(err)
		}
	})
	type row struct {
		ID     bson.ObjectID `bson:"_id"`
		Loaded bool          `bson:"-"`
	}
	repo, err := Collection[row](s, "parents")
	if err != nil {
		t.Fatal(err)
	}
	docs := []row{{ID: bson.NewObjectID()}, {ID: bson.NewObjectID()}, {ID: bson.NewObjectID()}}
	if _, err := repo.InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	seen := 0
	loader := func(_ context.Context, rows []row) error {
		seen += len(rows)
		for i := range rows {
			rows[i].Loaded = true
		}
		return nil
	}
	id := func(r row) bson.ObjectID { return r.ID }
	first, err := EagerLoadObjectIDPage(ctx, repo.Query(), "", 2, id, loader)
	if err != nil || len(first.Items) != 2 || first.NextCursor == "" || seen != 2 || !first.Items[0].Loaded || !first.Items[1].Loaded {
		t.Fatalf("first page: %+v seen=%d err=%v", first, seen, err)
	}
	second, err := EagerLoadObjectIDPage(ctx, repo.Query(), first.NextCursor, 2, id, loader)
	if err != nil || len(second.Items) != 1 || second.NextCursor != "" || seen != 3 || !second.Items[0].Loaded || second.Items[0].ID == first.Items[0].ID || second.Items[0].ID == first.Items[1].ID {
		t.Fatalf("second page: %+v seen=%d err=%v", second, seen, err)
	}
	failure := errors.New("relation failed")
	page, err := EagerLoadObjectIDPage(ctx, repo.Query(), "", 2, id, func(context.Context, []row) error { return failure })
	if !errors.Is(err, failure) || len(page.Items) != 0 || page.NextCursor != "" {
		t.Fatalf("partial page leaked: %+v %v", page, err)
	}
}
