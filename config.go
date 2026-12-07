package mongodb

import (
	"errors"
	"strings"
	"time"
)

// Config configures one MongoDB client and its default database. The URI is secret.
type Config struct {
	URI              string
	Database         string
	OperationTimeout time.Duration
	Connections      map[string]ConnectionConfig
}

// ConnectionConfig describes an additional isolated client/database pair.
type ConnectionConfig struct {
	URI              string
	Database         string
	OperationTimeout time.Duration
}

func (c Config) validate() error {
	if !strings.HasPrefix(c.URI, "mongodb://") && !strings.HasPrefix(c.URI, "mongodb+srv://") {
		return errors.New("mongodb: MONGODB_URI must use mongodb:// or mongodb+srv://")
	}
	if strings.TrimSpace(c.Database) == "" || strings.ContainsAny(c.Database, "/\\.\"$*<>:|?\x00 ") {
		return errors.New("mongodb: invalid MONGODB_DATABASE")
	}
	if c.OperationTimeout <= 0 {
		return errors.New("mongodb: operation timeout must be positive")
	}
	return nil
}
