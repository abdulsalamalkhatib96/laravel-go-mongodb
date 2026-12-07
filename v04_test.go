package mongodb

import (
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestProjectionGuards(t *testing.T) {
	r := &Repository[bson.D]{collection: &mongo.Collection{}}
	base := r.Query()
	q := base.Project(bson.D{{Key: "name", Value: 1}, {Key: "_id", Value: 0}})
	if err := q.check(); err != nil || len(base.projection) != 0 || len(q.projection) != 2 {
		t.Fatalf("projection: %v", err)
	}
	if !errors.Is(base.Project(bson.D{{Key: "a", Value: 1}, {Key: "b", Value: 0}}).check(), ErrInvalidQuery) {
		t.Fatal("mixed projection accepted")
	}
	if !errors.Is(base.Select("a", "a.b").check(), ErrInvalidQuery) {
		t.Fatal("path collision accepted")
	}
	if !errors.Is(q.Where("name", "a").writeCheck(), ErrInvalidQuery) {
		t.Fatal("normal write ignores projection")
	}
}

func TestIndexComparison(t *testing.T) {
	spec := IndexSpec{Name: "unique_key", Keys: bson.D{{Key: "a", Value: 1}, {Key: "b", Value: -1}}, Unique: true}
	doc, err := spec.document()
	if err != nil {
		t.Fatal(err)
	}
	existing := append(bson.D{{Key: "v", Value: int32(2)}}, doc...)
	if !indexEquivalent(existing, doc) {
		t.Fatal("index version affected comparison")
	}
	changed := spec
	changed.Unique = false
	other, _ := changed.document()
	if indexEquivalent(existing, other) {
		t.Fatal("unique conflict ignored")
	}
	changed = spec
	changed.Keys = bson.D{{Key: "b", Value: -1}, {Key: "a", Value: 1}}
	other, _ = changed.document()
	if indexEquivalent(existing, other) {
		t.Fatal("compound key order ignored")
	}
	if _, err := (IndexSpec{Name: "_id_", Keys: spec.Keys}).document(); !errors.Is(err, ErrInvalidQuery) {
		t.Fatal("reserved index accepted")
	}
}

func TestMigrationHistoryValidation(t *testing.T) {
	m := &Migrator{migrations: []Migration{{ID: "a", Checksum: "1"}, {ID: "b", Checksum: "2"}}}
	records := []MigrationRecord{{ID: "a", Checksum: "1", State: "applied"}, {ID: "b", Checksum: "2", State: "applying"}}
	if !errors.Is(m.verify(records, false), ErrMigrationDirty) || m.verify(records, true) != nil {
		t.Fatal("dirty validation failed")
	}
	records[1].Checksum = "changed"
	if !errors.Is(m.verify(records, true), ErrMigrationDrift) {
		t.Fatal("checksum drift ignored")
	}
}
