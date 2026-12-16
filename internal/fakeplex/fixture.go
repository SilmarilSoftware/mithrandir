package fakeplex

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
)

// Fixture is the data a Fake serves: one plex.tv account that owns one
// Plex Media Server, and optionally servers other accounts share with it.
type Fixture struct {
	User     User      `json:"user"`
	Server   Server    `json:"server"`
	Sections []Section `json:"sections"`
	// SharedServers are listed in resources as not owned. Each answers
	// /identity under /servers/{machineIdentifier}; they serve no library.
	SharedServers []Server `json:"sharedServers,omitempty"`
	// Members are other plex.tv accounts the owner shares Server with. They
	// sign in with their own token and see Server as not owned.
	Members []User `json:"members,omitempty"`
	// Media is what a scan finds on disk, by folder path: refreshing a
	// section whose location is that path adds the items it lacks.
	Media map[string][]Movie `json:"media,omitempty"`
}

// User is the plex.tv account.
type User struct {
	ID        int64  `json:"id"`
	UUID      string `json:"uuid"`
	Username  string `json:"username"`
	Title     string `json:"title"`
	Thumb     string `json:"thumb,omitempty"`
	AuthToken string `json:"authToken"`
	// ServerToken is a member's own token for Server, as plex.tv lists it
	// in their resources. Plex lets it read the library and manage the
	// member's playlists, and refuses it collection writes.
	ServerToken string `json:"serverToken,omitempty"`
	// Playlists are the account's own video playlists on Server.
	Playlists []Collection `json:"playlists,omitempty"`
	// HiddenLabels restricts a member's share, as the owner's restrictions
	// on a share do in Plex: the server never shows the member a film with
	// one of these labels, in a listing, by its key or in a collection.
	HiddenLabels []string `json:"hiddenLabels,omitempty"`
}

// hides reports whether the server keeps m from the account.
func (u User) hides(m Movie) bool {
	for _, l := range u.HiddenLabels {
		if slices.Contains(m.Labels, l) {
			return true
		}
	}
	return false
}

// Server is the Plex Media Server the account can reach.
type Server struct {
	Name              string `json:"name"`
	MachineIdentifier string `json:"machineIdentifier"`
	Version           string `json:"version"`
	AccessToken       string `json:"accessToken"`
	Owned             bool   `json:"owned"`
}

// Section is a library section.
type Section struct {
	Key         string       `json:"key"`
	Title       string       `json:"title"`
	Type        string       `json:"type"`
	Location    string       `json:"location,omitempty"`
	Movies      []Movie      `json:"movies"`
	Collections []Collection `json:"collections,omitempty"`
	// Shows are the series of a "show" section, with their seasons and
	// episodes. Mithrandir does not sync TV yet; the load test reads them.
	Shows []Show `json:"shows,omitempty"`
}

// Collection is an existing Plex collection in a section, or a playlist.
// Items are movie rating keys. AddedAt is when it was made, in Unix
// seconds. Smart marks a smart collection, whose films come from rules.
type Collection struct {
	RatingKey string   `json:"ratingKey"`
	Title     string   `json:"title"`
	Items     []string `json:"items"`
	AddedAt   int64    `json:"addedAt,omitempty"`
	Smart     bool     `json:"smart,omitempty"`
}

// Movie is one item in a movie section.
type Movie struct {
	RatingKey string   `json:"ratingKey"`
	GUID      string   `json:"guid"`
	Title     string   `json:"title"`
	Year      int      `json:"year"`
	Director  string   `json:"director,omitempty"`
	Genres    []string `json:"genres,omitempty"`
	// GUIDs are external IDs such as "imdb://tt0013442".
	GUIDs   []string `json:"guids,omitempty"`
	Cast    []string `json:"cast,omitempty"`
	Studio  string   `json:"studio,omitempty"`
	Labels  []string `json:"labels,omitempty"`
	Summary string   `json:"summary,omitempty"`
	// Thumb is the poster path, such as /library/metadata/100/thumb/1. The
	// photo transcoder serves a generated image for it.
	Thumb string `json:"thumb,omitempty"`
	// Minutes is the runtime, served as Plex's duration in milliseconds.
	// Zero leaves the duration out.
	Minutes int `json:"minutes,omitempty"`
}

// Show is one series in a show section.
type Show struct {
	RatingKey string   `json:"ratingKey"`
	GUID      string   `json:"guid"`
	Title     string   `json:"title"`
	Year      int      `json:"year"`
	Genres    []string `json:"genres,omitempty"`
	GUIDs     []string `json:"guids,omitempty"`
	Cast      []string `json:"cast,omitempty"`
	Studio    string   `json:"studio,omitempty"`
	Labels    []string `json:"labels,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Thumb     string   `json:"thumb,omitempty"`
	Seasons   []Season `json:"seasons,omitempty"`
	// SeasonCount and EpisodeCount are the show's counts when it lists no
	// seasons, so a fixture can describe a long show in one line.
	SeasonCount  int `json:"seasonCount,omitempty"`
	EpisodeCount int `json:"episodeCount,omitempty"`
}

// Season is one season of a show. Index is its number, from 1.
type Season struct {
	RatingKey string    `json:"ratingKey"`
	Index     int       `json:"index"`
	Episodes  []Episode `json:"episodes,omitempty"`
}

// Episode is one episode of a season. Index is its number in the season.
type Episode struct {
	RatingKey string   `json:"ratingKey"`
	GUID      string   `json:"guid"`
	Index     int      `json:"index"`
	Title     string   `json:"title"`
	Year      int      `json:"year,omitempty"`
	Summary   string   `json:"summary,omitempty"`
	Directors []string `json:"directors,omitempty"`
	Writers   []string `json:"writers,omitempty"`
	GUIDs     []string `json:"guids,omitempty"`
	Minutes   int      `json:"minutes,omitempty"`
}

// LoadFile reads a fixture from a JSON file.
func LoadFile(path string) (Fixture, error) {
	f, err := os.Open(path) //nolint:gosec // G304: fixture paths are named by the test or the demo
	if err != nil {
		return Fixture{}, fmt.Errorf("open fixture: %w", err)
	}
	defer func() { _ = f.Close() }()
	fx, err := Load(f)
	if err != nil {
		return Fixture{}, fmt.Errorf("%s: %w", path, err)
	}
	return fx, nil
}

// Load reads a fixture from JSON. Unknown fields are an error, so a typo in
// a fixture fails loudly.
func Load(r io.Reader) (Fixture, error) {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	var fx Fixture
	if err := dec.Decode(&fx); err != nil {
		return Fixture{}, fmt.Errorf("decode fixture: %w", err)
	}
	var errs []error
	if fx.User.AuthToken == "" {
		errs = append(errs, errors.New("user.authToken is required"))
	}
	if fx.Server.MachineIdentifier == "" {
		errs = append(errs, errors.New("server.machineIdentifier is required"))
	}
	if fx.Server.AccessToken == "" {
		errs = append(errs, errors.New("server.accessToken is required"))
	}
	for i, sh := range fx.SharedServers {
		if sh.MachineIdentifier == "" || sh.AccessToken == "" || sh.Owned {
			errs = append(errs, fmt.Errorf("sharedServers[%d] needs a machineIdentifier and an accessToken, and is not owned", i))
		}
	}
	for i, m := range fx.Members {
		if m.AuthToken == "" || m.AuthToken == fx.User.AuthToken {
			errs = append(errs, fmt.Errorf("members[%d] needs its own authToken", i))
		}
		if m.ServerToken == "" || m.ServerToken == fx.Server.AccessToken {
			errs = append(errs, fmt.Errorf("members[%d] needs its own serverToken", i))
		}
	}
	if err := errors.Join(errs...); err != nil {
		return Fixture{}, fmt.Errorf("invalid fixture: %w", err)
	}
	return fx, nil
}
