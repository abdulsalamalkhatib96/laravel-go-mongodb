package mongodb

import (
	"context"
	"errors"
	"testing"
)

func TestAttemptCallbacks(t *testing.T) {
	old := &transactionAttempt{}
	current := &transactionAttempt{}
	n := 0
	if err := old.add(func(context.Context) error { n += 100; return nil }); err != nil {
		t.Fatal(err)
	}
	old.seal()
	if err := current.add(func(context.Context) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := current.add(func(context.Context) error { panic("observer") }); err != nil {
		t.Fatal(err)
	}
	if err := current.add(func(context.Context) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	current.seal()
	if err := current.add(func(context.Context) error { return nil }); !errors.Is(err, ErrTransactionContext) {
		t.Fatal("sealed attempt accepted callback")
	}
	var post *PostCommitError
	if err := current.dispatch(context.Background()); !errors.As(err, &post) || n != 2 {
		t.Fatalf("dispatch: %v %d", err, n)
	}
	if err := current.dispatch(context.Background()); err != nil || n != 2 {
		t.Fatal("callbacks dispatched twice")
	}
}
