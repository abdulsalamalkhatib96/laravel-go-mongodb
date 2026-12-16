package mongodb

import "fmt"

func (Config) String() string     { return "mongodb.Config{redacted}" }
func (c Config) GoString() string { return c.String() }

// MarshalJSON keeps connection and authentication secrets out of structured logs.
func (Config) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (ConnectionConfig) String() string     { return "mongodb.ConnectionConfig{redacted}" }
func (c ConnectionConfig) GoString() string { return c.String() }

// MarshalJSON keeps connection and authentication secrets out of structured logs.
func (ConnectionConfig) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }

// Format prevents nested connection strings from appearing in diagnostics.
func (*Service) Format(w fmt.State, _ rune) { _, _ = w.Write([]byte("mongodb.Service{redacted}")) }
