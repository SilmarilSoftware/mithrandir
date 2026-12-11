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

// The schemas the web app reads field by field keep those fields.
func TestSchemasKeepTheFieldsTheWebAppReads(t *testing.T) {
	raw, err := OpenAPIJSON()
	if err != nil {
		t.Fatalf("OpenAPIJSON: %v", err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]struct {
				Properties map[string]any `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for schema, fields := range map[string][]string{
		"HomeLibrary":      {"id", "title", "enabled", "itemCount", "syncedAt", "syncState", "index", "jobs"},
		"LibraryAdoptable": {"kind", "ratingKey", "title", "itemCount", "posters", "libraryId", "libraryTitle"},
	} {
		props := doc.Components.Schemas[schema].Properties
		for _, f := range fields {
			if props[f] == nil {
				t.Errorf("%s has no %q property; got %v", schema, f, props)
			}
		}
	}
}
