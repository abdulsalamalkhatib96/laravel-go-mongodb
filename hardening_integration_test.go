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
)

func TestManagedTransactionRetry(t *testing.T) {
	uri := os.Getenv("MONGODB_REPLICA_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_REPLICA_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	s, err := db.NewService(db.Config{URI: uri, Database: "odm_retry_" + bson.NewObjectID().Hex(), OperationTimeout: 5 * time.Second})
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
	schema, err := db.NewSchema(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.CreateCollection(ctx, "entries", nil); err != nil {
		t.Fatal(err)
	}
	r, err := db.Collection[entry](s, "entries")
	if err != nil {
		t.Fatal(err)
	}
	client, err := s.Client()
	if err != nil {
		t.Fatal(err)
	}
	other, err := client.StartSession()
	if err != nil {
		t.Fatal(err)
	}
	defer other.EndSession(context.Background())
	abortedHooks := 0
	hook := func(context.Context) error { abortedHooks++; return nil }
	err = s.Transaction(ctx, func(tx context.Context) error {
		swapped := mongo.NewSessionContext(tx, other)
		if _, e := r.Find(swapped, "none"); !errors.Is(e, db.ErrTransactionContext) {
			return errors.New("accepted replacement session for read")
		}
		if _, e := r.Create(swapped, entry{ID: "swapped"}); !errors.Is(e, db.ErrTransactionContext) {
			return errors.New("accepted replacement session for write")
		}
		if e := db.AfterCommit(swapped, hook); !errors.Is(e, db.ErrTransactionContext) {
			return errors.New("accepted replacement session for hook")
		}
		if _, e := r.Create(tx, entry{ID: "explicit-abort"}); e != nil {
			return e
		}
		if e := db.AfterCommit(tx, hook); e != nil {
			return e
		}
		if e := mongo.SessionFromContext(tx).AbortTransaction(tx); e != nil {
			return e
		}
		if _, e := r.Create(tx, entry{ID: "late"}); !errors.Is(e, db.ErrTransactionContext) {
			return errors.New("accepted write after abort")
		}
		if e := db.AfterCommit(tx, hook); !errors.Is(e, db.ErrTransactionContext) {
			return errors.New("accepted hook after abort")
		}
		return nil
	})
	if !errors.Is(err, db.ErrTransactionContext) || abortedHooks != 0 {
		t.Fatalf("explicit abort: %v, hooks=%d", err, abortedHooks)
	}
	if n, e := r.Query().Count(ctx); e != nil || n != 0 {
		t.Fatalf("uncommitted writes visible: %d %v", n, e)
	}
	attempts, hooks := 0, 0
	var expired context.Context
	err = s.Transaction(ctx, func(tx context.Context) error {
		attempts++
		expired = tx
		if _, err := r.Create(tx, entry{ID: "same"}); err != nil {
			return err
		}
		if err := db.AfterCommit(tx, func(context.Context) error { hooks++; return nil }); err != nil {
			return err
		}
		if attempts == 1 {
			return mongo.CommandError{Code: 112, Message: "synthetic transient conflict", Labels: []string{"TransientTransactionError"}}
		}
		return nil
	})
	if err != nil || attempts != 2 || hooks != 1 {
		t.Fatalf("retry: %v attempts=%d hooks=%d", err, attempts, hooks)
	}
	if _, err := r.Find(expired, "same"); !errors.Is(err, db.ErrTransactionContext) {
		t.Fatalf("expired transaction context accepted: %v", err)
	}
	cancelled, stop := context.WithCancel(ctx)
	stop()
	if err := s.Transaction(cancelled, func(tx context.Context) error {
		_, err := r.Create(tx, entry{ID: "cancelled"})
		return err
	}); err == nil {
		t.Fatal("cancelled transaction succeeded")
	}
	if _, err := r.Find(ctx, "cancelled"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("cancelled write visible: %v", err)
	}
}

type morphRow struct {
	ID    string `bson:"_id"`
	Type  string `bson:"type"`
	Owner string `bson:"owner"`
}

func TestMorphRelations(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	s, err := db.NewService(db.Config{URI: uri, Database: "odm_morph_" + bson.NewObjectID().Hex(), OperationTimeout: 5 * time.Second})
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
	r, err := db.Collection[morphRow](s, "references")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.InsertMany(ctx, []morphRow{{ID: "1", Type: "user", Owner: "a"}, {ID: "2", Type: "team", Owner: "a"}}); err != nil {
		t.Fatal(err)
	}
	rows, err := db.MorphMany(ctx, []string{"a"}, r.Query(), "type", "user", "owner",
		func(id string) (string, bool) { return id, true },
		func(r morphRow) (string, bool) { return r.Owner, true }, db.RelationOptions{})
	if err != nil || len(rows) != 1 || len(rows[0]) != 1 || rows[0][0].ID != "1" {
		t.Fatalf("morph discriminator: %v %v", rows, err)
	}
}
