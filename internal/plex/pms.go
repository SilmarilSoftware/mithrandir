package plex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrNotFound means the server has no such section, item or collection.
var ErrNotFound = errors.New("plex: not found")

// ServerIdentity is what /identity reports. Check MachineIdentifier against
// the server plex.tv advertised before trusting an endpoint.
type ServerIdentity struct {
	MachineIdentifier string
	Version           string
}

// Section is a library section.
type Section struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// Movie is one movie with its external IDs, cast and crew. A show section
// lists its shows in the same shape: a show has no directors, its studio is
// its network, and it counts its seasons and episodes.
type Movie struct {
	RatingKey string
	GUID      string
	Title     string
	Year      int
	// ExternalIDs are GUIDs such as "imdb://tt0013442" and "tmdb://653".
	ExternalIDs []string
	Directors   []string
	Genres      []string
	Cast        []string
	// Studio and Summary are empty when Plex has none. Labels are the
	// movie's Plex labels.
	Studio  string
	Summary string
	Labels  []string
	// Thumb is the poster's path on the server, such as
	// /library/metadata/100/thumb/1700000000, or empty.
	Thumb string
	// Duration is the movie's runtime, or zero when Plex has none.
	Duration time.Duration
	// Seasons and Episodes count a show's seasons and episodes. Both are
	// zero for a movie.
	Seasons, Episodes int
}

// MoviePage is one page of a section's movies, or of a show section's
// shows.
type MoviePage struct {
	Movies []Movie
	Offset int
	Total  int
}

// Collection is an existing collection in a section. AddedAt is zero when
// Plex does not say when it was made.
type Collection struct {
	RatingKey  string
	Title      string
	Subtype    string
	ChildCount int
	AddedAt    time.Time
	// Smart is true for a smart collection, whose films come from rules.
	Smart bool
}

// PMSClient reads and writes one Plex Media Server with one server token.
// Collection writes are in collections.go and playlists in playlists.go.
type PMSClient struct {
	base  *url.URL
	token string
	id    Identity
	hc    *http.Client
}

// NewPMSClient returns a client for the server at baseURL. A nil hc dials
// through a default Guard, so Plex-advertised URIs cannot reach internal
// addresses.
func NewPMSClient(baseURL, token string, id Identity, hc *http.Client) (*PMSClient, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, errors.New("plex server URL: invalid")
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("plex server URL must be an absolute http or https URL")
	}
	if hc == nil {
		hc = NewGuardedHTTPClient(&Guard{})
	}
	return &PMSClient{base: u, token: token, id: id, hc: hc}, nil
}

type tagJSON struct {
	Tag string `json:"tag"`
}

type metadataJSON struct {
	RatingKey  string                `json:"ratingKey"`
	GUID       string                `json:"guid"`
	Type       string                `json:"type"`
	Subtype    string                `json:"subtype"`
	Title      string                `json:"title"`
	Year       int                   `json:"year"`
	Studio     string                `json:"studio"`
	Summary    string                `json:"summary"`
	Thumb      string                `json:"thumb"`
	Duration   int64                 `json:"duration"`
	ChildCount int                   `json:"childCount"`
	AddedAt    int64                 `json:"addedAt"`
	Guids      []struct{ ID string } `json:"Guid"`
	Director   []tagJSON             `json:"Director"`
	Genre      []tagJSON             `json:"Genre"`
	Role       []tagJSON             `json:"Role"`
	Label      []tagJSON             `json:"Label"`
	// LibrarySectionID is the section of an item or collection.
	LibrarySectionID int `json:"librarySectionID"`
	// Collections and playlists.
	Smart flexBool `json:"smart"`
	// Playlists, and the episodes of a show.
	LeafCount      int    `json:"leafCount"`
	PlaylistType   string `json:"playlistType"`
	PlaylistItemID int64  `json:"playlistItemID"`
	// An episode's show.
	GrandparentRatingKey string `json:"grandparentRatingKey"`
	GrandparentTitle     string `json:"grandparentTitle"`
}

// flexBool reads a Plex flag sent as true or false, 1 or 0, or a string
// of either.
type flexBool bool

func (b *flexBool) UnmarshalJSON(data []byte) error {
	switch strings.Trim(string(data), `"`) {
	case "true", "1":
		*b = true
	case "false", "0", "", "null":
		*b = false
	default:
		return fmt.Errorf("plex: %s is not a flag", data)
	}
	return nil
}

// addedAt is when Plex made the item, or zero when it does not say.
func (m metadataJSON) addedAt() time.Time {
	if m.AddedAt <= 0 {
		return time.Time{}
	}
	return time.Unix(m.AddedAt, 0).UTC()
}

func (m metadataJSON) collection() Collection {
	return Collection{RatingKey: m.RatingKey, Title: m.Title, Subtype: m.Subtype, ChildCount: m.ChildCount, AddedAt: m.addedAt(), Smart: bool(m.Smart)}
}

func tags(in []tagJSON) []string {
	out := make([]string, 0, len(in))
	for _, t := range in {
		out = append(out, t.Tag)
	}
	return out
}

func (m metadataJSON) movie() Movie {
	ids := make([]string, 0, len(m.Guids))
	for _, g := range m.Guids {
		ids = append(ids, g.ID)
	}
	out := Movie{
		RatingKey: m.RatingKey, GUID: m.GUID, Title: m.Title, Year: m.Year,
		ExternalIDs: ids, Directors: tags(m.Director), Genres: tags(m.Genre), Cast: tags(m.Role),
		Studio: m.Studio, Summary: m.Summary, Labels: tags(m.Label), Thumb: m.Thumb,
		Duration: time.Duration(max(0, m.Duration)) * time.Millisecond,
	}
	if m.Type == "show" {
		out.Seasons, out.Episodes = max(0, m.ChildCount), max(0, m.LeafCount)
	}
	return out
}

type containerJSON struct {
	MediaContainer struct {
		Size              int            `json:"size"`
		TotalSize         *int           `json:"totalSize"`
		Offset            int            `json:"offset"`
		MachineIdentifier string         `json:"machineIdentifier"`
		Version           string         `json:"version"`
		Directory         []Section      `json:"Directory"`
		Metadata          []metadataJSON `json:"Metadata"`
	} `json:"MediaContainer"`
}

// keyPath builds a path from a numeric section or rating key, so a key from
// elsewhere can never change the route.
func keyPath(op, prefix, key, suffix string) (string, error) {
	if key == "" || strings.Trim(key, "0123456789") != "" {
		return "", fmt.Errorf("plex %s: key %q is not numeric", op, key)
	}
	return prefix + key + suffix, nil
}

func (c *PMSClient) get(ctx context.Context, op, path string, q url.Values) (containerJSON, error) {
	var out containerJSON
	err := doJSON(ctx, c.hc, c.base, c.id, op, http.MethodGet, path, q, c.token, &out)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return out, fmt.Errorf("plex %s: %w", op, ErrNotFound)
	}
	return out, err
}

// Identity reports the server's machine identifier and version.
func (c *PMSClient) Identity(ctx context.Context) (ServerIdentity, error) {
	out, err := c.get(ctx, "identity", "/identity", nil)
	if err != nil {
		return ServerIdentity{}, err
	}
	mc := out.MediaContainer
	if mc.MachineIdentifier == "" {
		return ServerIdentity{}, errors.New("plex identity: no machine identifier")
	}
	return ServerIdentity{MachineIdentifier: mc.MachineIdentifier, Version: mc.Version}, nil
}

// Sections lists the server's library sections.
func (c *PMSClient) Sections(ctx context.Context) ([]Section, error) {
	out, err := c.get(ctx, "sections", "/library/sections", nil)
	if err != nil {
		return nil, err
	}
	return append([]Section{}, out.MediaContainer.Directory...), nil
}

// The PMS metadata type numbers of the items Mithrandir reads.
const (
	movieType = "1"
	showType  = "2"
)

// Movies returns up to size movies of a section from offset start, with
// external IDs, cast and crew, studio, labels and summary in the page.
func (c *PMSClient) Movies(ctx context.Context, sectionKey string, start, size int) (MoviePage, error) {
	return c.page(ctx, "movies", movieType, sectionKey, start, size)
}

// Shows returns up to size shows of a show section from offset start, with
// the same details in the page as Movies, plus each show's season and
// episode counts. It never reads seasons or episodes.
func (c *PMSClient) Shows(ctx context.Context, sectionKey string, start, size int) (MoviePage, error) {
	return c.page(ctx, "shows", showType, sectionKey, start, size)
}

// page reads one page of a section's items of the given type. Operation
// listContent: GET /library/sections/{sectionId}/all?type=.
func (c *PMSClient) page(ctx context.Context, op, typ, sectionKey string, start, size int) (MoviePage, error) {
	if start < 0 || size <= 0 {
		return MoviePage{}, fmt.Errorf("plex %s: bad page start %d size %d", op, start, size)
	}
	q := url.Values{
		"type":                   {typ},
		"includeGuids":           {"1"},
		"X-Plex-Container-Start": {strconv.Itoa(start)},
		"X-Plex-Container-Size":  {strconv.Itoa(size)},
	}
	path, err := keyPath(op, "/library/sections/", sectionKey, "/all")
	if err != nil {
		return MoviePage{}, err
	}
	out, err := c.get(ctx, op, path, q)
	if err != nil {
		return MoviePage{}, err
	}
	mc := out.MediaContainer
	page := MoviePage{Offset: mc.Offset, Movies: make([]Movie, 0, len(mc.Metadata))}
	for _, m := range mc.Metadata {
		page.Movies = append(page.Movies, m.movie())
	}
	if mc.TotalSize == nil {
		return MoviePage{}, fmt.Errorf("plex %s: answer has no totalSize", op)
	}
	page.Total = *mc.TotalSize
	return page, nil
}

// AllMovies reads every movie of a section, size at a time.
func (c *PMSClient) AllMovies(ctx context.Context, sectionKey string, size int) ([]Movie, error) {
	var all []Movie
	for {
		page, err := c.Movies(ctx, sectionKey, len(all), size)
		if err != nil {
			return nil, err
		}
		all = append(all, page.Movies...)
		if len(page.Movies) == 0 || len(all) >= page.Total {
			return all, nil
		}
	}
}

// Item returns one movie's or show's metadata.
func (c *PMSClient) Item(ctx context.Context, ratingKey string) (Movie, error) {
	path, err := keyPath("item", "/library/metadata/", ratingKey, "")
	if err != nil {
		return Movie{}, err
	}
	out, err := c.get(ctx, "item", path, nil)
	if err != nil {
		return Movie{}, err
	}
	if len(out.MediaContainer.Metadata) == 0 {
		return Movie{}, fmt.Errorf("plex item: %w", ErrNotFound)
	}
	return out.MediaContainer.Metadata[0].movie(), nil
}

// Collections lists a section's existing collections.
func (c *PMSClient) Collections(ctx context.Context, sectionKey string) ([]Collection, error) {
	path, err := keyPath("collections", "/library/sections/", sectionKey, "/collections")
	if err != nil {
		return nil, err
	}
	out, err := c.get(ctx, "collections", path, nil)
	if err != nil {
		return nil, err
	}
	cols := make([]Collection, 0, len(out.MediaContainer.Metadata))
	for _, m := range out.MediaContainer.Metadata {
		cols = append(cols, m.collection())
	}
	return cols, nil
}

// CollectionItems lists the movies, or shows, in a collection.
func (c *PMSClient) CollectionItems(ctx context.Context, ratingKey string) ([]Movie, error) {
	path, err := keyPath("collection items", "/library/collections/", ratingKey, "/children")
	if err != nil {
		return nil, err
	}
	out, err := c.get(ctx, "collection items", path, nil)
	if err != nil {
		return nil, err
	}
	movies := make([]Movie, 0, len(out.MediaContainer.Metadata))
	for _, m := range out.MediaContainer.Metadata {
		movies = append(movies, m.movie())
	}
	return movies, nil
}
