package fakeplex

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
)

const fixturePath = "../../testdata/fakeplex/small.json"

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func newServer(t *testing.T, opts Options) (*Fake, *httptest.Server) {
	t.Helper()
	fx, err := LoadFile(fixturePath)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	f := New(fx, opts)
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, srv
}

func do(ctx context.Context, t *testing.T, method, rawURL, token string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, method, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Accept", "application/json")
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	return http.DefaultClient.Do(req)
}

func getJSON(t *testing.T, method, rawURL, token string, wantStatus int, into any) {
	t.Helper()
	resp, err := do(context.Background(), t, method, rawURL, token)
	if err != nil {
		t.Fatalf("%s %s: %v", method, rawURL, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != wantStatus {
		t.Fatalf("%s %s: status %d, want %d", method, rawURL, resp.StatusCode, wantStatus)
	}
	if into != nil {
		if err := json.NewDecoder(resp.Body).Decode(into); err != nil {
			t.Fatalf("decode %s: %v", rawURL, err)
		}
	}
}

func TestLoadFixture(t *testing.T) {
	fx, err := LoadFile(fixturePath)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	if fx.User.AuthToken == "" || fx.Server.MachineIdentifier == "" || fx.Server.AccessToken == "" {
		t.Errorf("fixture is missing user or server fields: %+v", fx)
	}
	if len(fx.Sections) != 1 || len(fx.Sections[0].Movies) != 20 {
		t.Errorf("fixture has %d sections, want 1 with 20 movies", len(fx.Sections))
	}

	bad := []struct {
		name string
		json string
	}{
		{"not JSON", "{"},
		{"unknown field", `{"user":{},"server":{},"surprise":1}`},
		{"no user token", `{"user":{"id":1},"server":{"machineIdentifier":"m","accessToken":"s"}}`},
		{"no server identity", `{"user":{"id":1,"authToken":"a"},"server":{}}`},
		{"member shares the owner's token", `{"user":{"authToken":"a"},"server":{"machineIdentifier":"m","accessToken":"s"},"members":[{"authToken":"a"}]}`},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Load(strings.NewReader(tt.json)); err == nil {
				t.Error("Load succeeded, want an error")
			}
		})
	}
}

func TestPINFlow(t *testing.T) {
	tests := []struct {
		name          string
		autoAuthorize bool
		authorize     bool
		wantToken     string
	}{
		{"pending until authorized", false, false, ""},
		{"authorized by the test", false, true, "fake-account-token"},
		{"auto-authorized for demo mode", true, false, "fake-account-token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, srv := newServer(t, Options{AutoAuthorize: tt.autoAuthorize})
			var pin pinJSON
			getJSON(t, http.MethodPost, srv.URL+"/api/v2/pins?strong=true", "", http.StatusCreated, &pin)
			if pin.ID == 0 || pin.Code == "" || pin.AuthToken != nil {
				t.Fatalf("created PIN = %+v, want an id, a code and no token", pin)
			}
			if tt.authorize {
				if err := f.AuthorizePIN(pin.ID); err != nil {
					t.Fatal(err)
				}
			}
			var polled pinJSON
			getJSON(t, http.MethodGet, srv.URL+"/api/v2/pins/"+itoa(pin.ID)+"?code="+url.QueryEscape(pin.Code), "", http.StatusOK, &polled)
			got := ""
			if polled.AuthToken != nil {
				got = *polled.AuthToken
			}
			if got != tt.wantToken {
				t.Errorf("polled token = %q, want %q", got, tt.wantToken)
			}
		})
	}

	t.Run("wrong code or id is not found", func(t *testing.T) {
		_, srv := newServer(t, Options{})
		var pin pinJSON
		getJSON(t, http.MethodPost, srv.URL+"/api/v2/pins", "", http.StatusCreated, &pin)
		getJSON(t, http.MethodGet, srv.URL+"/api/v2/pins/"+itoa(pin.ID)+"?code=WRONG", "", http.StatusNotFound, nil)
		getJSON(t, http.MethodGet, srv.URL+"/api/v2/pins/999?code="+pin.Code, "", http.StatusNotFound, nil)
	})
}

func TestUserAndResources(t *testing.T) {
	_, srv := newServer(t, Options{})

	var user struct {
		ID       int64  `json:"id"`
		UUID     string `json:"uuid"`
		Username string `json:"username"`
	}
	getJSON(t, http.MethodGet, srv.URL+"/api/v2/user", "fake-account-token", http.StatusOK, &user)
	if user.UUID != "fake-user-0001" || user.Username != "demo-owner" {
		t.Errorf("user = %+v", user)
	}
	getJSON(t, http.MethodGet, srv.URL+"/api/v2/user", "wrong-token", http.StatusUnauthorized, nil)

	var resources []struct {
		ClientIdentifier string `json:"clientIdentifier"`
		Provides         string `json:"provides"`
		AccessToken      string `json:"accessToken"`
		Owned            bool   `json:"owned"`
		Connections      []struct {
			URI   string `json:"uri"`
			Local bool   `json:"local"`
			Relay bool   `json:"relay"`
		} `json:"connections"`
	}
	getJSON(t, http.MethodGet, srv.URL+"/api/v2/resources?includeHttps=1", "fake-account-token", http.StatusOK, &resources)
	if len(resources) != 2 {
		t.Fatalf("resources = %d entries, want the owned and the shared server", len(resources))
	}
	r := resources[0]
	if r.ClientIdentifier != "fake-pms-0001" || r.Provides != "server" || r.AccessToken != "fake-server-token" || !r.Owned {
		t.Errorf("resource = %+v", r)
	}
	if len(r.Connections) != 1 || r.Connections[0].URI != srv.URL {
		t.Errorf("resource connections = %+v, want one pointing at %s", r.Connections, srv.URL)
	}
	sh := resources[1]
	if sh.ClientIdentifier != "fake-pms-0002" || sh.AccessToken != "fake-shared-server-token" || sh.Owned {
		t.Errorf("shared resource = %+v", sh)
	}
	sharedURI := srv.URL + "/servers/fake-pms-0002"
	if len(sh.Connections) != 3 || !sh.Connections[0].Relay || sh.Connections[1].URI != srv.URL || sh.Connections[2].URI != sharedURI {
		t.Errorf("shared connections = %+v, want relay, stale local, remote at %s", sh.Connections, sharedURI)
	}
	var identity struct {
		MediaContainer struct {
			MachineIdentifier string `json:"machineIdentifier"`
		} `json:"MediaContainer"`
	}
	getJSON(t, http.MethodGet, sharedURI+"/identity", "", http.StatusOK, &identity)
	if identity.MediaContainer.MachineIdentifier != "fake-pms-0002" {
		t.Errorf("shared identity = %+v", identity)
	}
	getJSON(t, http.MethodGet, srv.URL+"/servers/nope/identity", "", http.StatusNotFound, nil)
	getJSON(t, http.MethodGet, srv.URL+"/api/v2/resources", "", http.StatusUnauthorized, nil)
}

func TestServerIdentityAndSections(t *testing.T) {
	_, srv := newServer(t, Options{})

	var identity struct {
		MediaContainer struct {
			MachineIdentifier string `json:"machineIdentifier"`
			Version           string `json:"version"`
		} `json:"MediaContainer"`
	}
	getJSON(t, http.MethodGet, srv.URL+"/identity", "", http.StatusOK, &identity)
	if identity.MediaContainer.MachineIdentifier != "fake-pms-0001" {
		t.Errorf("identity = %+v", identity)
	}

	var sections struct {
		MediaContainer struct {
			Size      int `json:"size"`
			Directory []struct {
				Key   string `json:"key"`
				Title string `json:"title"`
				Type  string `json:"type"`
			} `json:"Directory"`
		} `json:"MediaContainer"`
	}
	getJSON(t, http.MethodGet, srv.URL+"/library/sections", "fake-server-token", http.StatusOK, &sections)
	mc := sections.MediaContainer
	if mc.Size != 1 || len(mc.Directory) != 1 || mc.Directory[0].Key != "1" || mc.Directory[0].Type != "movie" {
		t.Errorf("sections = %+v", mc)
	}
	getJSON(t, http.MethodGet, srv.URL+"/library/sections", "fake-account-token", http.StatusUnauthorized, nil)
}

func TestRecordsWrites(t *testing.T) {
	f, srv := newServer(t, Options{})
	getJSON(t, http.MethodGet, srv.URL+"/identity", "", http.StatusOK, nil)
	getJSON(t, http.MethodPost, srv.URL+"/api/v2/pins?strong=true", "", http.StatusCreated, nil)

	writes := f.Writes()
	if len(writes) != 1 {
		t.Fatalf("Writes() = %d, want 1 (reads are not recorded)", len(writes))
	}
	w := writes[0]
	if w.Method != http.MethodPost || w.Route != "POST /api/v2/pins" || w.Query.Get("strong") != "true" {
		t.Errorf("write = %+v", w)
	}
}

func TestInjectedFailures(t *testing.T) {
	tests := []struct {
		name       string
		route      string
		failure    Failure
		method     string
		path       string
		token      string
		wantStatus int
	}{
		{"401 on identity", "GET /identity", Unauthorized, http.MethodGet, "/identity", "", http.StatusUnauthorized},
		{"503 on sections", "GET /library/sections", Unavailable, http.MethodGet, "/library/sections", "fake-server-token", http.StatusServiceUnavailable},
		{"503 on PIN create records no write", "POST /api/v2/pins", Unavailable, http.MethodPost, "/api/v2/pins", "", http.StatusServiceUnavailable},
		{"403 on sections", "GET /library/sections", Forbidden, http.MethodGet, "/library/sections", "fake-server-token", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, srv := newServer(t, Options{})
			f.Fail(tt.route, tt.failure)
			getJSON(t, tt.method, srv.URL+tt.path, tt.token, tt.wantStatus, nil)
			if n := len(f.Writes()); n != 0 {
				t.Errorf("Writes() = %d after a refused request, want 0", n)
			}
			f.Fail(tt.route, None)
			getJSON(t, tt.method, srv.URL+tt.path, tt.token, map[string]int{http.MethodGet: 200, http.MethodPost: 201}[tt.method], nil)
		})
	}

	t.Run("timeout after the write", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		// Cancel the client's request as soon as the write is recorded, the
		// way a client timeout would, without waiting on the wall clock.
		f, srv := newServer(t, Options{OnWrite: func(Request) { cancel() }})
		f.Fail("POST /api/v2/pins", TimeoutAfterWrite)

		resp, err := do(ctx, t, http.MethodPost, srv.URL+"/api/v2/pins", "")
		if err == nil {
			_ = resp.Body.Close()
			t.Fatalf("request returned status %d, want it to hang until cancelled", resp.StatusCode)
		}
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if n := len(f.Writes()); n != 1 {
			t.Errorf("Writes() = %d, want the write recorded before the hang", n)
		}
	})
}
