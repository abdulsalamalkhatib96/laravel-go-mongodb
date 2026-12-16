package mongodb

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"go.mongodb.org/mongo-driver/v2/mongo"
)

var (
	ErrNestedTransaction  = errors.New("mongodb: nested transactions are not supported")
	ErrTransactionContext = errors.New("mongodb: inactive or cross-client transaction context")
	ErrUnmanagedSession   = errors.New("mongodb: after-commit requires a managed transaction or no session")
)

// PostCommitError indicates the write/transaction succeeded but one or more
// in-process callbacks failed. Never retry the database mutation on this error.
type PostCommitError struct {
	Err error
}

func (e *PostCommitError) Error() string {
	return "mongodb: committed; after-commit callback failed: " + e.Err.Error()
}
func (e *PostCommitError) Unwrap() error { return e.Err }

type transactionKey struct{}

type transactionAttempt struct {
	client  *mongo.Client
	session *mongo.Session
	mu      sync.Mutex
	sealed  bool
	hooks   []func(context.Context) error
}

func transactionFrom(ctx context.Context) *transactionAttempt {
	a, _ := ctx.Value(transactionKey{}).(*transactionAttempt)
	return a
}

func (a *transactionAttempt) active(ctx context.Context) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return !a.sealed && a.session != nil && mongo.SessionFromContext(ctx) == a.session && a.session.TransactionRunning()
}

func (a *transactionAttempt) add(fn func(context.Context) error) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.sealed {
		return ErrTransactionContext
	}
	a.hooks = append(a.hooks, fn)
	return nil
}

func (a *transactionAttempt) seal() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sealed = true
}

func (a *transactionAttempt) dispatch(ctx context.Context) error {
	a.mu.Lock()
	hooks := a.hooks
	a.hooks = nil
	a.mu.Unlock()
	var failures []error
	for _, hook := range hooks {
		if err := runCommitHook(ctx, hook); err != nil {
			failures = append(failures, err)
		}
	}
	if len(failures) > 0 {
		return &PostCommitError{Err: errors.Join(failures...)}
	}
	return nil
}

func runCommitHook(ctx context.Context, fn func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("mongodb: after-commit callback panicked")
		}
	}()
	return fn(ctx)
}

// AfterCommit queues a callback on the current managed transaction attempt.
// Callbacks registered on failed/retried attempts are discarded. They run
// synchronously after commit with the original (non-session) caller context.
// No callback runs if the driver reports an ambiguous/failed commit.
// This is not a durable queue; for reliable delivery use an outbox.
func AfterCommit(ctx context.Context, fn func(context.Context) error) error {
	if fn == nil {
		return ErrInvalidQuery
	}
	a := transactionFrom(ctx)
	if a == nil || !a.active(ctx) {
		return ErrTransactionContext
	}
	return a.add(fn)
}
