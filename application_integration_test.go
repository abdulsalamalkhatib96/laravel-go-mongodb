package mongodb_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	db "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

type refBalance struct {
	ID     string          `bson:"_id"`
	Tenant string          `bson:"tenant"`
	Amount bson.Decimal128 `bson:"amount"`
}

type refReceipt struct {
	ID        string `bson:"_id"`
	Tenant    string `bson:"tenant"`
	Reference string `bson:"reference"`
}

func referenceWallets(ctx context.Context) (*db.Repository[refBalance], error) {
	return db.Collection[refBalance](db.From(ctx), "wallets", db.WithSoftDeletes(), db.WithTimestamps(),
		db.WithGlobalScope("tenant", bson.D{{Key: "tenant", Value: "north"}}))
}

// TestReferenceApplication uses only disposable replica-set databases.
// The application fixes the tenant in code. Production callers derive it
// from an authorized principal and enforce it on both reads and inserts.
func TestReferenceApplication(t *testing.T) {
	uri := os.Getenv("MONGODB_REPLICA_TEST_URI")
	if uri == "" {
		t.Skip("requires the CI replica set")
	}
	name := "odm_app_" + bson.NewObjectID().Hex()
	app := laraveltest.New(t, laravel.Options{
		Packages: []laravel.Package{db.New(func(c *db.Config) { c.URI = uri; c.Database = name })},
		Routes: laravel.Routes{API: func(r *routing.Router, _ *config.Config) {
			r.Get("/wallet", func(req *web.Request) *web.Response {
				repo, e := referenceWallets(req.Context())
				if e != nil {
					return web.Text("unavailable").WithStatus(500)
				}
				v, e := repo.Find(req.Context(), "source")
				if errors.Is(e, db.ErrNotFound) {
					return web.Text("absent").WithStatus(404)
				}
				if e != nil {
					return web.Text("unavailable").WithStatus(500)
				}
				return web.Text(v.Amount.String())
			})
		}},
	})
	ctx, cancel := context.WithTimeout(app.Context(), 60*time.Second)
	defer cancel()
	service := db.From(ctx)
	t.Cleanup(func() {
		cleanup, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		d, e := service.Database()
		if e != nil || d.Name() != name {
			t.Error("unexpected database")
		} else if e = d.Drop(cleanup); e != nil {
			t.Error(e)
		}
		if e = service.Close(cleanup); e != nil {
			t.Error(e)
		}
	})
	check := func(e error) {
		t.Helper()
		if e != nil {
			t.Fatal(e)
		}
	}
	migrator, e := db.NewMigrator(service, db.Migration{
		ID: "001_wallets", Checksum: "wallets-v1",
		Up: func(ctx context.Context, s *db.Schema) error {
			for _, collection := range []string{"wallets", "receipts"} {
				if e := s.CreateCollection(ctx, collection, nil); e != nil {
					return e
				}
			}
			_, e := s.ReconcileIndexes(ctx, "receipts", db.IndexSpec{Name: "tenant_reference", Unique: true, Keys: bson.D{{Key: "tenant", Value: 1}, {Key: "reference", Value: 1}}})
			return e
		},
		Down: func(ctx context.Context, s *db.Schema) error {
			if e := s.DropCollection(ctx, "receipts"); e != nil {
				return e
			}
			return s.DropCollection(ctx, "wallets")
		},
	})
	check(e)
	check(migrator.Up(ctx))
	check(migrator.Up(ctx))
	wallets, e := referenceWallets(ctx)
	check(e)
	receipts, e := db.Collection[refReceipt](service, "receipts")
	check(e)
	opening, e := bson.ParseDecimal128("100.00")
	check(e)
	cost, e := bson.ParseDecimal128("12.50")
	check(e)
	change, e := bson.ParseDecimal128("-12.50")
	check(e)
	_, e = wallets.InsertMany(ctx, []refBalance{{"source", "north", opening}, {"other", "south", opening}})
	check(e)
	assertBalance := func(want string) {
		t.Helper()
		if got := app.GetJSON("/api/wallet").AssertOK().Body; got != want {
			t.Fatalf("balance %q, expected %q", got, want)
		}
	}
	assertBalance("100.00")
	if _, e := wallets.Find(ctx, "other"); !errors.Is(e, db.ErrNotFound) {
		t.Fatal("tenant mismatch")
	}
	rejected := errors.New("insufficient funds or unavailable wallet")
	var hooks atomic.Int32
	reserve := func(id, ref string) error {
		return service.Transaction(ctx, func(tx context.Context) error {
			_, e := receipts.Create(tx, refReceipt{ID: bson.NewObjectID().Hex(), Tenant: "north", Reference: ref})
			if e != nil {
				return e
			}
			r, e := wallets.Query().Where("_id", id).WhereOp("amount", "$gte", cost).UpdateOne(tx, bson.D{{Key: "$inc", Value: bson.D{{Key: "amount", Value: change}}}})
			if e != nil {
				return e
			}
			if r.ModifiedCount != 1 {
				return rejected
			}
			return db.AfterCommit(tx, func(context.Context) error { hooks.Add(1); return nil })
		})
	}
	if !errors.Is(reserve("other", "outside"), rejected) {
		t.Fatal("out-of-scope write")
	}
	check(reserve("source", "first"))
	if !mongo.IsDuplicateKeyError(reserve("source", "first")) {
		t.Fatal("duplicate reference accepted")
	}
	type outcome struct {
		ref string
		err error
	}
	results := make(chan outcome, 9)
	want := map[string]bool{"first": true}
	for i := 0; i < 9; i++ {
		go func() { ref := fmt.Sprintf("op-%d", i); results <- outcome{ref, reserve("source", ref)} }()
	}
	accepted, denied := 1, 0
	for range 9 {
		result := <-results
		e = result.err
		switch {
		case e == nil:
			accepted++
			want[result.ref] = true
		case errors.Is(e, rejected):
			denied++
		default:
			t.Error(e)
		}
	}
	n, e := receipts.Query().Count(ctx)
	check(e)
	if accepted != 8 || denied != 2 || n != 8 || hooks.Load() != 8 {
		t.Fatal(accepted, denied, n, hooks.Load())
	}
	assertBalance("0.00")
	all, e := receipts.Query().Get(ctx)
	check(e)
	for _, receipt := range all {
		if receipt.Tenant != "north" || !want[receipt.Reference] {
			t.Fatal("unexpected or duplicate receipt")
		}
		delete(want, receipt.Reference)
	}
	if len(want) != 0 {
		t.Fatal("missing receipt")
	}
	south, e := db.Collection[refBalance](service, "wallets", db.WithGlobalScope("tenant", bson.D{{Key: "tenant", Value: "south"}}))
	check(e)
	untouched, e := south.Find(ctx, "other")
	check(e)
	if untouched.Amount.String() != "100.00" {
		t.Fatal("other tenant changed")
	}
	_, e = wallets.DeleteByID(ctx, "source")
	check(e)
	app.GetJSON("/api/wallet").AssertStatus(404)
	_, e = wallets.Query().OnlyTrashed().Where("_id", "source").RestoreOne(ctx)
	check(e)
	assertBalance("0.00")
	check(migrator.Rollback(ctx, 1))
	check(migrator.Up(ctx))
	app.GetJSON("/api/wallet").AssertStatus(404)
}
