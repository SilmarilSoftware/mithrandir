package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// access says who may call an operation.
type access int

const (
	// public needs no session.
	public access = iota
	// signedIn needs any user's session.
	signedIn
	// adminOnly needs an admin's session; anyone else gets 404, as if the
	// route did not exist.
	adminOnly
)

// accessRules lists every operation the API serves and who may call it. A
// route added without a row here fails TestEveryOperationFollowsItsAccessRule,
// so each new route states its rule and gets the checks below for free.
var accessRules = map[string]access{
	"GET /healthz":                        public,
	"GET /readyz":                         public,
	"GET /api/v1/version":                 public,
	"GET /api/v1/licences/{file}":         public,
	"GET /api/v1/setup":                   public,
	"GET /api/v1/auth/address":            public,
	"GET /api/v1/auth/session":            public,
	"POST /api/v1/auth/plex/start":        public,
	"POST /api/v1/auth/plex/poll":         public,
	"POST /api/v1/auth/demo":              public,
	"POST /api/v1/webhooks/plex/{secret}": public,

	"GET /api/v1/activity":                                     signedIn,
	"GET /api/v1/agent-tokens":                                 signedIn,
	"POST /api/v1/agent-tokens":                                signedIn,
	"DELETE /api/v1/agent-tokens/{id}":                         signedIn,
	"POST /api/v1/auth/logout":                                 signedIn,
	"POST /api/v1/auto-additions/{id}/undo":                    signedIn,
	"POST /api/v1/chat-drafts/{id}/stage":                      signedIn,
	"GET /api/v1/connections":                                  signedIn,
	"GET /api/v1/connections/{id}":                             signedIn,
	"DELETE /api/v1/connections/{id}":                          signedIn,
	"POST /api/v1/connections/{id}/sync":                       signedIn,
	"GET /api/v1/chat/models":                                  signedIn,
	"PUT /api/v1/chat/model":                                   signedIn,
	"GET /api/v1/conversations":                                signedIn,
	"DELETE /api/v1/conversations/{id}":                        signedIn,
	"GET /api/v1/conversations/{id}":                           signedIn,
	"POST /api/v1/conversations/{id}/messages":                 signedIn,
	"GET /api/v1/events":                                       signedIn,
	"GET /api/v1/home":                                         signedIn,
	"GET /api/v1/items/{id}/poster":                            signedIn,
	"GET /api/v1/jobs/{id}":                                    signedIn,
	"GET /api/v1/libraries":                                    signedIn,
	"GET /api/v1/libraries/{id}/categorize":                    signedIn,
	"POST /api/v1/libraries/{id}/categorize":                   signedIn,
	"GET /api/v1/libraries/{id}/conversations":                 signedIn,
	"POST /api/v1/libraries/{id}/conversations":                signedIn,
	"GET /api/v1/libraries/{id}/index":                         signedIn,
	"GET /api/v1/libraries/{id}/items":                         signedIn,
	"GET /api/v1/libraries/{id}/items/{itemId}":                signedIn,
	"GET /api/v1/libraries/{id}/outputs":                       signedIn,
	"POST /api/v1/libraries/{id}/outputs":                      signedIn,
	"GET /api/v1/libraries/{id}/outputs/adoptable":             signedIn,
	"PUT /api/v1/libraries/{id}/outputs/{outputId}/auto-apply": signedIn,
	"GET /api/v1/libraries/{id}/proposals":                     signedIn,
	"GET /api/v1/outputs":                                      signedIn,
	"GET /api/v1/outputs/adoptable":                            signedIn,
	"DELETE /api/v1/outputs/{id}":                              signedIn,
	"GET /api/v1/outputs/{id}":                                 signedIn,
	"PUT /api/v1/outputs/{id}/items":                           signedIn,
	"POST /api/v1/outputs/{id}/resync":                         signedIn,
	"POST /api/v1/outputs/{id}/pull":                           signedIn,
	"GET /api/v1/proposal-runs/{id}":                           signedIn,
	"DELETE /api/v1/proposals":                                 signedIn,
	"GET /api/v1/proposals":                                    signedIn,
	"DELETE /api/v1/proposals/{id}":                            signedIn,
	"GET /api/v1/proposals/{id}":                               signedIn,
	"PATCH /api/v1/proposals/{id}":                             signedIn,
	"POST /api/v1/proposals/{id}/add-to-plex":                  signedIn,
	"POST /api/v1/proposals/{id}/apply":                        signedIn,
	"POST /api/v1/proposals/{id}/state":                        signedIn,
	"GET /api/v1/servers":                                      signedIn,
	"POST /api/v1/servers/{machineIdentifier}/connect":         signedIn,

	"DELETE /api/v1/admin/addresses":                 adminOnly,
	"GET /api/v1/admin/addresses":                    adminOnly,
	"POST /api/v1/admin/addresses":                   adminOnly,
	"GET /api/v1/admin/categorize-settings":          adminOnly,
	"PUT /api/v1/admin/categorize-settings":          adminOnly,
	"GET /api/v1/admin/chat-debug":                   adminOnly,
	"PUT /api/v1/admin/chat-debug":                   adminOnly,
	"GET /api/v1/admin/chat-debug/snapshots":         adminOnly,
	"POST /api/v1/admin/chat-debug/snapshots":        adminOnly,
	"DELETE /api/v1/admin/chat-debug/snapshots":      adminOnly,
	"GET /api/v1/admin/chat-debug/snapshots/{id}":    adminOnly,
	"DELETE /api/v1/admin/chat-debug/snapshots/{id}": adminOnly,
	"GET /api/v1/admin/invitations":                  adminOnly,
	"POST /api/v1/admin/invitations":                 adminOnly,
	"DELETE /api/v1/admin/invitations/{id}":          adminOnly,
	"GET /api/v1/admin/database":                     adminOnly,
	"POST /api/v1/admin/database/compact":            adminOnly,
	"GET /api/v1/admin/libraries":                    adminOnly,
	"PUT /api/v1/admin/libraries/{id}":               adminOnly,
	"GET /api/v1/admin/metrics-settings":             adminOnly,
	"GET /api/v1/admin/usage":                        adminOnly,
	"GET /api/v1/admin/usage-settings":               adminOnly,
	"PUT /api/v1/admin/usage-settings":               adminOnly,
	"PUT /api/v1/admin/metrics-settings":             adminOnly,
	"DELETE /api/v1/admin/metrics-settings/token":    adminOnly,
	"POST /api/v1/admin/metrics-settings/token":      adminOnly,
	"GET /api/v1/admin/chat-models":                  adminOnly,
	"POST /api/v1/admin/chat-models":                 adminOnly,
	"PUT /api/v1/admin/chat-models/{id}":             adminOnly,
	"DELETE /api/v1/admin/chat-models/{id}":          adminOnly,
	"PUT /api/v1/admin/chat-models/{id}/default":     adminOnly,
	"GET /api/v1/admin/model-provider-presets":       adminOnly,
	"GET /api/v1/admin/model-providers":              adminOnly,
	"POST /api/v1/admin/model-providers":             adminOnly,
	"DELETE /api/v1/admin/model-providers/{id}":      adminOnly,
	"PUT /api/v1/admin/model-providers/{id}":         adminOnly,
	"GET /api/v1/admin/model-providers/{id}/models":  adminOnly,
	"POST /api/v1/admin/model-providers/{id}/test":   adminOnly,
	"GET /api/v1/admin/model-roles":                  adminOnly,
	"PUT /api/v1/admin/model-roles/{role}":           adminOnly,
	"GET /api/v1/admin/model-usage":                  adminOnly,
	"GET /api/v1/admin/plex-webhook":                 adminOnly,
	"POST /api/v1/admin/plex-webhook/rotate":         adminOnly,
	"GET /api/v1/admin/sync-settings":                adminOnly,
	"PUT /api/v1/admin/sync-settings":                adminOnly,
	"GET /api/v1/admin/trusted-proxies":              adminOnly,
	"PUT /api/v1/admin/trusted-proxies":              adminOnly,
	"GET /api/v1/admin/users":                        adminOnly,
	"DELETE /api/v1/admin/users/{id}":                adminOnly,
	"POST /api/v1/admin/users/{id}/disable":          adminOnly,

	// newAuthEnv's own test-only route.
	"GET /api/v1/test/admin": adminOnly,
}

// validBodies are request bodies for operations whose handler checks more
// than the schema says before it looks the ID up.
var validBodies = map[string]string{
	"PUT /api/v1/admin/model-providers/{id}": `{"type":"ollama","name":"x","baseUrl":"http://ollama.example:11434"}`,
}

// missingID stands in for every path parameter: no row has it, so a route
// that looks the ID up must answer 404, never 403 or 500.
const missingID = "no-such-id"

type operation struct {
	method, path string
	// fixed are path parameters with a closed set of values, such as a
	// model role: they are not IDs, so they take their first value and the
	// unknown-ID check skips them.
	fixed map[string]string
	// body is a request body that passes schema validation, so a handler
	// is reached; empty when the operation takes none.
	body string
}

func (o operation) key() string { return o.method + " " + o.path }

var pathParam = regexp.MustCompile(`\{[^}]+\}`)

func (o operation) url() string {
	return pathParam.ReplaceAllStringFunc(o.path, func(p string) string {
		if v, ok := o.fixed[strings.Trim(p, "{}")]; ok {
			return v
		}
		return missingID
	})
}

// takesID reports whether the path has a parameter that names a row.
func (o operation) takesID() bool { return len(pathParam.FindAllString(o.path, -1)) > len(o.fixed) }

func (o operation) unsafe() bool { return o.method != http.MethodGet && o.method != http.MethodHead }

// TestEveryOperationFollowsItsAccessRule walks the served OpenAPI document and
// checks every operation against its row in accessRules: signed out gets 401;
// an unsafe method without the CSRF token gets 403; a member on an admin route
// gets 404; and an ID no row has gets 404.
func TestEveryOperationFollowsItsAccessRule(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	// Both have a Plex token, as after a real sign-in, so a route that asks
	// plex.tv first still reaches its lookup.
	member := e.signInWithPlexTokenAs(t, "plex-member", fakeAccountToken, store.RoleMember)
	admin := e.signInWithPlexTokenAs(t, "plex-admin", fakeAccountToken, store.RoleAdmin)
	ops := servedOperations(t, e)

	served := map[string]bool{}
	for _, op := range ops {
		served[op.key()] = true
	}
	for key := range accessRules {
		if !served[key] {
			t.Errorf("accessRules has %q, which the API does not serve; remove the row", key)
		}
	}

	for _, op := range ops {
		t.Run(op.key(), func(t *testing.T) {
			rule, ok := accessRules[op.key()]
			if !ok {
				t.Fatalf("no row in accessRules for %q; add one saying who may call it", op.key())
			}
			if rule == public {
				return
			}
			// Signed out, with a valid Origin so only the missing session
			// can refuse it.
			if got := e.status(t, req{method: op.method, path: op.url(), origin: testOrigin, body: op.body}); got != http.StatusUnauthorized {
				t.Errorf("signed out = %d, want 401", got)
			}
			caller := member
			if rule == adminOnly {
				caller = admin
				if got := e.status(t, req{method: op.method, path: op.url(), token: member.Token, origin: testOrigin, csrf: member.CSRFToken, body: op.body}); got != http.StatusNotFound {
					t.Errorf("member on an admin route = %d, want 404", got)
				}
			}
			if op.unsafe() {
				if got := e.status(t, req{method: op.method, path: op.url(), token: caller.Token, origin: testOrigin, body: op.body}); got != http.StatusForbidden {
					t.Errorf("no CSRF token = %d, want 403", got)
				}
			}
			if op.takesID() {
				if got := e.status(t, req{method: op.method, path: op.url(), token: caller.Token, origin: testOrigin, csrf: caller.CSRFToken, body: op.body}); got != http.StatusNotFound {
					t.Errorf("an ID no row has = %d, want 404", got)
				}
			}
		})
	}
}

// servedOperations reads the server's own OpenAPI document, so a route
// registered anywhere shows up here.
func servedOperations(t *testing.T, e *authEnv) []operation {
	t.Helper()
	resp, err := http.Get(e.srv.URL + "/api/v1/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var doc struct {
		Paths map[string]map[string]struct {
			Parameters []struct {
				Name   string `json:"name"`
				In     string `json:"in"`
				Schema struct {
					Enum []any `json:"enum"`
				} `json:"schema"`
			} `json:"parameters"`
			RequestBody *struct {
				Required bool `json:"required"`
				Content  map[string]struct {
					Schema json.RawMessage `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		} `json:"paths"`
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	var ops []operation
	for path, methods := range doc.Paths {
		for method, o := range methods {
			op := operation{method: strings.ToUpper(method), path: path, fixed: map[string]string{}}
			for _, p := range o.Parameters {
				if p.In == "path" && len(p.Schema.Enum) > 0 {
					op.fixed[p.Name] = fmt.Sprint(p.Schema.Enum[0])
				}
			}
			if body, ok := validBodies[op.key()]; ok {
				op.body = body
			} else if o.RequestBody != nil && o.RequestBody.Required {
				b, err := json.Marshal(sample(t, o.RequestBody.Content["application/json"].Schema, doc.Components.Schemas))
				if err != nil {
					t.Fatal(err)
				}
				op.body = string(b)
			}
			ops = append(ops, op)
		}
	}
	sort.Slice(ops, func(i, j int) bool { return ops[i].key() < ops[j].key() })
	return ops
}

// sample builds a value that satisfies schema: every required property, the
// first enum value, the minimum, a string of the minimum length.
func sample(t *testing.T, raw json.RawMessage, schemas map[string]json.RawMessage) any {
	t.Helper()
	var s struct {
		Ref        string                     `json:"$ref"`
		Type       any                        `json:"type"`
		Enum       []any                      `json:"enum"`
		Minimum    *float64                   `json:"minimum"`
		MinLength  int                        `json:"minLength"`
		MinItems   int                        `json:"minItems"`
		Items      json.RawMessage            `json:"items"`
		Properties map[string]json.RawMessage `json:"properties"`
		Required   []string                   `json:"required"`
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if s.Ref != "" {
		return sample(t, schemas[strings.TrimPrefix(s.Ref, "#/components/schemas/")], schemas)
	}
	if len(s.Enum) > 0 {
		return s.Enum[0]
	}
	typ := fmt.Sprint(s.Type)
	if list, ok := s.Type.([]any); ok && len(list) > 0 {
		typ = fmt.Sprint(list[0])
	}
	switch typ {
	case "object":
		out := map[string]any{}
		for _, name := range s.Required {
			if name == "$schema" {
				continue
			}
			out[name] = sample(t, s.Properties[name], schemas)
		}
		return out
	case "array":
		out := []any{}
		for range s.MinItems {
			out = append(out, sample(t, s.Items, schemas))
		}
		return out
	case "integer", "number":
		if s.Minimum != nil {
			return *s.Minimum
		}
		return 0
	case "boolean":
		return false
	default:
		return strings.Repeat("x", max(s.MinLength, 1))
	}
}
