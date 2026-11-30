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

// A home library carries the library it describes, so the document must list
// the library's own fields too, not only the status around it.
func TestHomeLibrarySchemaHasTheLibraryFields(t *testing.T) {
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
	home := doc.Components.Schemas["HomeLibrary"]
	for _, f := range []string{"id", "title", "enabled", "syncedAt", "index", "jobs"} {
		if home.Properties[f] == nil {
			t.Errorf("HomeLibrary has no %q property; got %v", f, home.Properties)
		}
	}
}

// A row of the adoptable list across libraries embeds the library's own
// adoptable row, so the document must list its fields too: the web client is
// generated from it.
func TestLibraryAdoptableSchemaHasTheAdoptableFields(t *testing.T) {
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
	row := doc.Components.Schemas["LibraryAdoptable"]
	for _, f := range []string{"kind", "ratingKey", "title", "itemCount", "posters", "libraryId", "libraryTitle"} {
		if row.Properties[f] == nil {
			t.Errorf("LibraryAdoptable has no %q property; got %v", f, row.Properties)
		}
	}
}
