package mongodb

func (Config) String() string     { return "mongodb.Config{redacted}" }
func (c Config) GoString() string { return c.String() }

// MarshalJSON keeps connection and authentication secrets out of structured logs.
func (Config) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
func (ConnectionConfig) String() string     { return "mongodb.ConnectionConfig{redacted}" }
func (c ConnectionConfig) GoString() string { return c.String() }

// MarshalJSON keeps connection and authentication secrets out of structured logs.
func (ConnectionConfig) MarshalJSON() ([]byte, error) { return []byte(`"[redacted]"`), nil }
