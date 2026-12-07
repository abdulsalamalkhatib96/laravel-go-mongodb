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

func TestManagedTransaction(t *testing.T) {
	uri := os.Getenv("MONGODB_REPLICA_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_REPLICA_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s, err := db.NewService(db.Config{URI: uri, Database: "odm_tx_" + bson.NewObjectID().Hex(), OperationTimeout: 10 * time.Second})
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
	commits := 0
	r, err := db.Collection[entry](s, "entries", db.WithModelObserver(db.ModelObserver{
		AfterCommit: func(ctx context.Context, _ db.WriteIntent, _ db.WriteOutcome) error {
			commits++
			return nil
		},
	}))
	if err != nil {
		t.Fatal(err)
	}
	abort := errors.New("abort")
	err = s.Transaction(ctx, func(tx context.Context) error {
		if _, err := r.Create(tx, entry{ID: "abort"}); err != nil {
			return err
		}
		return abort
	})
	if !errors.Is(err, abort) || commits != 0 {
		t.Fatalf("abort: %v, callbacks=%d", err, commits)
	}
	if _, err := r.Find(ctx, "abort"); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("aborted write visible: %v", err)
	}
	failure := errors.New("callback failed")
	err = s.Transaction(ctx, func(tx context.Context) error {
		if err := s.Transaction(tx, func(context.Context) error { return nil }); !errors.Is(err, db.ErrNestedTransaction) {
			return errors.New("nested transaction not rejected")
		}
		if _, err := r.Create(tx, entry{ID: "commit"}); err != nil {
			return err
		}
		if commits != 0 {
			return errors.New("observer executed before commit")
		}
		return db.AfterCommit(tx, func(context.Context) error { return failure })
	})
	var post *db.PostCommitError
	if !errors.As(err, &post) || !errors.Is(err, failure) || commits != 1 {
		t.Fatalf("post commit: %v, callbacks=%d", err, commits)
	}
	if _, err := r.Find(ctx, "commit"); err != nil {
		t.Fatal("committed data not visible:", err)
	}
}
