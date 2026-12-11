package mongodb

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

func TestStreamingQueryContracts(t *testing.T) {
	repo, _, finds := relationFixture(t, 121)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	q := repo.Query().OrderBy("_id", 1).Skip(3).Limit(21)
	want, err := q.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	finds.Store(0)
	got := make([]benchmarkChild, 0, 21)
	if err := q.ForEach(ctx, 4, func(_ context.Context, row benchmarkChild) error {
		got = append(got, row)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || finds.Load() != 1 {
		t.Fatalf("rows=%d want=%d finds=%d", len(got), len(want), finds.Load())
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("row %d mismatch", i)
		}
	}
	failure := errors.New("visitor stopped")
	seen := 0
	if err := q.ForEach(ctx, 5, func(context.Context, benchmarkChild) error {
		seen++
		return failure
	}); !errors.Is(err, failure) || seen != 1 {
		t.Fatalf("visitor failure not propagated: %d %v", seen, err)
	}
	stopped, stop := context.WithCancel(ctx)
	seen = 0
	if err := q.ForEach(stopped, 4, func(context.Context, benchmarkChild) error {
		seen++
		stop()
		return nil
	}); !errors.Is(err, context.Canceled) || seen != 1 {
		t.Fatalf("cancellation: %d %v", seen, err)
	}
	if err := q.ForEach(ctx, 0, func(context.Context, benchmarkChild) error { return nil }); !errors.Is(err, ErrInvalidQuery) {
		t.Fatal("invalid batch accepted")
	}
	if err := q.ForEach(ctx, 5, nil); !errors.Is(err, ErrInvalidQuery) {
		t.Fatal("nil visitor accepted")
	}
}

func TestConcurrentBoundedScans(t *testing.T) {
	repo, _, _ := relationFixture(t, 150)
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	q := repo.Query().OrderBy("_id", 1).Limit(100)
	var wg sync.WaitGroup
	for w := 0; w < 16; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 5; i++ {
				count := 0
				err := q.ForEach(ctx, 25, func(context.Context, benchmarkChild) error {
					count++
					return nil
				})
				if err != nil || count != 100 {
					t.Errorf("scan: count=%d err=%v", count, err)
					return
				}
			}
		}()
	}
	wg.Wait()
}

// The same indexed query and result size are used in every subtest.
// The raw driver and streaming wrapper both decode a typed row per step.
func BenchmarkBoundedRead(b *testing.B) {
	repo, _, _ := relationFixture(b, 500)
	ctx := context.Background()
	q := repo.Query().OrderBy("_id", 1).Limit(1000)
	b.Run("materialize", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			rows, err := q.Get(ctx)
			if err != nil || len(rows) != 1000 {
				b.Fatalf("rows=%d err=%v", len(rows), err)
			}
		}
	})
	b.Run("stream", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			count := 0
			err := q.ForEach(ctx, 100, func(context.Context, benchmarkChild) error {
				count++
				return nil
			})
			if err != nil || count != 1000 {
				b.Fatalf("rows=%d err=%v", count, err)
			}
		}
	})
	b.Run("raw_driver", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			cursor, err := repo.collection.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}).SetLimit(1000).SetBatchSize(100))
			if err != nil {
				b.Fatal(err)
			}
			count := 0
			for cursor.Next(ctx) {
				var value benchmarkChild
				if err := cursor.Decode(&value); err != nil {
					closeCursor(ctx, cursor)
					b.Fatal(err)
				}
				count++
			}
			err = cursor.Err()
			closeCursor(ctx, cursor)
			if err != nil || count != 1000 {
				b.Fatalf("rows=%d err=%v", count, err)
			}
		}
	})
}
