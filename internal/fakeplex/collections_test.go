package fakeplex

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

// The happy paths are exercised through the real client in
// internal/plex/collections_test.go and playlists_test.go; these cover what
// the fake refuses.
func TestCollectionWriteRefusals(t *testing.T) {
	fx, err := LoadFile("../../testdata/fakeplex/library.json")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(fx, Options{}))
	t.Cleanup(srv.Close)
	uri := func(machine, keys string) string {
		return url.QueryEscape("server://" + machine + "/com.plexapp.plugins.library/library/metadata/" + keys)
	}
	good := uri(fx.Server.MachineIdentifier, "2001,2002")
	create := func(q string) string { return srv.URL + "/library/collections?" + q }

	tests := []struct {
		name, method, url, token string
		want                     int
	}{
		{"create with the account token", http.MethodPost, create("type=1&smart=0&sectionId=1&title=X&uri=" + good), "fake-account-token", http.StatusUnauthorized},
		{"create without a title", http.MethodPost, create("type=1&smart=0&sectionId=1&title=&uri=" + good), "fake-server-token", http.StatusBadRequest},
		{"create a smart collection", http.MethodPost, create("type=1&smart=1&sectionId=1&title=X&uri=" + good), "fake-server-token", http.StatusBadRequest},
		{"create in a show section", http.MethodPost, create("type=1&smart=0&sectionId=2&title=X&uri=" + good), "fake-server-token", http.StatusBadRequest},
		{"create naming another server", http.MethodPost, create("type=1&smart=0&sectionId=1&title=X&uri=" + uri("other-server", "2001")), "fake-server-token", http.StatusBadRequest},
		{"create with an unknown movie", http.MethodPost, create("type=1&smart=0&sectionId=1&title=X&uri=" + uri(fx.Server.MachineIdentifier, "2001,1")), "fake-server-token", http.StatusBadRequest},
		{"add to a missing collection", http.MethodPut, srv.URL + "/library/collections/1/items?uri=" + good, "fake-server-token", http.StatusNotFound},
		{"add without a uri", http.MethodPut, srv.URL + "/library/collections/9001/items", "fake-server-token", http.StatusBadRequest},
		{"remove a non-member", http.MethodDelete, srv.URL + "/library/collections/9001/items/2001", "fake-server-token", http.StatusBadRequest},
		// Real Plex answers a PUT here with not found (issue 301).
		{"remove with a PUT", http.MethodPut, srv.URL + "/library/collections/9001/items/2002", "fake-server-token", http.StatusMethodNotAllowed},
		{"delete a movie", http.MethodDelete, srv.URL + "/library/metadata/2001", "fake-server-token", http.StatusBadRequest},
		{"delete a missing item", http.MethodDelete, srv.URL + "/library/metadata/1", "fake-server-token", http.StatusNotFound},
		{"create with a member's server token", http.MethodPost, create("type=1&smart=0&sectionId=1&title=X&uri=" + good), "fake-friend-server-token", http.StatusForbidden},
		{"delete with a member's server token", http.MethodDelete, srv.URL + "/library/collections/9001", "fake-friend-server-token", http.StatusForbidden},
		{"delete a missing collection", http.MethodDelete, srv.URL + "/library/collections/1", "fake-server-token", http.StatusNotFound},
		{"delete a movie as a collection", http.MethodDelete, srv.URL + "/library/collections/2001", "fake-server-token", http.StatusNotFound},
		// Real Plex answers the section route without deleting the collection (issue 301).
		{"delete through the section route", http.MethodDelete, srv.URL + "/library/sections/1/collection/9001", "fake-server-token", http.StatusNotFound},
		{"create an audio playlist", http.MethodPost, srv.URL + "/playlists?type=audio&smart=0&title=X&uri=" + good, "fake-server-token", http.StatusBadRequest},
		{"create a playlist with an unknown movie", http.MethodPost, srv.URL + "/playlists?type=video&smart=0&title=X&uri=" + uri(fx.Server.MachineIdentifier, "1"), "fake-server-token", http.StatusBadRequest},
		{"read another account's playlist", http.MethodGet, srv.URL + "/playlists/9101/items", "fake-friend-server-token", http.StatusNotFound},
		{"delete another account's playlist", http.MethodDelete, srv.URL + "/playlists/9102", "fake-server-token", http.StatusNotFound},
		{"list playlists with the account token", http.MethodGet, srv.URL + "/playlists", "fake-account-token", http.StatusUnauthorized},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getJSON(t, tt.method, tt.url, tt.token, tt.want, nil)
		})
	}

	var c struct {
		MediaContainer struct {
			Metadata []struct {
				Type       string `json:"type"`
				ChildCount int    `json:"childCount"`
			}
		}
	}
	getJSON(t, http.MethodGet, srv.URL+"/library/metadata/9001", "fake-server-token", http.StatusOK, &c)
	if md := c.MediaContainer.Metadata; len(md) != 1 || md[0].Type != "collection" || md[0].ChildCount != 5 {
		t.Errorf("collection 9001 after refused writes = %+v", md)
	}
}
