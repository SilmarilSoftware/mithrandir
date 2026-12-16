package plex

import (
	"context"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
)

const libraryFixture = "../../testdata/fakeplex/library.json"

func newPMS(t *testing.T, token string) (*PMSClient, *fakeplex.Fake, fakeplex.Fixture, string) {
	t.Helper()
	fx, err := fakeplex.LoadFile(libraryFixture)
	if err != nil {
		t.Fatalf("LoadFile: %v", err)
	}
	fake := fakeplex.New(fx, fakeplex.Options{})
	c := newPMSFor(t, fake, token)
	return c, fake, fx, c.base.String()
}

// newPMSFor serves fake and returns a client for it.
func newPMSFor(t *testing.T, fake *fakeplex.Fake, token string) *PMSClient {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	hc := NewGuardedHTTPClient(&Guard{AllowLoopback: true})
	c, err := NewPMSClient(srv.URL, token, testIdentity, hc)
	if err != nil {
		t.Fatalf("NewPMSClient: %v", err)
	}
	return c
}

func TestPMSReads(t *testing.T) {
	ctx := context.Background()
	c, _, fx, _ := newPMS(t, "fake-server-token")

	id, err := c.Identity(ctx)
	if err != nil || id.MachineIdentifier != fx.Server.MachineIdentifier || id.Version != fx.Server.Version {
		t.Errorf("Identity() = %+v, %v", id, err)
	}

	sections, err := c.Sections(ctx)
	if err != nil || len(sections) != 2 || sections[0] != (Section{Key: "1", Title: "Movies", Type: "movie"}) {
		t.Errorf("Sections() = %+v, %v", sections, err)
	}

	m, err := c.Item(ctx, "2005")
	want := Movie{
		RatingKey: "2005", GUID: "plex://movie/fake-2005", Title: fx.Sections[0].Movies[5].Title, Year: fx.Sections[0].Movies[5].Year,
		ExternalIDs: []string{"imdb://tt9002005", "tmdb://92005"}, Directors: []string{"Ada Fixture"},
		Genres: fx.Sections[0].Movies[5].Genres, Cast: fx.Sections[0].Movies[5].Cast, Studio: "Northlight Films",
		Duration: 75 * time.Minute,
	}
	if err != nil || !movieEqual(m, want) {
		t.Errorf("Item() = %+v, %v; want %+v", m, err, want)
	}
	m, err = c.Item(ctx, "2010")
	if err != nil || m.Studio != "Harbor Pictures" || m.Summary != "A fixture summary of The Golden Harbor." ||
		!slices.Equal(m.Labels, []string{"Favorites", "Restored"}) {
		t.Errorf("Item(2010) studio, labels, summary = %q, %q, %q, %v", m.Studio, m.Labels, m.Summary, err)
	}

	cols, err := c.Collections(ctx, "1")
	if err != nil || len(cols) != 2 || cols[0] != (Collection{RatingKey: "9001", Title: "Westerns", Subtype: "movie", ChildCount: 5}) {
		t.Errorf("Collections() = %+v, %v", cols, err)
	}
	if cols[1].Smart {
		t.Errorf("Collections()[1] = %+v, want a regular collection", cols[1])
	}
	items, err := c.CollectionItems(ctx, "9002")
	if err != nil || len(items) != 3 || items[2].RatingKey != "2120" || len(items[2].ExternalIDs) != 2 {
		t.Errorf("CollectionItems() = %+v, %v", items, err)
	}
}

// A show section's listing gives each show's details and counts in the
// page, with no seasons or episodes read.
func TestPMSShows(t *testing.T) {
	ctx := context.Background()
	c, _, _, _ := newPMS(t, "fake-server-token")

	page, err := c.Shows(ctx, "2", 0, 2)
	if err != nil {
		t.Fatalf("Shows: %v", err)
	}
	want := Movie{
		RatingKey: "3000", GUID: "plex://show/fake-3000", Title: "Harbor Patrol", Year: 1990,
		ExternalIDs: []string{"imdb://tt9003000", "tvdb://93000"}, Directors: []string{},
		Genres: []string{"Drama", "Crime"}, Cast: []string{"Fay Actor", "Ivo Support"}, Studio: "Fixture Network",
		Summary: "A fixture summary of Harbor Patrol.", Labels: []string{"Comfort"},
	}
	if page.Offset != 0 || page.Total != 3 || len(page.Movies) != 2 || !movieEqual(page.Movies[0], want) {
		t.Fatalf("Shows(page 1) = offset %d total %d %+v; want %+v first", page.Offset, page.Total, page.Movies, want)
	}
	// Counts come from the listing: listed seasons, or the show's own counts.
	if got := page.Movies[0]; got.Seasons != 1 || got.Episodes != 2 {
		t.Errorf("Harbor Patrol counts = %d seasons, %d episodes; want 1, 2", got.Seasons, got.Episodes)
	}
	if got := page.Movies[1]; got.Seasons != 7 || got.Episodes != 154 || got.Title != "Harbor Patrol: Night Shift" {
		t.Errorf("second show = %+v; want Night Shift with 7 seasons, 154 episodes", got)
	}
	last, err := c.Shows(ctx, "2", 2, 2)
	if err != nil || len(last.Movies) != 1 || last.Movies[0].RatingKey != "3020" {
		t.Errorf("Shows(page 2) = %+v, %v", last, err)
	}
	if _, err := c.Shows(ctx, "2", -1, 2); err == nil {
		t.Error("Shows(start -1) = nil error")
	}
	if _, err := c.Shows(ctx, "2/../1", 0, 2); err == nil {
		t.Error("Shows(bad key) = nil error")
	}

	m, err := c.Item(ctx, "3010")
	if err != nil || m.Seasons != 7 || m.Episodes != 154 || m.Studio != "Fixture Network" {
		t.Errorf("Item(show) = %+v, %v", m, err)
	}
	// A movie never counts seasons, though a collection's childCount is in
	// the same field.
	if m, err := c.Item(ctx, "2005"); err != nil || m.Seasons != 0 || m.Episodes != 0 {
		t.Errorf("Item(movie) counts = %d, %d, %v", m.Seasons, m.Episodes, err)
	}
	cols, err := c.Collections(ctx, "2")
	if err != nil || len(cols) != 1 || cols[0] != (Collection{RatingKey: "9003", Title: "Fixture Network Shows", Subtype: "show", ChildCount: 2}) {
		t.Errorf("Collections(shows) = %+v, %v", cols, err)
	}
	items, err := c.CollectionItems(ctx, "9003")
	if err != nil || len(items) != 2 || items[1].RatingKey != "3010" || items[1].Seasons != 7 {
		t.Errorf("CollectionItems(shows) = %+v, %v", items, err)
	}
}

func TestPMSCollectionsReadTheSmartFlag(t *testing.T) {
	fx, err := fakeplex.LoadFile(libraryFixture)
	if err != nil {
		t.Fatal(err)
	}
	fx.Sections[0].Collections[1].Smart = true
	c := newPMSFor(t, fakeplex.New(fx, fakeplex.Options{}), "fake-server-token")
	cols, err := c.Collections(context.Background(), "1")
	if err != nil || len(cols) != 2 || cols[0].Smart || !cols[1].Smart {
		t.Errorf("Collections() = %+v, %v, want only the second smart", cols, err)
	}
}

func movieEqual(a, b Movie) bool {
	return a.RatingKey == b.RatingKey && a.GUID == b.GUID && a.Title == b.Title && a.Year == b.Year &&
		slices.Equal(a.ExternalIDs, b.ExternalIDs) && slices.Equal(a.Directors, b.Directors) &&
		slices.Equal(a.Genres, b.Genres) && slices.Equal(a.Cast, b.Cast) &&
		a.Studio == b.Studio && a.Summary == b.Summary && slices.Equal(a.Labels, b.Labels) && a.Duration == b.Duration
}

func TestPMSPaging(t *testing.T) {
	ctx := context.Background()
	c, _, fx, _ := newPMS(t, "fake-server-token")
	movies := fx.Sections[0].Movies
	if len(movies) < 120 {
		t.Fatalf("fixture has %d movies, want at least 120 to exercise paging", len(movies))
	}

	page, err := c.Movies(ctx, "1", 50, 50)
	if err != nil {
		t.Fatalf("Movies: %v", err)
	}
	if page.Offset != 50 || page.Total != len(movies) || len(page.Movies) != 50 || page.Movies[0].RatingKey != movies[50].RatingKey {
		t.Errorf("page = offset %d total %d len %d", page.Offset, page.Total, len(page.Movies))
	}
	if got := page.Movies[0]; len(got.ExternalIDs) == 0 || len(got.Cast) == 0 || len(got.Directors) == 0 {
		t.Errorf("page movie lacks GUIDs, cast or crew: %+v", got)
	}

	last, err := c.Movies(ctx, "1", 100, 50)
	if err != nil || len(last.Movies) != len(movies)-100 {
		t.Errorf("last page = %d movies, %v; want %d", len(last.Movies), err, len(movies)-100)
	}

	for _, size := range []int{1, 7, 50, 500} {
		all, err := c.AllMovies(ctx, "1", size)
		if err != nil || len(all) != len(movies) {
			t.Fatalf("AllMovies(size %d) = %d movies, %v", size, len(all), err)
		}
		for i := range all {
			if all[i].RatingKey != movies[i].RatingKey {
				t.Fatalf("AllMovies(size %d)[%d] = %s, want %s", size, i, all[i].RatingKey, movies[i].RatingKey)
			}
		}
	}

	if _, err := c.Movies(ctx, "1", 0, 0); err == nil {
		t.Error("Movies with size 0 succeeded")
	}
	if _, err := c.Movies(ctx, "1", -1, 10); err == nil {
		t.Error("Movies with a negative start succeeded")
	}
}

func TestPMSFailures(t *testing.T) {
	ctx := context.Background()

	t.Run("bad token", func(t *testing.T) {
		c, _, _, _ := newPMS(t, "wrong-token")
		_, err := c.Sections(ctx)
		if !errors.Is(err, ErrUnauthorized) || strings.Contains(err.Error(), "wrong-token") {
			t.Errorf("err = %v, want ErrUnauthorized without the token", err)
		}
	})
	t.Run("unavailable", func(t *testing.T) {
		c, fake, _, _ := newPMS(t, "fake-server-token")
		fake.Fail("GET /library/sections/{key}/all", fakeplex.Unavailable)
		if _, err := c.AllMovies(ctx, "1", 50); !errors.Is(err, ErrUnavailable) {
			t.Errorf("err = %v, want ErrUnavailable", err)
		}
	})
	t.Run("not found", func(t *testing.T) {
		c, _, _, _ := newPMS(t, "fake-server-token")
		if _, err := c.Item(ctx, "999999"); !errors.Is(err, ErrNotFound) {
			t.Errorf("Item err = %v, want ErrNotFound", err)
		}
		if _, err := c.Collections(ctx, "42"); !errors.Is(err, ErrNotFound) {
			t.Errorf("Collections err = %v, want ErrNotFound", err)
		}
		if _, err := c.CollectionItems(ctx, "42"); !errors.Is(err, ErrNotFound) {
			t.Errorf("CollectionItems err = %v, want ErrNotFound", err)
		}
	})
	t.Run("keys must be numeric", func(t *testing.T) {
		c, _, _, _ := newPMS(t, "fake-server-token")
		for _, key := range []string{"", "..", "1/../../identity", "1?x=y"} {
			if _, err := c.Item(ctx, key); err == nil || errors.Is(err, ErrNotFound) {
				t.Errorf("Item(%q) err = %v, want a key error", key, err)
			}
			if _, err := c.Movies(ctx, key, 0, 10); err == nil {
				t.Errorf("Movies(%q) succeeded", key)
			}
		}
	})
	t.Run("default client blocks loopback", func(t *testing.T) {
		_, _, _, url := newPMS(t, "fake-server-token")
		c, err := NewPMSClient(url, "fake-server-token", testIdentity, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Identity(ctx); !errors.Is(err, ErrBlockedAddress) {
			t.Errorf("err = %v, want ErrBlockedAddress", err)
		}
	})
	t.Run("bad base URL", func(t *testing.T) {
		for _, raw := range []string{"", "plex.local", "ftp://x", "https://", "://bad"} {
			if _, err := NewPMSClient(raw, "t", testIdentity, nil); err == nil {
				t.Errorf("NewPMSClient(%q) succeeded", raw)
			}
		}
	})
}
