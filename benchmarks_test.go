package mongodb

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/event"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type benchmarkChild struct {
	ID     string `bson:"_id"`
	Parent string `bson:"parent"`
}

func relationFixture(t testing.TB, n int) (*Repository[benchmarkChild], []string, *atomic.Int64) {
	t.Helper()
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	var finds atomic.Int64
	client, err := mongo.Connect(options.Client().ApplyURI(uri).SetTimeout(10 * time.Second).SetMonitor(&event.CommandMonitor{
		Started: func(_ context.Context, e *event.CommandStartedEvent) {
			if e.CommandName == "find" {
				finds.Add(1)
			}
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	db := client.Database("odm_bench_" + bson.NewObjectID().Hex())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if err := db.Drop(ctx); err != nil {
			t.Error(err)
		}
		if err := client.Disconnect(ctx); err != nil {
			t.Error(err)
		}
	})
	repo := &Repository[benchmarkChild]{collection: db.Collection("children")}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	parents := make([]string, n)
	docs := make([]benchmarkChild, 0, 2*n)
	for i := range parents {
		parents[i] = fmt.Sprintf("p%d", i)
		for j := 0; j < 2; j++ {
			docs = append(docs, benchmarkChild{ID: fmt.Sprintf("%s_%d", parents[i], j), Parent: parents[i]})
		}
	}
	if _, err := repo.InsertMany(ctx, docs); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.CreateIndexes(ctx, mongo.IndexModel{Keys: bson.D{{Key: "parent", Value: 1}}}); err != nil {
		t.Fatal(err)
	}
	return repo, parents, &finds
}

func benchmarkParentKey(id string) (string, bool)        { return id, true }
func benchmarkChildKey(c benchmarkChild) (string, bool) { return c.Parent, true }

func TestBatchedRelationCommandCount(t *testing.T) {
	repo, parents, finds := relationFixture(t, 121)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	finds.Store(0)
	rows, err := HasMany(ctx, parents, repo.Query(), "parent", benchmarkParentKey, benchmarkChildKey, RelationOptions{BatchSize: 50})
	if err != nil || len(rows) != 121 || finds.Load() != 3 {
		t.Fatalf("batched reads: groups=%d finds=%d error=%v", len(rows), finds.Load(), err)
	}
	for _, group := range rows {
		if len(group) != 2 {
			t.Fatal("wrong child cardinality")
		}
	}
}

func BenchmarkBatchedRelations(b *testing.B) {
	for _, size := range []int{100, 1000} {
		b.Run(fmt.Sprintf("%d", size), func(b *testing.B) {
			repo, parents, _ := relationFixture(b, size)
			b.Run("batch", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					rows, err := HasMany(context.Background(), parents, repo.Query(), "parent", benchmarkParentKey, benchmarkChildKey, RelationOptions{})
					if err != nil || len(rows) != size {
						b.Fatalf("batch: %v", err)
					}
				}
			})
			b.Run("per_parent", func(b *testing.B) {
				b.ReportAllocs()
				for i := 0; i < b.N; i++ {
					for _, parent := range parents {
						rows, err := repo.Query().Where("parent", parent).Get(context.Background())
						if err != nil || len(rows) != 2 {
							b.Fatalf("per parent: %v", err)
						}
					}
				}
			})
		})
	}
}
