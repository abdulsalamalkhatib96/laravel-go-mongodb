// Package mongodb integrates a typed MongoDB document repository with Laravel Go.
package mongodb

import (
	"context"
	laravel "go.laravel.com"
	"time"
)

// Package registers one application-scoped service, not a global client.
type Package struct{ configure []func(*Config) }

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
		change(&cfg)
	}
	service, err := NewService(cfg)
	if err != nil {
		return err
	}
	app.Services(service)
	return nil
}

// From resolves the service from a Laravel request or job context.
// As with Laravel's ServicesOf, missing package registration is a programming error.
func From(ctx context.Context) *Service { return laravel.ServicesOf[*Service](ctx) }
