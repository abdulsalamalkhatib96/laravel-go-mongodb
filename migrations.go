package mongodb

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readconcern"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

const migrationCollection = "_laravel_go_migrations"
const migrationLockCollection = "_laravel_go_migration_lock"

var (
	ErrMigrationLocked = errors.New("mongodb: migration lock held")
	ErrMigrationDirty  = errors.New("mongodb: incomplete migration requires manual reconciliation")
	ErrMigrationDrift  = errors.New("mongodb: migration history differs from registered migrations")
	ErrIrreversible    = errors.New("mongodb: migration has no rollback")
)

// Migration IDs must be immutable and lexically ordered (e.g. timestamp_name).
// Checksum is an application-provided immutable version digest, not inferred
// from Go callbacks. Up/Down may perform non-transactional DDL.
type Migration struct {
	ID       string
	Checksum string
	Up       func(context.Context, *Schema) error
	Down     func(context.Context, *Schema) error
}

type MigrationRecord struct {
	ID        string    `bson:"_id"`
	Checksum  string    `bson:"checksum"`
	State     string    `bson:"state"`
	UpdatedAt time.Time `bson:"updated_at"`
}

type MigrationLock struct {
	ID        string        `bson:"_id"`
	Owner     bson.ObjectID `bson:"owner"`
	CreatedAt time.Time     `bson:"created_at"`
}

type Migrator struct {
	schema     *Schema
	history    *mongo.Collection
	locks      *mongo.Collection
	migrations []Migration
}

func NewMigrator(s *Service, migrations ...Migration) (*Migrator, error) {
	schema, err := NewSchema(s)
	if err != nil {
		return nil, err
	}
	list := append([]Migration(nil), migrations...)
	sort.Slice(list, func(i, j int) bool { return list[i].ID < list[j].ID })
	for i, m := range list {
		if strings.TrimSpace(m.ID) != m.ID || m.ID == "" || strings.ContainsRune(m.ID, 0) ||
			strings.TrimSpace(m.Checksum) == "" || m.Up == nil || (i > 0 && list[i-1].ID == m.ID) {
			return nil, ErrInvalidQuery
		}
	}
	opts := options.Collection().SetWriteConcern(writeconcern.Majority()).
		SetReadConcern(readconcern.Majority()).SetReadPreference(readpref.Primary())
	return &Migrator{
		schema:     schema,
		history:    schema.db.Collection(migrationCollection, opts),
		locks:      schema.db.Collection(migrationLockCollection, opts),
		migrations: list,
	}, nil
}

// LockInfo returns mongo.ErrNoDocuments if no lock exists.
func (m *Migrator) LockInfo(ctx context.Context) (MigrationLock, error) {
	var lock MigrationLock
	err := m.locks.FindOne(ctx, bson.D{{Key: "_id", Value: "migration"}}).Decode(&lock)
	return lock, err
}

func (m *Migrator) acquire(ctx context.Context) (bson.ObjectID, error) {
	owner := bson.NewObjectID()
	_, err := m.locks.InsertOne(ctx, MigrationLock{ID: "migration", Owner: owner, CreatedAt: nowUTC()})
	if mongo.IsDuplicateKeyError(err) {
		return bson.NilObjectID, ErrMigrationLocked
	}
	return owner, err
}

func (m *Migrator) release(ctx context.Context, owner bson.ObjectID) error {
	result, err := m.locks.DeleteOne(ctx, bson.D{{Key: "_id", Value: "migration"}, {Key: "owner", Value: owner}})
	if err != nil {
		return err
	}
	if result.DeletedCount != 1 {
		return ErrMigrationLocked
	}
	return nil
}

// RecoverLock is an operator-only compare-and-delete. It MUST be called only
// after independently confirming the original runner and its database commands
// are no longer executing. There is intentionally no expiry or automatic takeover.
func (m *Migrator) RecoverLock(ctx context.Context, owner bson.ObjectID) error {
	if owner.IsZero() {
		return ErrInvalidQuery
	}
	return m.release(ctx, owner)
}

func (m *Migrator) locked(ctx context.Context, fn func() error) error {
	if mongo.SessionFromContext(ctx) != nil {
		return errors.New("mongodb: migrations must run outside a driver session")
	}
	owner, err := m.acquire(ctx)
	if err != nil {
		return err
	}
	// Fail closed on any error or panic. Unknown DDL outcomes must never
	// permit an automatic competing migration.
	if err := fn(); err != nil {
		return fmt.Errorf("mongodb: migration lock retained (%s): %w", owner.Hex(), err)
	}
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	return m.release(cleanup, owner)
}

func (m *Migrator) Status(ctx context.Context) ([]MigrationRecord, error) {
	cursor, err := m.history.Find(ctx, bson.D{}, options.Find().SetSort(bson.D{{Key: "_id", Value: 1}}))
	if err != nil {
		return nil, err
	}
	defer closeCursor(ctx, cursor)
	records := make([]MigrationRecord, 0)
	err = cursor.All(ctx, &records)
	return records, err
}

func (m *Migrator) verify(records []MigrationRecord, allowDirty bool) error {
	if len(records) > len(m.migrations) {
		return ErrMigrationDrift
	}
	for i, record := range records {
		expected := m.migrations[i]
		if record.ID != expected.ID || record.Checksum != expected.Checksum {
			return ErrMigrationDrift
		}
		if record.State != "applied" {
			if !allowDirty || i != len(records)-1 || (record.State != "applying" && record.State != "rolling_back") {
				return ErrMigrationDirty
			}
		}
	}
	return nil
}

func (m *Migrator) transition(ctx context.Context, record MigrationRecord, state string) error {
	result, err := m.history.UpdateOne(ctx,
		bson.D{{Key: "_id", Value: record.ID}, {Key: "checksum", Value: record.Checksum}, {Key: "state", Value: record.State}},
		bson.D{{Key: "$set", Value: bson.D{{Key: "state", Value: state}, {Key: "updated_at", Value: nowUTC()}}}})
	if err != nil {
		return err
	}
	if result.MatchedCount != 1 {
		return ErrMigrationDrift
	}
	return nil
}

func (m *Migrator) remove(ctx context.Context, record MigrationRecord) error {
	result, err := m.history.DeleteOne(ctx, bson.D{{Key: "_id", Value: record.ID}, {Key: "checksum", Value: record.Checksum}, {Key: "state", Value: record.State}})
	if err != nil {
		return err
	}
	if result.DeletedCount != 1 {
		return ErrMigrationDrift
	}
	return nil
}

// Up applies all pending migrations in deterministic order. The dirty journal
// is durably written before invoking each callback.
func (m *Migrator) Up(ctx context.Context) error {
	return m.locked(ctx, func() error {
		records, err := m.Status(ctx)
		if err != nil {
			return err
		}
		if err := m.verify(records, false); err != nil {
			return err
		}
		for _, migration := range m.migrations[len(records):] {
			record := MigrationRecord{ID: migration.ID, Checksum: migration.Checksum, State: "applying", UpdatedAt: nowUTC()}
			if _, err := m.history.InsertOne(ctx, record); err != nil {
				return err
			}
			if err := migration.Up(ctx, m.schema); err != nil {
				return fmt.Errorf("%w: %s: %w", ErrMigrationDirty, migration.ID, err)
			}
			if err := m.transition(ctx, record, "applied"); err != nil {
				return err
			}
		}
		return nil
	})
}

// Rollback reverses the latest n migrations, newest first. All selected Down
// callbacks are checked before any rollback begins.
func (m *Migrator) Rollback(ctx context.Context, n int) error {
	if n < 1 {
		return ErrInvalidQuery
	}
	return m.locked(ctx, func() error {
		records, err := m.Status(ctx)
		if err != nil {
			return err
		}
		if err := m.verify(records, false); err != nil {
			return err
		}
		if n > len(records) {
			return ErrInvalidQuery
		}
		for i := len(records) - 1; i >= len(records)-n; i-- {
			if m.migrations[i].Down == nil {
				return fmt.Errorf("%w: %s", ErrIrreversible, records[i].ID)
			}
		}
		for i := len(records) - 1; i >= len(records)-n; i-- {
			record := records[i]
			if err := m.transition(ctx, record, "rolling_back"); err != nil {
				return err
			}
			record.State = "rolling_back"
			if err := m.migrations[i].Down(ctx, m.schema); err != nil {
				return fmt.Errorf("%w: %s: %w", ErrMigrationDirty, record.ID, err)
			}
			if err := m.remove(ctx, record); err != nil {
				return err
			}
		}
		return nil
	})
}

// ResolveDirty only changes the journal after an operator has independently
// repaired/verified the real database state and recovered any retained lock.
// applied=true declares the Up effects present; false declares them absent.
func (m *Migrator) ResolveDirty(ctx context.Context, id string, applied bool) error {
	return m.locked(ctx, func() error {
		records, err := m.Status(ctx)
		if err != nil {
			return err
		}
		if err := m.verify(records, true); err != nil {
			return err
		}
		if len(records) == 0 {
			return ErrMigrationDirty
		}
		last := records[len(records)-1]
		if last.ID != id || last.State == "applied" {
			return ErrMigrationDirty
		}
		if applied {
			return m.transition(ctx, last, "applied")
		}
		return m.remove(ctx, last)
	})
}
