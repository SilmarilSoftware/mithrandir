package fakeplex

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestAuthPage(t *testing.T) {
	f, srv := newServer(t, Options{})

	_, page := send(t, srv.URL+"/auth", nil)
	for _, want := range []string{`value="fake-user-0001">Demo Owner`, `value="fake-user-0002">Demo Friend`} {
		if !strings.Contains(page, want) {
			t.Errorf("auth page lacks %q:\n%s", want, page)
		}
	}

	tests := []struct {
		name       string
		account    string
		wantStatus int
		wantToken  string
	}{
		{"unknown account changes nothing", "nobody", http.StatusNotFound, ""},
		{"a member signs in with their own token", "fake-user-0002", http.StatusOK, "fake-friend-token"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var pin pinJSON
			getJSON(t, http.MethodPost, srv.URL+"/api/v2/pins", "", http.StatusCreated, &pin)
			if status, page := send(t, srv.URL+"/auth", url.Values{"code": {pin.Code}, "account": {tt.account}}); status != tt.wantStatus {
				t.Fatalf("approve: status %d, want %d: %s", status, tt.wantStatus, page)
			}
			var polled pinJSON
			getJSON(t, http.MethodGet, srv.URL+"/api/v2/pins/"+itoa(pin.ID)+"?code="+url.QueryEscape(pin.Code), "", http.StatusOK, &polled)
			if got := deref(polled.AuthToken); got != tt.wantToken {
				t.Errorf("polled token = %q, want %q", got, tt.wantToken)
			}
		})
	}

	t.Run("unknown code is not found", func(t *testing.T) {
		if status, _ := send(t, srv.URL+"/auth", url.Values{"code": {"NOPE"}, "account": {"fake-user-0001"}}); status != http.StatusNotFound {
			t.Errorf("status %d, want 404", status)
		}
	})

	t.Run("served under another path", func(t *testing.T) {
		mounted := httptest.NewServer(f.AuthPage())
		t.Cleanup(mounted.Close)
		var pin pinJSON
		getJSON(t, http.MethodPost, srv.URL+"/api/v2/pins", "", http.StatusCreated, &pin)
		status, page := send(t, mounted.URL+"/demo/plex/auth", url.Values{"code": {pin.Code}, "account": {"fake-user-0001"}})
		if status != http.StatusOK || !strings.Contains(page, "Signed in to Plex as Demo Owner") {
			t.Errorf("approve: status %d: %s", status, page)
		}
	})
}

func TestMemberSeesOwnersServerAsShared(t *testing.T) {
	_, srv := newServer(t, Options{})
	var user User
	getJSON(t, http.MethodGet, srv.URL+"/api/v2/user", "fake-friend-token", http.StatusOK, &user)
	if user.UUID != "fake-user-0002" {
		t.Errorf("user = %+v, want the member", user)
	}
	var resources []struct {
		ClientIdentifier string `json:"clientIdentifier"`
		AccessToken      string `json:"accessToken"`
		Owned            bool   `json:"owned"`
	}
	getJSON(t, http.MethodGet, srv.URL+"/api/v2/resources", "fake-friend-token", http.StatusOK, &resources)
	if len(resources) != 1 || resources[0].ClientIdentifier != "fake-pms-0001" || resources[0].Owned || resources[0].AccessToken != "fake-friend-server-token" {
		t.Errorf("resources = %+v, want only the owner's server, not owned, with the member's own token", resources)
	}
}

// send GETs rawURL, or POSTs form when it is set, and returns the status and
// body.
func send(t *testing.T, rawURL string, form url.Values) (int, string) {
	t.Helper()
	method, body := http.MethodGet, ""
	if form != nil {
		method, body = http.MethodPost, form.Encode()
	}
	req, err := http.NewRequestWithContext(context.Background(), method, rawURL, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(b)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
