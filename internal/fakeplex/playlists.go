package fakeplex

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// The PMS playlist routes (see internal/plex/playlists.go). Every account,
// the owner or a member, sees and changes only its own video playlists,
// chosen by the server token it sends; another account's playlist is 404,
// as Plex answers. A playlist can hold the same movie more than once, so an
// entry is named by its playlistItemID, not the movie's rating key. As in
// Plex, a playlist holds movies and episodes: adding a show or a season adds
// its episodes in order.

type playlist struct {
	ratingKey string
	owner     int64
	title     string
	items     []playlistItem
	addedAt   int64
}

// playlistItem is one entry: a movie, or an episode, which ep names.
type playlistItem struct {
	id  int
	key string
	ep  *tvEpisode
}

// tvEpisode is an episode in a playlist. ref is a fixture episode, or for a
// show that lists only counts, the show, with n the episode's place in it.
type tvEpisode struct {
	ref tvRef
	n   int
}

// newPlaylist makes a playlist and remembers it. The caller holds f.mu or
// is still building the Fake.
func (f *Fake) newPlaylist(ratingKey string, owner int64, title string, entries []playlistItem, addedAt int64) *playlist {
	p := &playlist{ratingKey: ratingKey, owner: owner, title: title, addedAt: addedAt}
	f.addEntries(p, entries)
	f.pls[ratingKey] = p
	f.plOrder = append(f.plOrder, ratingKey)
	return p
}

// addEntries appends entries to p, each with a new playlistItemID.
func (f *Fake) addEntries(p *playlist, entries []playlistItem) {
	for _, e := range entries {
		f.nextPLI++
		e.id = f.nextPLI
		p.items = append(p.items, e)
	}
}

// playlistEntries are the entries a playlist uri adds, in order: each
// movie, and the episodes of each show, season or episode. ok is false when
// the uri is not this server's or names anything else.
func (f *Fake) playlistEntries(uri string) ([]playlistItem, bool) {
	keys, ok := f.itemsFromURI(uri, "", true)
	if !ok {
		return nil, false
	}
	return f.entriesOf(keys), true
}

// entriesOf are the entries of movie and TV keys: each movie, and the
// episodes of each show, season or episode.
func (f *Fake) entriesOf(keys []string) []playlistItem {
	var out []playlistItem
	for _, k := range keys {
		if _, ok := f.movie(k); ok {
			out = append(out, playlistItem{key: k})
			continue
		}
		for _, ep := range f.tv.episodesOf(k) {
			out = append(out, playlistItem{key: ep.key(), ep: &ep})
		}
	}
	return out
}

// episodesOf lists the episodes a show, season or episode key stands for,
// in order. A show that lists only counts stands for EpisodeCount episodes
// with made-up keys.
func (ix tvIndex) episodesOf(key string) []tvEpisode {
	ref, ok := ix.byKey[key]
	if !ok {
		return nil
	}
	var out []tvEpisode
	switch {
	case ref.episode >= 0:
		out = append(out, tvEpisode{ref: ref})
	case ref.season >= 0:
		for ei := range ref.show.Seasons[ref.season].Episodes {
			out = append(out, tvEpisode{ref: tvRef{show: ref.show, season: ref.season, episode: ei, section: ref.section}})
		}
	case len(ref.show.Seasons) == 0:
		for n := range ref.show.EpisodeCount {
			out = append(out, tvEpisode{ref: ref, n: n + 1})
		}
	default:
		for si, se := range ref.show.Seasons {
			for ei := range se.Episodes {
				out = append(out, tvEpisode{ref: tvRef{show: ref.show, season: si, episode: ei, section: ref.section}})
			}
		}
	}
	return out
}

// key is the episode's rating key, made up from its show's for a show
// that lists only counts.
func (ep tvEpisode) key() string {
	if ep.n > 0 {
		return ep.ref.show.RatingKey + "." + strconv.Itoa(ep.n)
	}
	return ep.ref.show.Seasons[ep.ref.season].Episodes[ep.ref.episode].RatingKey
}

// metadata renders the episode as a playlist lists it, with its show.
func (ep tvEpisode) metadata() metadataJSON {
	if ep.n == 0 {
		return ep.ref.metadata(true)
	}
	sh := ep.ref.show
	return metadataJSON{
		RatingKey: ep.key(), Key: "/library/metadata/" + ep.key(), Type: "episode",
		Title: "Episode " + strconv.Itoa(ep.n), Index: ep.n, GrandparentRatingKey: sh.RatingKey, GrandparentTitle: sh.Title, Thumb: sh.Thumb,
	}
}

func playlistJSON(p *playlist) map[string]any {
	return map[string]any{
		"ratingKey": p.ratingKey, "key": "/playlists/" + p.ratingKey + "/items", "type": "playlist",
		"title": p.title, "playlistType": "video", "smart": false, "leafCount": len(p.items), "addedAt": p.addedAt,
	}
}

// ownPlaylist returns the caller's playlist named in the path, answering
// 401 or 404 when there is none. On success the caller holds f.mu.
func (f *Fake) ownPlaylist(w http.ResponseWriter, r *http.Request) (*playlist, bool) {
	u, ok := f.reader(w, r)
	if !ok {
		return nil, false
	}
	f.mu.Lock()
	p, ok := f.pls[r.PathValue("id")]
	if !ok || p.owner != u.ID {
		f.mu.Unlock()
		http.Error(w, "not found", http.StatusNotFound)
		return nil, false
	}
	return p, true
}

func (f *Fake) playlists(w http.ResponseWriter, r *http.Request) {
	u, ok := f.reader(w, r)
	if !ok {
		return
	}
	items := []map[string]any{}
	videoOK := slices.Contains([]string{"", "video"}, r.URL.Query().Get("playlistType"))
	f.mu.Lock()
	for _, k := range f.plOrder {
		if p := f.pls[k]; p.owner == u.ID && videoOK {
			items = append(items, playlistJSON(p))
		}
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(items), "Metadata": items}})
}

func (f *Fake) playlist(w http.ResponseWriter, r *http.Request) {
	p, ok := f.ownPlaylist(w, r)
	if !ok {
		return
	}
	out := playlistJSON(p)
	f.mu.Unlock()
	writeCollection(w, out)
}

func (f *Fake) createPlaylist(w http.ResponseWriter, r *http.Request) {
	u, ok := f.reader(w, r)
	if !ok {
		return
	}
	q := r.URL.Query()
	title := strings.TrimSpace(q.Get("title"))
	entries, entriesOK := f.playlistEntries(q.Get("uri"))
	if title == "" || q.Get("type") != "video" || q.Get("smart") == "1" || !entriesOK {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	p := f.newPlaylist(strconv.Itoa(f.nextKey), u.ID, title, entries, f.now().Unix())
	f.nextKey++
	out := playlistJSON(p)
	f.mu.Unlock()
	writeCollection(w, out)
}

func (f *Fake) playlistItems(w http.ResponseWriter, r *http.Request) {
	p, ok := f.ownPlaylist(w, r)
	if !ok {
		return
	}
	entries := slices.Clone(p.items)
	f.mu.Unlock()
	items := make([]metadataJSON, 0, len(entries))
	for _, e := range entries {
		var md metadataJSON
		if e.ep != nil {
			md = e.ep.metadata()
		} else if m, ok := f.movie(e.key); ok {
			md = movieJSON(m, true)
		} else {
			continue
		}
		md.PlaylistItemID = e.id
		items = append(items, md)
	}
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(items), "Metadata": items}})
}

func (f *Fake) addToPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := f.ownPlaylist(w, r)
	if !ok {
		return
	}
	defer f.mu.Unlock()
	entries, ok := f.playlistEntries(r.URL.Query().Get("uri"))
	if !ok {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.addEntries(p, entries)
	writeCollection(w, playlistJSON(p))
}

func (f *Fake) removeFromPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := f.ownPlaylist(w, r)
	if !ok {
		return
	}
	defer f.mu.Unlock()
	i := slices.IndexFunc(p.items, func(e playlistItem) bool { return strconv.Itoa(e.id) == r.PathValue("item") })
	if i < 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	p.items = slices.Delete(p.items, i, i+1)
	writeCollection(w, playlistJSON(p))
}

func (f *Fake) deletePlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := f.ownPlaylist(w, r)
	if !ok {
		return
	}
	defer f.mu.Unlock()
	delete(f.pls, p.ratingKey)
	f.plOrder = slices.DeleteFunc(f.plOrder, func(k string) bool { return k == p.ratingKey })
	w.WriteHeader(http.StatusOK)
}
