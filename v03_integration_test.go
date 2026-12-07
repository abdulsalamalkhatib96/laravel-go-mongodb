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

type person struct {
	ID     string  `bson:"_id"`
	Orders []order `bson:"-"`
}

type order struct {
	ID     string `bson:"_id"`
	UserID string `bson:"user_id"`
}

type edge struct {
	ID      string `bson:"_id"`
	UserID  string `bson:"user_id"`
	OrderID string `bson:"order_id"`
}

func TestV03Integration(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s, err := db.NewService(db.Config{URI: uri, Database: "odm_v03_" + bson.NewObjectID().Hex(), OperationTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if d, err := s.Database(); err == nil {
			if err := d.Drop(c); err != nil {
				t.Error(err)
			}
		}
		if err := s.Close(c); err != nil {
			t.Error(err)
		}
	})
	people, err := db.Collection[person](s, "people")
	if err != nil {
		t.Fatal(err)
	}
	orders, err := db.Collection[order](s, "orders", db.WithSoftDeletes())
	if err != nil {
		t.Fatal(err)
	}
	pivots, err := db.Collection[edge](s, "edges")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := people.InsertMany(ctx, []person{{ID: "a"}, {ID: "b"}, {ID: "c"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := orders.InsertMany(ctx, []order{{ID: "1", UserID: "a"}, {ID: "2", UserID: "a"}, {ID: "3", UserID: "b"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := orders.DeleteByID(ctx, "3"); err != nil {
		t.Fatal(err)
	}
	pk := func(p person) (string, bool) { return p.ID, p.ID != "" }
	fk := func(o order) (string, bool) { return o.UserID, o.UserID != "" }
	okey := func(o order) (string, bool) { return o.ID, o.ID != "" }
	parents := []person{{ID: "a"}, {ID: "b"}, {ID: "a"}}
	groups, err := db.HasMany(ctx, parents, orders.Query().OrderBy("_id", 1), "user_id", pk, fk, db.RelationOptions{BatchSize: 1})
	if err != nil || len(groups) != 3 || len(groups[0]) != 2 || len(groups[1]) != 0 || len(groups[2]) != 2 || groups[0][0].ID != "1" {
		t.Fatalf("groups: %+v %v", groups, err)
	}
	if _, err := db.HasOne(ctx, parents, orders.Query(), "user_id", pk, fk, db.RelationOptions{}); !errors.Is(err, db.ErrRelationCardinality) {
		t.Fatalf("singular duplicate: %v", err)
	}
	singular, err := db.HasOne(ctx, parents, orders.Query().WithTrashed().Where("_id", "3"), "user_id", pk, fk, db.RelationOptions{})
	if err != nil || singular[0] != nil || singular[1] == nil || singular[1].ID != "3" {
		t.Fatalf("singular: %+v %v", singular, err)
	}
	owners, err := db.BelongsTo(ctx, []order{{ID: "1", UserID: "a"}, {ID: "x", UserID: "missing"}}, people.Query(), "_id", fk, pk, db.RelationOptions{})
	if err != nil || owners[0] == nil || owners[0].ID != "a" || owners[1] != nil {
		t.Fatalf("owners: %+v %v", owners, err)
	}
	if _, err := pivots.InsertMany(ctx, []edge{{ID: "1", UserID: "a", OrderID: "2"}, {ID: "2", UserID: "a", OrderID: "2"}, {ID: "3", UserID: "a", OrderID: "3"}}); err != nil {
		t.Fatal(err)
	}
	many, err := db.BelongsToMany(ctx, parents, pivots.Query().OrderBy("_id", 1), orders.Query(), "user_id", "_id", pk,
		func(e edge) (string, bool) { return e.UserID, e.UserID != "" },
		func(e edge) (string, bool) { return e.OrderID, e.OrderID != "" },
		okey, db.RelationOptions{})
	if err != nil || len(many[0]) != 1 || many[0][0].ID != "2" || len(many[1]) != 0 || len(many[2]) != 1 {
		t.Fatalf("many: %+v %v", many, err)
	}
	loaded, err := db.EagerLoad(ctx, people.Query().OrderBy("_id", 1), func(ctx context.Context, rows []person) error {
		children, err := db.HasMany(ctx, rows, orders.Query(), "user_id", pk, fk, db.RelationOptions{})
		if err != nil {
			return err
		}
		for i := range rows {
			rows[i].Orders = children[i]
		}
		return nil
	})
	if err != nil || len(loaded) != 3 || len(loaded[0].Orders) != 2 || len(loaded[1].Orders) != 0 {
		t.Fatalf("eager: %+v %v", loaded, err)
	}

	var kinds []db.WriteKind
	var outcomes []db.WriteOutcome
	veto := errors.New("veto")
	observed, err := db.Collection[order](s, "observed", db.WithSoftDeletes(), db.WithModelObserver(db.ModelObserver{
		Before: func(_ context.Context, intent db.WriteIntent) error {
			if intent.Kind == db.Creating && len(intent.Documents) > 0 && intent.Documents[0].Lookup("_id").StringValue() == "blocked" {
				return veto
			}
			return nil
		},
		After: func(_ context.Context, intent db.WriteIntent, outcome db.WriteOutcome) {
			kinds = append(kinds, intent.Kind)
			outcomes = append(outcomes, outcome)
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := observed.Create(ctx, order{ID: "blocked"}); !errors.Is(err, veto) || len(kinds) != 0 {
		t.Fatalf("veto: %v %v", kinds, err)
	}
	if _, err := observed.Create(ctx, order{ID: "1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := observed.Create(ctx, order{ID: "1"}); err == nil {
		t.Fatal("expected duplicate error")
	}
	if _, err := observed.DeleteByID(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	if _, err := observed.Query().Where("_id", "1").RestoreOne(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := observed.BulkWrite(ctx, true, observed.BulkInsert(order{ID: "2"})); err != nil {
		t.Fatal(err)
	}
	if len(kinds) != 5 || kinds[0] != db.Creating || outcomes[1].Err == nil || kinds[2] != db.SoftDeleting || kinds[3] != db.Restoring || kinds[4] != db.BulkWriting || outcomes[4].Inserted != 1 {
		t.Fatalf("events: %v %+v", kinds, outcomes)
	}
}
