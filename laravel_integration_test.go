package mongodb_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	db "github.com/abdulsalamalkhatib96/laravel-go-mongodb"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/laraveltest"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestLaravelCommandsAndLifecycle(t *testing.T) {
	uri := os.Getenv("MONGODB_TEST_URI")
	if uri == "" {
		t.Skip("MONGODB_TEST_URI not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pkg := db.New().WithMigrations("default", db.Migration{
		ID: "001_entries", Checksum: "v1",
		Up: func(ctx context.Context, s *db.Schema) error {
			return s.CreateCollection(ctx, "entries", nil)
		},
		Down: func(ctx context.Context, s *db.Schema) error {
			return s.DropCollection(ctx, "entries")
		},
	})
	app, err := laravel.New(laravel.Options{
		Config: laraveltest.Config(),
		Env: config.NewEnv(map[string]string{
			"MONGODB_URI":      uri,
			"MONGODB_DATABASE": "odm_laravel_" + bson.NewObjectID().Hex(),
		}),
		Packages: []laravel.Package{pkg},
	})
	if err != nil {
		t.Fatal(err)
	}
	service := db.From(app.Context(ctx))
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if d, err := service.Database(); err == nil {
			if err := d.Drop(c); err != nil {
				t.Error(err)
			}
		}
		if err := db.CloseApplication(c, app); err != nil {
			t.Error(err)
		}
		if _, err := service.Client(); !errors.Is(err, db.ErrClosed) {
			t.Errorf("service still open: %v", err)
		}
	}()
	var stdout, stderr bytes.Buffer
	out := console.New(nil, &stdout, &stderr)
	if err := app.Call(ctx, out, "mongodb:migrate"); err != nil {
		t.Fatal(err)
	}
	if err := app.Call(ctx, out, "mongodb:status"); err != nil || !strings.Contains(stdout.String(), "001_entries") {
		t.Fatalf("status: %v %s", err, stdout.String())
	}
	if err := app.Call(ctx, out, "mongodb:rollback", "--steps=1"); err == nil {
		t.Fatal("unconfirmed rollback permitted")
	}
	if err := app.Call(ctx, out, "mongodb:rollback", "--steps=1", "--confirm"); err != nil {
		t.Fatal(err)
	}
	if err := app.Call(ctx, out, "mongodb:rollback", "--steps=1"); err == nil || !strings.Contains(err.Error(), "--confirm") {
		t.Fatalf("confirmation leaked across calls: %v", err)
	}
}
