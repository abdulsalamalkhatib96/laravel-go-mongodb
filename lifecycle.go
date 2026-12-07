package mongodb

import (
	"context"
	"errors"
	"time"

	laravel "go.laravel.com"
)

// CloseApplication closes the MongoDB service and Laravel application after
// the host has drained requests and workers. Laravel Go v0.2 does not expose
// a general package shutdown hook; callers using laravel.New can defer this
// helper instead of app.Close. Register the MongoDB package before using it.
func CloseApplication(ctx context.Context, app *laravel.App) error {
	if app == nil {
		return ErrInvalidQuery
	}
	service := From(app.Context(ctx))
	return errors.Join(service.Close(ctx), app.Close())
}

// RunApplication owns the Laravel host and all registered MongoDB pools.
// Use instead of laravel.Run in main; it returns errors rather than exiting.
// Laravel's App.Run handles signals and drains the host before returning.
// The ODM package must be present exactly once in opts.Packages.
func RunApplication(ctx context.Context, opts laravel.Options) (err error) {
	count := 0
	for _, pkg := range opts.Packages {
		if p, ok := pkg.(*Package); ok && p != nil {
			count++
		}
	}
	if count != 1 {
		return ErrInvalidQuery
	}
	app, err := laravel.New(opts)
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		err = errors.Join(err, CloseApplication(cleanup, app))
	}()
	return app.Run(ctx)
}
