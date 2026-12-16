package mongodb

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRedactedConfiguration(t *testing.T) {
	for _, cfg := range []any{Config{URI: "token-secret", Connections: map[string]ConnectionConfig{"other": {URI: "token-secret"}}}, ConnectionConfig{URI: "token-secret"}} {
		b, err := json.Marshal(cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range []string{string(b), fmt.Sprintf("%v", cfg), fmt.Sprintf("%+v", cfg), fmt.Sprintf("%#v", cfg)} {
			if strings.Contains(s, "token-secret") || !strings.Contains(s, "redacted") {
				t.Fatal("configuration was not redacted")
			}
		}
	}
}

func TestServiceDiagnosticsAndWriteConcern(t *testing.T) {
	const url = "mongodb://fixture:token-secret@localhost:27017/"
	cfg := Config{URI: url, Database: "example", OperationTimeout: time.Second, Connections: map[string]ConnectionConfig{"secondary": {URI: url, Database: "other"}}}
	s, err := NewService(cfg)
	if err != nil {
		t.Fatal(err)
	}
	child, err := s.Connection("secondary")
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []*Service{s, child} {
		for _, msg := range []string{fmt.Sprintf("%v", v), fmt.Sprintf("%+v", v), fmt.Sprintf("%#v", v)} {
			if strings.Contains(msg, "token-secret") || !strings.Contains(msg, "redacted") {
				t.Error("unsafe service diagnostics")
			}
		}
	}
	cfg.Connections["secondary"] = ConnectionConfig{URI: url + "?w=0", Database: "other"}
	if _, err = NewService(cfg); err == nil {
		t.Error("unacknowledged named writes allowed")
	}
	cfg.Connections = nil
	cfg.URI = url + "?w=0"
	if _, err = NewService(cfg); err == nil {
		t.Error("unacknowledged default writes allowed")
	}
}
