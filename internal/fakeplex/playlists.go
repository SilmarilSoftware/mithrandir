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
// entry is named by its playlistItemID, not the movie's rating key.

type playlist struct {
	ratingKey string
	owner     int64
	title     string
	items     []playlistItem
	addedAt   int64
}

type playlistItem struct {
	id  int
	key string
}

// newPlaylist makes a playlist and remembers it. The caller holds f.mu or
// is still building the Fake.
func (f *Fake) newPlaylist(ratingKey string, owner int64, title string, keys []string, addedAt int64) *playlist {
	p := &playlist{ratingKey: ratingKey, owner: owner, title: title, addedAt: addedAt}
	f.addEntries(p, keys)
	f.pls[ratingKey] = p
	f.plOrder = append(f.plOrder, ratingKey)
	return p
}

func (f *Fake) addEntries(p *playlist, keys []string) {
	for _, k := range keys {
		f.nextPLI++
		p.items = append(p.items, playlistItem{id: f.nextPLI, key: k})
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
	keys, keysOK := f.itemsFromURI(q.Get("uri"), "")
	if title == "" || q.Get("type") != "video" || q.Get("smart") == "1" || !keysOK {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	p := f.newPlaylist(strconv.Itoa(f.nextKey), u.ID, title, keys, f.now().Unix())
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
		if m, ok := f.movie(e.key); ok {
			md := movieJSON(m, true)
			md.PlaylistItemID = e.id
			items = append(items, md)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(items), "Metadata": items}})
}

func (f *Fake) addToPlaylist(w http.ResponseWriter, r *http.Request) {
	p, ok := f.ownPlaylist(w, r)
	if !ok {
		return
	}
	defer f.mu.Unlock()
	keys, ok := f.itemsFromURI(r.URL.Query().Get("uri"), "")
	if !ok {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.addEntries(p, keys)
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
