package mongodb

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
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
