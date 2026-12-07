package mongodb

import (
	"context"
	"errors"
	"testing"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

func TestTrustedQueryFieldValidation(t *testing.T) {
	r := &Repository[bson.D]{collection: &mongo.Collection{}}
	for _, field := range []string{"", "$where", "nested.$bad", "a..b", ".a", "a."} {
		if !errors.Is(r.Query().Where(field, 1).check(), ErrInvalidQuery) {
			t.Errorf("invalid field accepted: %q", field)
		}
	}
	q := r.Query().Where("tenant", "a").WhereAny(
		bson.D{{Key: "state", Value: "open"}},
		bson.D{{Key: "state", Value: "pending"}},
	)
	if err := q.check(); err != nil || q.filter()[0].Key != "$and" {
		t.Fatalf("OR must preserve AND filters: %v", err)
	}
	if !errors.Is(r.Query().WhereAny(bson.D{}).check(), ErrInvalidQuery) {
		t.Fatal("empty OR branch accepted")
	}
}

func TestMorphUnknownDiscriminator(t *testing.T) {
	_, err := MorphTo(context.Background(), []string{"a"},
		func(id string) (MorphReference[string], bool) {
			return MorphReference[string]{Type: "unregistered", ID: id}, true
		}, map[string]MorphTarget[bson.D, string]{"known": {}}, RelationOptions{})
	if !errors.Is(err, ErrRelationKey) {
		t.Fatalf("unknown discriminator: %v", err)
	}
}

func BenchmarkQueryBuild(b *testing.B) {
	r := &Repository[bson.D]{collection: &mongo.Collection{}}
	base := r.Query().Where("tenant", "a")
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		q := base.Where("currency", "AED").WhereOp("balance", "$gte", 1).OrderBy("_id", 1)
		if len(q.filter()) != 1 {
			b.Fatal("unexpected filter")
		}
	}
}
