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

func TestV04Integration(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	s, err := db.NewService(db.Config{URI: uri, Database: "odm_v04_" + bson.NewObjectID().Hex(), OperationTimeout: 10 * time.Second})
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
	spec := db.IndexSpec{Name: "unique_tenant", Keys: bson.D{{Key: "tenant", Value: 1}}, Unique: true}
	m, err := db.NewMigrator(s, db.Migration{
		ID: "001_entries", Checksum: "v1",
		Up: func(ctx context.Context, schema *db.Schema) error {
			if err := schema.CreateCollection(ctx, "entries", nil); err != nil {
				return err
			}
			_, err := schema.ReconcileIndexes(ctx, "entries", spec)
			return err
		},
		Down: func(ctx context.Context, schema *db.Schema) error {
			return schema.DropCollection(ctx, "entries")
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := m.Up(ctx); err != nil {
		t.Fatal("idempotent up:", err)
	}
	records, err := m.Status(ctx)
	if err != nil || len(records) != 1 || records[0].State != "applied" {
		t.Fatalf("status: %+v %v", records, err)
	}
	plan, err := schema.ReconcileIndexes(ctx, "entries", spec)
	if err != nil || len(plan.Unchanged) != 1 {
		t.Fatalf("index: %+v %v", plan, err)
	}
	conflict := spec
	conflict.Unique = false
	if _, err := schema.ReconcileIndexes(ctx, "entries", conflict); !errors.Is(err, db.ErrIndexConflict) {
		t.Fatalf("index conflict: %v", err)
	}
	var events []db.WriteOutcome
	r, err := db.Collection[entry](s, "entries", db.WithTimestamps(), db.WithSoftDeletes(),
		db.WithModelObserver(db.ModelObserver{After: func(_ context.Context, intent db.WriteIntent, out db.WriteOutcome) {
			if intent.Kind == db.FindingAndUpdating {
				events = append(events, out)
			}
		}}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.InsertMany(ctx, []entry{{ID: "1", Tenant: "a", Amount: 10}, {ID: "2", Tenant: "b", Amount: 20}}); err != nil {
		t.Fatal(err)
	}
	q := r.Query().Where("_id", "1")
	row, err := q.Select("amount").First(ctx)
	if err != nil || row.Amount != 10 || row.Tenant != "" {
		t.Fatalf("projection: %+v %v", row, err)
	}
	update := bson.D{{Key: "$inc", Value: bson.D{{Key: "amount", Value: -4}}}}
	row, err = q.WhereOp("amount", "$gte", 4).FindAndUpdate(ctx, update, true)
	if err != nil || row.Amount != 6 || len(events) != 1 || events[0].Matched != 1 {
		t.Fatalf("atomic update: %+v %+v %v", row, events, err)
	}
	if _, err := q.WhereOp("amount", "$gte", 10).FindAndUpdate(ctx, update, true); !errors.Is(err, db.ErrNotFound) {
		t.Fatalf("predicate failed: %v", err)
	}
	n := 0
	stop := errors.New("stop")
	if err := r.Query().Stream(ctx, 1, func(e entry) error {
		n++
		return stop
	}); !errors.Is(err, stop) || n != 1 {
		t.Fatalf("stream: %d %v", n, err)
	}
	if err := m.Rollback(ctx, 1); err != nil {
		t.Fatal(err)
	}
	records, err = m.Status(ctx)
	if err != nil || len(records) != 0 {
		t.Fatalf("rollback status: %+v %v", records, err)
	}

	// A failing callback leaves a durable dirty record and persistent lock.
	failure := errors.New("simulated partial migration")
	bad, err := db.NewMigrator(s, db.Migration{
		ID: "002_dirty", Checksum: "v1",
		Up: func(context.Context, *db.Schema) error { return failure },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := bad.Up(ctx); !errors.Is(err, failure) || !errors.Is(err, db.ErrMigrationDirty) {
		t.Fatalf("dirty error: %v", err)
	}
	if err := bad.Up(ctx); !errors.Is(err, db.ErrMigrationLocked) {
		t.Fatalf("second runner not excluded: %v", err)
	}
	lock, err := bad.LockInfo(ctx)
	if err != nil || lock.Owner.IsZero() {
		t.Fatalf("lock: %+v %v", lock, err)
	}
	if err := bad.RecoverLock(ctx, bson.NewObjectID()); !errors.Is(err, db.ErrMigrationLocked) {
		t.Fatalf("wrong owner released lock: %v", err)
	}
	// This test knows the synchronous callback already returned without writes.
	if err := bad.RecoverLock(ctx, lock.Owner); err != nil {
		t.Fatal(err)
	}
	if err := bad.ResolveDirty(ctx, "002_dirty", false); err != nil {
		t.Fatal(err)
	}
	records, err = bad.Status(ctx)
	if err != nil || len(records) != 0 {
		t.Fatalf("recovery: %+v %v", records, err)
	}

	// Simulate a lost confirmation after DDL succeeded. Reconstruct the
	// migrator before reconciliation to avoid relying on in-process state.
	var calls int
	planWithLoss := db.Migration{ID: "003_applied", Checksum: "v1",
		Up: func(ctx context.Context, sc *db.Schema) error {
			calls++
			if e := sc.CreateCollection(ctx, "recovered", nil); e != nil {
				return e
			}
			return failure
		},
		Down: func(ctx context.Context, sc *db.Schema) error { return sc.DropCollection(ctx, "recovered") },
	}
	interrupted, e := db.NewMigrator(s, planWithLoss)
	if e != nil {
		t.Fatal(e)
	}
	if e = interrupted.Up(ctx); !errors.Is(e, db.ErrMigrationDirty) || !errors.Is(e, failure) {
		t.Fatalf("lost acknowledgement: %v", e)
	}
	restarted, e := db.NewMigrator(s, planWithLoss)
	if e != nil {
		t.Fatal(e)
	}
	original, e := restarted.LockInfo(ctx)
	if e != nil {
		t.Fatal(e)
	}
	database, e := s.Database()
	if e != nil {
		t.Fatal(e)
	}
	names, e := database.ListCollectionNames(ctx, bson.M{"name": "recovered"})
	if e != nil || len(names) != 1 || names[0] != "recovered" {
		t.Fatalf("DDL not confirmed: %v", e)
	}
	// Here the interrupted callback has returned and all effects are verified.
	if e = restarted.RecoverLock(ctx, original.Owner); e != nil {
		t.Fatal(e)
	}
	if e = restarted.ResolveDirty(ctx, planWithLoss.ID, true); e != nil {
		t.Fatal(e)
	}
	if e = restarted.Up(ctx); e != nil || calls != 1 {
		t.Fatalf("replayed committed DDL: calls=%d err=%v", calls, e)
	}
	if e = restarted.Rollback(ctx, 1); e != nil {
		t.Fatal(e)
	}
	names, e = database.ListCollectionNames(ctx, bson.M{"name": "recovered"})
	if e != nil || len(names) != 0 {
		t.Fatalf("rollback did not remove the test collection: %v", e)
	}
	// A previous release or operator already owns this populated namespace.
	existing := database.Collection("existing")
	if _, e = existing.InsertOne(ctx, bson.M{"_id": "preserve"}); e != nil {
		t.Fatal(e)
	}
	if e = schema.CreateCollection(ctx, "existing", nil); !errors.Is(e, db.ErrCollectionExists) {
		t.Fatalf("existing collection: %v", e)
	}
	downCalled := false
	collision, e := db.NewMigrator(s, db.Migration{ID: "001_collision", Checksum: "v1",
		Up:   func(ctx context.Context, ddl *db.Schema) error { return ddl.CreateCollection(ctx, "existing", nil) },
		Down: func(context.Context, *db.Schema) error { downCalled = true; return errors.New("unexpected rollback") },
	})
	if e != nil {
		t.Fatal(e)
	}
	if e = collision.Up(ctx); !errors.Is(e, db.ErrMigrationDirty) || !errors.Is(e, db.ErrCollectionExists) {
		t.Fatalf("migration collision: %v", e)
	}
	if e = collision.Rollback(ctx, 1); !errors.Is(e, db.ErrMigrationLocked) || downCalled {
		t.Fatalf("expected a retained migration lock: %v", e)
	}
	// The fixture owns the single completed runner and verified no DDL was applied.
	lockInfo, lockErr := collision.LockInfo(ctx)
	if lockErr != nil {
		t.Fatal(lockErr)
	}
	if e = collision.RecoverLock(ctx, lockInfo.Owner); e != nil {
		t.Fatal(e)
	}
	if e = collision.Rollback(ctx, 1); !errors.Is(e, db.ErrMigrationDirty) || downCalled {
		t.Fatalf("unsafe rollback: %v", e)
	}
	if e = existing.FindOne(ctx, bson.M{"_id": "preserve"}).Err(); e != nil {
		t.Fatal(e)
	}

}
