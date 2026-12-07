package mongodb

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"go.mongodb.org/mongo-driver/v2/mongo/readpref"
)

var ErrClosed = errors.New("mongodb: service closed")

// Service owns a lazy, pooled MongoDB client. Close it after request and worker drain.
// Do not copy it. Registration does not open a client pool; URI parsing can perform DNS for SRV records.
type Service struct {
	cfg    Config
	mu     sync.Mutex
	client *mongo.Client
	closed bool
}

func NewService(cfg Config) (*Service, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	// Validate the parsed connection options without opening a client pool. Redact URI details.
	if err := options.Client().ApplyURI(cfg.URI).Validate(); err != nil {
		return nil, errors.New("mongodb: invalid connection options")
	}
	return &Service{cfg: cfg}, nil
}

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
	if s.client == nil {
		return nil
	}
	if err := s.client.Disconnect(ctx); err != nil {
		return err
	}
	s.client = nil
	return nil
}

// Transaction retries according to the driver's transaction policy. The callback
// may execute more than once; do not perform external side effects in it.
// A replica set or sharded deployment is required. Pass tx to every operation.
func (s *Service) Transaction(ctx context.Context, fn func(tx context.Context) error) error {
	if fn == nil {
		return errors.New("mongodb: nil transaction callback")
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
	_, err = session.WithTransaction(ctx, func(tx context.Context) (any, error) { return nil, fn(tx) })
	return err
}
