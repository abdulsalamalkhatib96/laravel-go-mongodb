package mongodb_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	db "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type entry struct {
	ID        string     `bson:"_id"`
	Tenant    string     `bson:"tenant"`
	Amount    int        `bson:"amount"`
	CreatedAt time.Time  `bson:"created_at"`
	UpdatedAt time.Time  `bson:"updated_at"`
	DeletedAt *time.Time `bson:"deleted_at"`
}

func TestV02Integration(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	suffix := bson.NewObjectID().Hex()
	s, err := db.NewService(db.Config{URI: uri, Database: "odm_main_" + suffix, OperationTimeout: 5 * time.Second,
		Connections: map[string]db.ConnectionConfig{"other": {URI: uri, Database: "odm_other_" + suffix}}})
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.Connection("other")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		for _, service := range []*db.Service{s, other} {
			if d, err := service.Database(); err == nil {
				if err := d.Drop(c); err != nil {
					t.Error(err)
				}
			}
		}
		if err := s.Close(c); err != nil {
			t.Error(err)
		}
	})
	r, err := db.Collection[entry](s, "entries", db.WithTimestamps(), db.WithSoftDeletes(),
		db.WithGlobalScope("tenant", bson.D{{Key: "tenant", Value: "a"}}))
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.Collection[entry](other, "entries", db.WithTimestamps())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.InsertMany(ctx, []entry{{ID: "1", Tenant: "a", Amount: 5}, {ID: "2", Tenant: "b"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.Create(ctx, entry{ID: "1", Tenant: "c"}); err != nil {
		t.Fatal(err)
	}
	count := func(q db.Query[entry], want int64) {
		t.Helper()
		n, err := q.Count(ctx)
		if err != nil || n != want {
			t.Fatalf("count got %d, want %d: %v", n, want, err)
		}
	}
	count(r.Query(), 1)
	count(r.Query().WithoutGlobalScope("tenant"), 2)
	count(second.Query(), 1)
	if _, err := r.Find(ctx, "2"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("scope leak: %v", err)
	}
	before, err := r.Find(ctx, "1")
	if err != nil || before.CreatedAt.IsZero() || !before.UpdatedAt.Equal(before.CreatedAt) {
		t.Fatalf("insert timestamps: %+v %v", before, err)
	}
	time.Sleep(3 * time.Millisecond)
	if _, err := r.UpdateByID(ctx, "1", bson.D{{Key: "$inc", Value: bson.D{{Key: "amount", Value: 1}}}}); err != nil {
		t.Fatal(err)
	}
	after, err := r.Find(ctx, "1")
	if err != nil || after.Amount != 6 || !after.CreatedAt.Equal(before.CreatedAt) || !after.UpdatedAt.After(before.UpdatedAt) {
		t.Fatalf("update: %+v %v", after, err)
	}
	if result, err := r.DeleteByID(ctx, "1"); err != nil || result.DeletedCount != 1 {
		t.Fatalf("soft delete: %v %v", result, err)
	}
	count(r.Query(), 0)
	count(r.Query().OnlyTrashed(), 1)
	count(r.Query().WithTrashed(), 1)
	trashed, err := r.Query().OnlyTrashed().Where("_id", "1").First(ctx)
	if err != nil || trashed.DeletedAt == nil {
		t.Fatalf("trash: %+v %v", trashed, err)
	}
	if _, err := r.Query().Where("_id", "1").RestoreOne(ctx); err != nil {
		t.Fatal(err)
	}
	count(r.Query(), 1)
	result, err := r.BulkWrite(ctx, true,
		r.BulkInsert(entry{ID: "3", Tenant: "a", Amount: 1}),
		r.Query().Where("_id", "3").BulkUpdateOne(bson.D{{Key: "$inc", Value: bson.D{{Key: "amount", Value: 2}}}}),
		r.Query().Where("_id", "1").BulkDeleteOne())
	if err != nil || result.InsertedCount != 1 || result.ModifiedCount != 2 || result.DeletedCount != 0 {
		t.Fatalf("bulk: %+v %v", result, err)
	}
	count(r.Query(), 1)
	count(r.Query().OnlyTrashed(), 1)
	_, err = r.BulkWrite(ctx, true, r.BulkInsert(entry{ID: "invalid", Tenant: "a"}), r.Query().BulkDeleteMany())
	if !errors.Is(err, db.ErrUnsafeWrite) {
		t.Fatalf("batch validation: %v", err)
	}
	if _, err := r.Find(ctx, "invalid"); !errors.Is(err, db.ErrNotFound) {
		t.Fatal("invalid batch partially submitted")
	}
	if _, err := r.Query().OnlyTrashed().Where("_id", "1").ForceDeleteOne(ctx); err != nil {
		t.Fatal(err)
	}
	count(r.Query().WithTrashed(), 1)
	upsert, err := second.BulkWrite(ctx, true, second.Query().Where("_id", "new").BulkUpsertOne(bson.D{{Key: "$set", Value: bson.D{{Key: "tenant", Value: "c"}}}}))
	if err != nil || upsert.UpsertedCount != 1 {
		t.Fatalf("upsert: %+v %v", upsert, err)
	}
	created, err := second.Find(ctx, "new")
	if err != nil || created.CreatedAt.IsZero() || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("upsert timestamps: %+v %v", created, err)
	}
}
