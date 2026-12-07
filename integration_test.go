package mongodb_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	db "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

type wallet struct {
	ID       bson.ObjectID   `bson:"_id"`
	Currency string          `bson:"currency"`
	Balance  bson.Decimal128 `bson:"balance"`
}

func TestMongoIntegration(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s, err := db.NewService(db.Config{URI: uri, Database: "laravel_go_mongodb_test_" + bson.NewObjectID().Hex(), OperationTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if d, e := s.Database(); e == nil {
			if e = d.Drop(c); e != nil {
				t.Error(e)
			}
		}
		if e := s.Close(c); e != nil {
			t.Error(e)
		}
	})
	if err = s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	r, err := db.Collection[wallet](s, "wallets")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = r.CreateIndexes(ctx, mongo.IndexModel{Keys: bson.D{{Key: "currency", Value: 1}}, Options: options.Index().SetUnique(true)}); err != nil {
		t.Fatal(err)
	}
	amount, err := bson.ParseDecimal128("123.4567890123456789")
	if err != nil {
		t.Fatal(err)
	}
	w := wallet{ID: bson.NewObjectID(), Currency: "AED", Balance: amount}
	if _, err = r.Create(ctx, w); err != nil {
		t.Fatal(err)
	}
	got, err := r.Find(ctx, w.ID)
	if err != nil || got.Balance != amount {
		t.Fatalf("decimal round-trip: %v %v", got, err)
	}
	if _, err = r.Query().DeleteMany(ctx); !errors.Is(err, db.ErrUnsafeWrite) {
		t.Fatalf("unsafe delete: %v", err)
	}
	if _, err = r.UpdateByID(ctx, w.ID, bson.D{{Key: "$set", Value: bson.D{{Key: "currency", Value: "USD"}}}}); err != nil {
		t.Fatal(err)
	}
	n, err := r.Query().Where("currency", "USD").Count(ctx)
	if err != nil || n != 1 {
		t.Fatalf("count: %d %v", n, err)
	}
	if _, err = r.Create(ctx, wallet{ID: bson.NewObjectID(), Currency: "EUR", Balance: amount}); err != nil {
		t.Fatal(err)
	}
	page, err := r.Query().PaginateObjectID(ctx, "", 1, func(w wallet) bson.ObjectID { return w.ID })
	if err != nil || len(page.Items) != 1 || page.NextCursor == "" {
		t.Fatalf("page: %+v %v", page, err)
	}
	next, err := r.Query().PaginateObjectID(ctx, page.NextCursor, 1, func(w wallet) bson.ObjectID { return w.ID })
	if err != nil || len(next.Items) != 1 || next.Items[0].ID == page.Items[0].ID {
		t.Fatalf("next: %+v %v", next, err)
	}
	if _, err = r.DeleteByID(ctx, w.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = r.Find(ctx, w.ID); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("not found: %v", err)
	}
}
