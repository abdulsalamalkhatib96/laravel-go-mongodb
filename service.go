package mongodb

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
	"go.mongodb.org/mongo-driver/v2/mongo/writeconcern"
)

var ErrClosed = errors.New("mongodb: service closed")

// Service owns a lazy, pooled MongoDB client. Close it after request and worker drain.
// Do not copy it. Registration does not open a client pool; URI parsing can perform DNS for SRV records.
type Service struct {
	cfg    Config
	mu     sync.Mutex
	client *mongo.Client
	closed bool
	named  map[string]*Service
}

func NewService(cfg Config) (*Service, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	// Validate the parsed connection options without opening a client pool. Redact URI details.
	parsed := options.Client().ApplyURI(cfg.URI)
	if err := parsed.Validate(); err != nil || !parsed.WriteConcern.Acknowledged() {
		return nil, errors.New("mongodb: invalid connection options")
	}
	s := &Service{cfg: cfg, named: make(map[string]*Service, len(cfg.Connections))}
	for name, named := range cfg.Connections {
		if name == "" || name == "default" || strings.TrimSpace(name) != name {
			return nil, errors.New("mongodb: invalid connection name")
		}
		timeout := named.OperationTimeout
		if timeout == 0 {
			timeout = cfg.OperationTimeout
		}
		child, err := NewService(Config{URI: named.URI, Database: named.Database, OperationTimeout: timeout})
		if err != nil {
			return nil, fmt.Errorf("mongodb: connection %q: %w", name, err)
		}
		s.named[name] = child
	}
	s.cfg.Connections = nil
	return s, nil
}

// Connection returns the named service; "default" and "" refer to this service.
// Transactions must use repositories from the same connection that opened the session.
func (s *Service) Connection(name string) (*Service, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	if name == "" || name == "default" {
		return s, nil
	}
	child, ok := s.named[name]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownConnection, name)
	}
	return child, nil
}

var ErrUnknownConnection = errors.New("mongodb: unknown connection")

func (s *Service) Client() (*mongo.Client, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, ErrClosed
	}
	if s.client != nil {
		return s.client, nil
	}
	client, err := mongo.Connect(options.Client().ApplyURI(s.cfg.URI).SetTimeout(s.cfg.OperationTimeout))
	if err != nil {
		return nil, errors.New("mongodb: client initialization failed")
	}
	s.client = client
	return client, nil
}

func (s *Service) Database() (*mongo.Database, error) {
	client, err := s.Client()
	if err != nil {
		return nil, err
	}
	return client.Database(s.cfg.Database), nil
}

func (s *Service) Ping(ctx context.Context) error {
	client, err := s.Client()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, s.cfg.OperationTimeout)
	defer cancel()
	return client.Ping(ctx, readpref.Primary())
}

// Close prevents new client lookups. The application must drain operations first.
// A cancelled disconnect can be retried by calling Close again.
func (s *Service) Close(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	var errs []error
	for name, child := range s.named {
		if err := child.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("mongodb: close %q: %w", name, err))
		}
	}
	if s.client != nil {
		if err := s.client.Disconnect(ctx); err != nil {
			errs = append(errs, err)
		} else {
			s.client = nil
		}
	}
	return errors.Join(errs...)
}

// Transaction retries according to the driver's transaction policy. The callback
// may execute more than once; do not perform external side effects in it.
// A replica set or sharded deployment is required. Pass tx to every operation.
func (s *Service) Transaction(ctx context.Context, fn func(tx context.Context) error) error {
	if fn == nil {
		return errors.New("mongodb: nil transaction callback")
	}
	if mongo.SessionFromContext(ctx) != nil || transactionFrom(ctx) != nil {
		return ErrNestedTransaction
	}
	client, err := s.Client()
	if err != nil {
		return err
	}
	session, err := client.StartSession()
	if err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		session.EndSession(cleanup)
	}()
	var committed *transactionAttempt
	_, err = session.WithTransaction(ctx, func(tx context.Context) (any, error) {
		attempt := &transactionAttempt{client: client, session: session}
		committed = attempt
		defer attempt.seal()
		if err := fn(context.WithValue(tx, transactionKey{}, attempt)); err != nil {
			return nil, err
		}
		// WithTransaction treats a successful explicit abort as nil. Never
		// dispatch hooks unless the driver still owns the commit decision.
		if !session.TransactionRunning() {
			return nil, ErrTransactionContext
		}
		return nil, nil
	}, options.Transaction().SetWriteConcern(writeconcern.Majority()))
	if err != nil {
		return err
	}
	if committed == nil {
		return errors.New("mongodb: transaction completed without callback")
	}
	return committed.dispatch(ctx)
}
