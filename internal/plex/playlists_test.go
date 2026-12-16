package plex

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
)

const friendServerToken = "fake-friend-server-token"

func playlistKeys(t *testing.T, c *PMSClient, key string) (movies, entries []string) {
	t.Helper()
	items, err := c.PlaylistItems(context.Background(), key)
	if err != nil {
		t.Fatalf("PlaylistItems(%s): %v", key, err)
	}
	for _, it := range items {
		movies = append(movies, it.Item.RatingKey)
		entries = append(entries, it.PlaylistItemID)
	}
	return movies, entries
}

func TestPMSPlaylistWrites(t *testing.T) {
	ctx := context.Background()
	c, fake, fx, _ := newPMS(t, "fake-server-token")
	uri := "server://" + fx.Server.MachineIdentifier + "/com.plexapp.plugins.library/library/metadata/"

	pls, err := c.Playlists(ctx)
	if want := []Playlist{{RatingKey: "9101", Title: "Owner Picks", LeafCount: 2}}; err != nil || !slices.Equal(pls, want) {
		t.Fatalf("Playlists() = %+v, %v; want %+v", pls, err, want)
	}
	if got, _ := playlistKeys(t, c, "9101"); !slices.Equal(got, []string{"2001", "2002"}) {
		t.Errorf("fixture playlist items = %v", got)
	}

	pl, err := c.CreatePlaylist(ctx, "Late & Loud", []string{"2003", "2004"})
	if err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	if !numeric(pl.RatingKey) || pl.Title != "Late & Loud" || pl.Smart || pl.LeafCount != 2 {
		t.Errorf("CreatePlaylist() = %+v", pl)
	}
	k := pl.RatingKey
	if err := c.AddToPlaylist(ctx, k, []string{"2003"}); err != nil {
		t.Fatalf("AddToPlaylist: %v", err)
	}
	movies, entries := playlistKeys(t, c, k)
	if !slices.Equal(movies, []string{"2003", "2004", "2003"}) {
		t.Fatalf("items after add = %v; want the repeat kept", movies)
	}
	if err := c.RemoveFromPlaylist(ctx, k, entries[0]); err != nil {
		t.Fatalf("RemoveFromPlaylist: %v", err)
	}
	if got, _ := playlistKeys(t, c, k); !slices.Equal(got, []string{"2004", "2003"}) {
		t.Errorf("items after remove = %v; want only the first entry gone", got)
	}
	if err := c.RemoveFromPlaylist(ctx, k, entries[0]); !errors.Is(err, ErrNotFound) {
		t.Errorf("RemoveFromPlaylist(gone entry) error = %v; want ErrNotFound", err)
	}
	if err := c.DeletePlaylist(ctx, k); err != nil {
		t.Fatalf("DeletePlaylist: %v", err)
	}
	if _, err := c.PlaylistItems(ctx, k); !errors.Is(err, ErrNotFound) {
		t.Errorf("PlaylistItems(deleted) error = %v; want ErrNotFound", err)
	}

	type call struct{ route, path, query string }
	var got []call
	for _, w := range fake.Writes() {
		got = append(got, call{w.Route, w.Path, w.Query.Encode()})
	}
	want := []call{
		{"POST /playlists", "/playlists", "smart=0&title=Late+%26+Loud&type=video&uri=" + url.QueryEscape(uri+"2003,2004")},
		{"PUT /playlists/{id}/items", "/playlists/" + k + "/items", "uri=" + url.QueryEscape(uri+"2003")},
		{"DELETE /playlists/{id}/items/{item}", "/playlists/" + k + "/items/" + entries[0], ""},
		{"DELETE /playlists/{id}/items/{item}", "/playlists/" + k + "/items/" + entries[0], ""},
		{"DELETE /playlists/{id}", "/playlists/" + k, ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("writes =\n%v\nwant\n%v", got, want)
	}
}

// A shared user's server token reads the library and manages that user's
// own playlists, never the owner's, and Plex refuses it collection writes.
func TestPMSSharedUser(t *testing.T) {
	ctx := context.Background()
	owner, fake, _, _ := newPMS(t, "fake-server-token")
	friend := newPMSFor(t, fake, friendServerToken)

	if _, err := friend.Item(ctx, "2001"); err != nil {
		t.Errorf("friend Item: %v", err)
	}
	pls, err := friend.Playlists(ctx)
	if want := []Playlist{{RatingKey: "9102", Title: "Friend Night", LeafCount: 1}}; err != nil || !slices.Equal(pls, want) {
		t.Errorf("friend Playlists() = %+v, %v; want only their own %+v", pls, err, want)
	}
	if _, err := friend.PlaylistItems(ctx, "9101"); !errors.Is(err, ErrNotFound) {
		t.Errorf("friend PlaylistItems(owner's) error = %v; want ErrNotFound", err)
	}
	if err := friend.DeletePlaylist(ctx, "9101"); !errors.Is(err, ErrNotFound) {
		t.Errorf("friend DeletePlaylist(owner's) error = %v; want ErrNotFound", err)
	}
	pl, err := friend.CreatePlaylist(ctx, "Mine", []string{"2005"})
	if err != nil {
		t.Fatalf("friend CreatePlaylist: %v", err)
	}
	if ownerPls, _ := owner.Playlists(ctx); slices.ContainsFunc(ownerPls, func(p Playlist) bool { return p.RatingKey == pl.RatingKey }) {
		t.Errorf("owner Playlists() = %+v; lists the friend's playlist", ownerPls)
	}

	refused := map[string]func() error{
		"create": func() error { _, err := friend.CreateCollection(ctx, "1", "movie", "X", []string{"2001"}); return err },
		"add":    func() error { return friend.AddToCollection(ctx, "9001", []string{"2001"}) },
		"remove": func() error { return friend.RemoveFromCollection(ctx, "9001", "2004") },
		"delete": func() error { return friend.DeleteCollection(ctx, "9001") },
	}
	for name, call := range refused {
		if err := call(); !errors.Is(err, ErrServerOwnerRequired) {
			t.Errorf("friend collection %s error = %v; want ErrServerOwnerRequired", name, err)
		}
	}
	if got := collectionKeys(t, owner, "9001"); len(got) != 5 {
		t.Errorf("collection 9001 has %d items after refused writes, want 5", len(got))
	}
}

func TestPMSPlaylistWriteRefusals(t *testing.T) {
	ctx := context.Background()
	c, fake, _, _ := newPMS(t, "fake-server-token")

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"create with no items", func() error { _, err := c.CreatePlaylist(ctx, "Empty", nil); return err }, nil},
		{"create with a blank title", func() error { _, err := c.CreatePlaylist(ctx, " ", []string{"2001"}); return err }, nil},
		{"add a bad item key", func() error { return c.AddToPlaylist(ctx, "9101", []string{"2001,2002"}) }, nil},
		{"remove a bad entry id", func() error { return c.RemoveFromPlaylist(ctx, "9101", "1/../2") }, nil},
		{"delete a bad key", func() error { return c.DeletePlaylist(ctx, "9101?x=1") }, nil},
		{"delete a movie", func() error { return c.DeletePlaylist(ctx, "2001") }, ErrNotFound},
		{"delete a collection", func() error { return c.DeletePlaylist(ctx, "9001") }, ErrNotFound},
		{"add to a missing playlist", func() error { return c.AddToPlaylist(ctx, "999999", []string{"2001"}) }, ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Errorf("error = %v; want %v", err, tt.want)
			}
		})
	}
	if w := fake.Writes(); len(w) != 1 || w[0].Path != "/playlists/999999/items" {
		t.Errorf("Writes() = %+v; want only the add to the missing playlist", w)
	}
	if got, _ := playlistKeys(t, c, "9101"); len(got) != 2 {
		t.Errorf("playlist 9101 has %d items after refused writes, want 2", len(got))
	}
}

// A server that answers the playlist read with something else (here a
// movie) never gets the delete.
func TestDeletePlaylistReadsFirst(t *testing.T) {
	deleted := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted = true
		}
		_, _ = w.Write([]byte(`{"MediaContainer":{"Metadata":[{"ratingKey":"2001","type":"movie","title":"A Movie"}]}}`))
	}))
	t.Cleanup(srv.Close)
	c, err := NewPMSClient(srv.URL, "t", testIdentity, NewGuardedHTTPClient(&Guard{AllowLoopback: true}))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeletePlaylist(context.Background(), "2001"); !errors.Is(err, ErrNotPlaylist) || deleted {
		t.Errorf("DeletePlaylist(movie) error = %v, deleted = %v; want ErrNotPlaylist and no delete", err, deleted)
	}
}

func TestFlexBool(t *testing.T) {
	for in, want := range map[string]bool{`true`: true, `1`: true, `"1"`: true, `false`: false, `0`: false, `null`: false} {
		var b flexBool
		if err := b.UnmarshalJSON([]byte(in)); err != nil || bool(b) != want {
			t.Errorf("flexBool(%s) = %v, %v; want %v", in, b, err, want)
		}
	}
	var b flexBool
	if err := b.UnmarshalJSON([]byte(`"yes"`)); err == nil {
		t.Error(`flexBool("yes") succeeded`)
	}
}

// A show in a playlist is every one of its episodes, and each entry names
// the show it is from, so a playlist of shows reads back as those shows.
func TestPMSPlaylistOfShowsHoldsTheirEpisodes(t *testing.T) {
	ctx := context.Background()
	c, _, _, _ := newPMS(t, "fake-server-token")
	// 3000 lists one season of two episodes; 3010 only counts its 154.
	pl, err := c.CreatePlaylist(ctx, "Binge", []string{"3000", "2001"})
	if err != nil {
		t.Fatalf("CreatePlaylist: %v", err)
	}
	if err := c.AddToPlaylist(ctx, pl.RatingKey, []string{"3010"}); err != nil {
		t.Fatalf("AddToPlaylist: %v", err)
	}
	items, err := c.PlaylistItems(ctx, pl.RatingKey)
	if err != nil {
		t.Fatalf("PlaylistItems: %v", err)
	}
	counts := map[string]int{}
	var order []string
	for _, it := range items {
		if counts[it.Item.RatingKey] == 0 {
			order = append(order, it.Item.RatingKey)
		}
		counts[it.Item.RatingKey]++
	}
	if !slices.Equal(order, []string{"3000", "2001", "3010"}) || counts["3000"] != 2 || counts["2001"] != 1 || counts["3010"] != 154 {
		t.Fatalf("playlist plays %v with %v entries each; want Harbor Patrol's 2 episodes, the film, then Night Shift's 154", order, counts)
	}
	if items[0].Item.Title != "Harbor Patrol" {
		t.Errorf("an episode's entry plays %q; want its show, Harbor Patrol", items[0].Item.Title)
	}
	all, err := c.Playlists(ctx)
	if i := slices.IndexFunc(all, func(p Playlist) bool { return p.RatingKey == pl.RatingKey }); err != nil || i < 0 || all[i].LeafCount != 157 {
		t.Errorf("Playlists() = %+v, %v; want Binge with 157 entries", all, err)
	}
}
