package plex

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

func collectionKeys(t *testing.T, c *PMSClient, key string) []string {
	t.Helper()
	items, err := c.CollectionItems(context.Background(), key)
	if err != nil {
		t.Fatalf("CollectionItems(%s): %v", key, err)
	}
	keys := make([]string, 0, len(items))
	for _, m := range items {
		keys = append(keys, m.RatingKey)
	}
	return keys
}

func TestPMSCollectionWrites(t *testing.T) {
	ctx := context.Background()
	c, fake, fx, _ := newPMS(t, "fake-server-token")
	uri := "server://" + fx.Server.MachineIdentifier + "/com.plexapp.plugins.library/library/metadata/"

	col, err := c.CreateCollection(ctx, "1", "movie", "Ada & Friends", []string{"2001", "2002"})
	if err != nil {
		t.Fatalf("CreateCollection: %v", err)
	}
	if !numeric(col.RatingKey) || col.Title != "Ada & Friends" || col.Subtype != "movie" || col.ChildCount != 2 {
		t.Errorf("CreateCollection() = %+v", col)
	}
	cols, err := c.Collections(ctx, "1")
	if err != nil || !slices.Contains(cols, col) {
		t.Errorf("Collections() = %+v, %v; want it to list %+v", cols, err, col)
	}

	if err := c.AddToCollection(ctx, col.RatingKey, []string{"2002", "2003"}); err != nil {
		t.Fatalf("AddToCollection: %v", err)
	}
	if got := collectionKeys(t, c, col.RatingKey); !slices.Equal(got, []string{"2001", "2002", "2003"}) {
		t.Errorf("items after add = %v", got)
	}
	if err := c.RemoveFromCollection(ctx, col.RatingKey, "2001"); err != nil {
		t.Fatalf("RemoveFromCollection: %v", err)
	}
	if got := collectionKeys(t, c, col.RatingKey); !slices.Equal(got, []string{"2002", "2003"}) {
		t.Errorf("items after remove = %v", got)
	}
	if err := c.RemoveFromCollection(ctx, col.RatingKey, "2001"); !errors.Is(err, ErrNotFound) {
		t.Errorf("RemoveFromCollection(not a member) error = %v; want ErrNotFound", err)
	}
	if err := c.DeleteCollection(ctx, col.RatingKey); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	if _, err := c.CollectionItems(ctx, col.RatingKey); !errors.Is(err, ErrNotFound) {
		t.Errorf("CollectionItems(deleted) error = %v; want ErrNotFound", err)
	}

	type call struct{ route, path, query string }
	var got []call
	for _, w := range fake.Writes() {
		got = append(got, call{w.Route, w.Path, w.Query.Encode()})
	}
	k := col.RatingKey
	want := []call{
		{"POST /library/collections", "/library/collections", "sectionId=1&smart=0&title=Ada+%26+Friends&type=1&uri=" + url.QueryEscape(uri+"2001,2002")},
		{"PUT /library/collections/{id}/items", "/library/collections/" + k + "/items", "uri=" + url.QueryEscape(uri+"2002,2003")},
		{"DELETE /library/collections/{id}/items/{item}", "/library/collections/" + k + "/items/2001", ""},
		{"DELETE /library/collections/{id}/items/{item}", "/library/collections/" + k + "/items/2001", ""},
		{"DELETE /library/collections/{id}", "/library/collections/" + k, ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("writes =\n%v\nwant\n%v", got, want)
	}
}

// A collection in a show section is created with the show type and holds
// shows; Plex refuses movies in it.
func TestPMSShowCollectionWrites(t *testing.T) {
	ctx := context.Background()
	c, fake, fx, _ := newPMS(t, "fake-server-token")
	uri := "server://" + fx.Server.MachineIdentifier + "/com.plexapp.plugins.library/library/metadata/"

	col, err := c.CreateCollection(ctx, "2", "show", "Harbor Shows", []string{"3000", "3020"})
	if err != nil {
		t.Fatalf("CreateCollection(show): %v", err)
	}
	if col.Subtype != "show" || col.ChildCount != 2 {
		t.Errorf("CreateCollection(show) = %+v", col)
	}
	if got := collectionKeys(t, c, col.RatingKey); !slices.Equal(got, []string{"3000", "3020"}) {
		t.Errorf("items = %v", got)
	}
	if err := c.AddToCollection(ctx, col.RatingKey, []string{"3010"}); err != nil {
		t.Fatalf("AddToCollection(show): %v", err)
	}
	if err := c.DeleteCollection(ctx, "3000"); !errors.Is(err, ErrNotCollection) {
		t.Errorf("DeleteCollection(show) error = %v; want ErrNotCollection", err)
	}
	if err := c.DeleteCollection(ctx, col.RatingKey); err != nil {
		t.Fatalf("DeleteCollection: %v", err)
	}
	w := fake.Writes()
	if len(w) == 0 || w[0].Query.Encode() != "sectionId=2&smart=0&title=Harbor+Shows&type=2&uri="+url.QueryEscape(uri+"3000,3020") {
		t.Errorf("first write = %+v; want a create with type 2", w)
	}

	for name, call := range map[string]func() error{
		"a movie in a show section": func() error {
			_, err := c.CreateCollection(ctx, "2", "show", "Mixed", []string{"3000", "2001"})
			return err
		},
		"a show in a movie section": func() error {
			_, err := c.CreateCollection(ctx, "1", "movie", "Mixed", []string{"3000"})
			return err
		},
		"the movie type in a show section": func() error {
			_, err := c.CreateCollection(ctx, "2", "movie", "Wrong type", []string{"3000"})
			return err
		},
	} {
		if err := call(); err == nil {
			t.Errorf("%s: nil error", name)
		}
	}
	before := len(fake.Writes())
	if _, err := c.CreateCollection(ctx, "3", "artist", "Albums", []string{"3000"}); err == nil {
		t.Error("CreateCollection(artist section) = nil error")
	}
	if len(fake.Writes()) != before {
		t.Error("a collection in a section of an unknown type reached Plex")
	}
}

func TestPMSCollectionWriteRefusals(t *testing.T) {
	ctx := context.Background()
	c, fake, _, _ := newPMS(t, "fake-server-token")

	tests := []struct {
		name string
		call func() error
		want error
	}{
		{"create with no items", func() error { _, err := c.CreateCollection(ctx, "1", "movie", "Empty", nil); return err }, nil},
		{"create with a blank title", func() error { _, err := c.CreateCollection(ctx, "1", "movie", " ", []string{"2001"}); return err }, nil},
		{"create in a bad section key", func() error { _, err := c.CreateCollection(ctx, "1/../2", "movie", "X", []string{"2001"}); return err }, nil},
		{"add a bad item key", func() error { return c.AddToCollection(ctx, "9001", []string{"2001,2002"}) }, nil},
		{"remove from a bad key", func() error { return c.RemoveFromCollection(ctx, "9001?x=1", "2001") }, nil},
		{"delete a movie", func() error { return c.DeleteCollection(ctx, "2001") }, ErrNotCollection},
		{"delete a missing item", func() error { return c.DeleteCollection(ctx, "999999") }, ErrNotFound},
		{"add to a missing collection", func() error { return c.AddToCollection(ctx, "999999", []string{"2001"}) }, ErrNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Errorf("error = %v; want %v", err, tt.want)
			}
		})
	}
	// Only the call on a missing collection reached a write route.
	if w := fake.Writes(); len(w) != 1 || w[0].Path != "/library/collections/999999/items" {
		t.Errorf("Writes() = %+v; want only the add to the missing collection", w)
	}
	if got := collectionKeys(t, c, "9001"); len(got) != 5 {
		t.Errorf("collection 9001 has %d items after refused writes, want 5", len(got))
	}
}

func TestPMSCollectionWriteFailures(t *testing.T) {
	tests := []struct {
		failure fakeplex.Failure
		want    error
	}{
		{fakeplex.Unauthorized, ErrUnauthorized},
		{fakeplex.Unavailable, ErrUnavailable},
	}
	for _, tt := range tests {
		c, fake, _, _ := newPMS(t, "fake-server-token")
		fake.Fail("PUT /library/collections/{id}/items", tt.failure)
		if err := c.AddToCollection(context.Background(), "9001", []string{"2001"}); !errors.Is(err, tt.want) {
			t.Errorf("failure %d: error = %v; want %v", tt.failure, err, tt.want)
		}
		if got := collectionKeys(t, c, "9001"); slices.Contains(got, "2001") {
			t.Errorf("failure %d: the refused add changed the collection: %v", tt.failure, got)
		}
	}

	t.Run("timeout after the write", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		fx, err := fakeplex.LoadFile(libraryFixture)
		if err != nil {
			t.Fatal(err)
		}
		// Cancel as soon as the write is recorded, the way a client timeout
		// would, without waiting on the wall clock.
		fake := fakeplex.New(fx, fakeplex.Options{OnWrite: func(fakeplex.Request) { cancel() }})
		c := newPMSFor(t, fake, "fake-server-token")
		fake.Fail("POST /library/collections", fakeplex.TimeoutAfterWrite)

		if _, err := c.CreateCollection(ctx, "1", "movie", "Lost answer", []string{"2001"}); !errors.Is(err, context.Canceled) {
			t.Fatalf("CreateCollection error = %v; want context.Canceled", err)
		}
		// The server did the write even though the client never heard back.
		cols, err := c.Collections(context.Background(), "1")
		if err != nil || len(cols) != 3 || cols[2].Title != "Lost answer" {
			t.Errorf("Collections() = %+v, %v; want the new collection listed", cols, err)
		}
	})
}
