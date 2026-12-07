package mongodb

import (
	"context"
	"errors"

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
