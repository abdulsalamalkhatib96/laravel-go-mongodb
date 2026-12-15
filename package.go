// Package mongodb integrates a typed MongoDB document repository with Laravel Go.
package mongodb

import (
	"context"
	"errors"
	"time"

	laravel "go.laravel.com"
)

// Package registers one application-scoped service, not a global client.
type Package struct {
	configure  []func(*Config)
	migrations map[string][]Migration
}

// WithMigrations returns a copy of the package with migrations for the named
// connection. "" and "default" refer to the default connection.
func (p *Package) WithMigrations(connection string, migrations ...Migration) *Package {
	if connection == "" {
		connection = "default"
	}
	copy := &Package{configure: append([]func(*Config){}, p.configure...), migrations: make(map[string][]Migration)}
	for name, list := range p.migrations {
		copy.migrations[name] = append([]Migration(nil), list...)
	}
	copy.migrations[connection] = append([]Migration(nil), migrations...)
	return copy
}

var _ laravel.Package = (*Package)(nil)

func New(configure ...func(*Config)) *Package {
	return &Package{configure: append([]func(*Config){}, configure...)}
}

func (p *Package) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := Config{
		URI:              env.String("MONGODB_URI", "mongodb://localhost:27017"),
		Database:         env.String("MONGODB_DATABASE", ""),
		OperationTimeout: 10 * time.Second,
	}
	for _, change := range p.configure {
		if change == nil {
			return errors.New("mongodb: nil configuration callback")
		}
		change(&cfg)
	}
	service, err := NewService(cfg)
	if err != nil {
		return err
	}
	app.Services(service)
	app.Commands(
		&migrationCommand{operation: "migrate", root: service, migrations: p.migrations},
		&migrationCommand{operation: "status", root: service, migrations: p.migrations},
		&migrationCommand{operation: "rollback", root: service, migrations: p.migrations},
	)
	return nil
}

// From resolves the service from a Laravel request or job context.
// As with Laravel's ServicesOf, missing package registration is a programming error.
func From(ctx context.Context) *Service { return laravel.ServicesOf[*Service](ctx) }
