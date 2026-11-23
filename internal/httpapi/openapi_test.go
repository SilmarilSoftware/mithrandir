package httpapi

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
)

func TestCommittedOpenAPIMatchesTheHandlers(t *testing.T) {
	want, err := OpenAPIJSON()
	if err != nil {
		t.Fatalf("OpenAPIJSON: %v", err)
	}
	got, err := os.ReadFile("../../api/openapi.json")
	if err != nil {
		t.Fatalf("read committed document: %v", err)
	}
	if !bytes.Equal(got, want) {
		t.Error("api/openapi.json is stale; run `make gen` and commit the result")
	}

	var doc struct {
		OpenAPI string         `json:"openapi"`
		Paths   map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(got, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Errorf("openapi = %q, want 3.1.0", doc.OpenAPI)
	}
	for _, p := range []string{"/healthz", "/readyz"} {
		if doc.Paths[p] == nil {
			t.Errorf("committed document has no %s", p)
		}
	}
}
