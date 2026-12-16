package fakeplex

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The PMS collection write routes, as the official PMS API reference
// documents them (see internal/plex/collections.go): create, add items,
// remove an item, and delete through the metadata route. Collections are
// mutable state, guarded by Fake.mu; movies, shows and sections never
// change. A collection holds movies in a movie section and shows in a show
// section, as in Plex.

type collection struct {
	ratingKey string
	section   string
	// subtype is the type of the items it holds: its section's type.
	subtype string
	title   string
	items   []string
	addedAt int64
	smart   bool
}

// initCollections copies the fixture's collections and playlists into the
// Fake's own state and picks the next free rating key.
func (f *Fake) initCollections() {
	f.cols = map[string]*collection{}
	highest := 0
	note := func(key string) {
		if n, err := strconv.Atoi(key); err == nil && n > highest {
			highest = n
		}
	}
	for _, s := range f.fx.Sections {
		for _, m := range s.Movies {
			note(m.RatingKey)
		}
		for _, sh := range s.Shows {
			note(sh.RatingKey)
			for _, se := range sh.Seasons {
				note(se.RatingKey)
				for _, ep := range se.Episodes {
					note(ep.RatingKey)
				}
			}
		}
		for _, c := range s.Collections {
			note(c.RatingKey)
			f.cols[c.RatingKey] = &collection{ratingKey: c.RatingKey, section: s.Key, subtype: s.Type, title: c.Title, items: slices.Clone(c.Items), addedAt: c.AddedAt, smart: c.Smart}
			f.colOrder = append(f.colOrder, c.RatingKey)
		}
	}
	f.pls = map[string]*playlist{}
	for _, u := range append([]User{f.fx.User}, f.fx.Members...) {
		for _, p := range u.Playlists {
			note(p.RatingKey)
			f.newPlaylist(p.RatingKey, u.ID, p.Title, f.entriesOf(p.Items), p.AddedAt)
		}
	}
	f.nextKey = highest + 1
}

// collectionJSON is a collection's metadata. The caller holds f.mu.
func collectionJSON(c *collection) map[string]any {
	return map[string]any{
		"ratingKey": c.ratingKey, "key": "/library/collections/" + c.ratingKey + "/children",
		"type": "collection", "subtype": c.subtype, "title": c.title, "childCount": len(c.items),
		"librarySectionID": mustAtoi(c.section), "addedAt": c.addedAt, "smart": c.smart,
	}
}

// now is the Fake's clock.
func (f *Fake) now() time.Time {
	if f.opts.Now != nil {
		return f.opts.Now()
	}
	return time.Now()
}

func writeCollection(w http.ResponseWriter, c map[string]any) {
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": 1, "Metadata": []map[string]any{c}}})
}

func mustAtoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// itemsFromURI reads a server://{machineIdentifier}/com.plexapp.plugins.library/library/metadata/{keys}
// URI and returns its keys if each is a movie or show in section, or a
// movie in any section when section is "". With episodes, a key may also be
// a show, season or episode with episodes, for a playlist.
func (f *Fake) itemsFromURI(uri, section string, episodes bool) ([]string, bool) {
	prefix := "server://" + f.fx.Server.MachineIdentifier + "/com.plexapp.plugins.library/library/metadata/"
	rest, ok := strings.CutPrefix(uri, prefix)
	if !ok || rest == "" {
		return nil, false
	}
	keys := strings.Split(rest, ",")
	for _, k := range keys {
		if !f.inSection(k, section) && (!episodes || len(f.tv.episodesOf(k)) == 0) {
			return nil, false
		}
	}
	return keys, true
}

// inSection reports whether key is a movie or show of section, or a movie
// of any section when section is "".
func (f *Fake) inSection(key, section string) bool {
	if section == "" {
		_, ok := f.movie(key)
		return ok
	}
	if _, in, ok := f.movieIn(key); ok {
		return in == section
	}
	ref, ok := f.tv.byKey[key]
	return ok && ref.season < 0 && ref.section == section
}

// collectionTypes is the type number a collection create names for the
// items of a section of each type.
var collectionTypes = map[string]string{"movie": "1", "show": plexTypeShow}

func (f *Fake) createCollection(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	q := r.URL.Query()
	section := q.Get("sectionId")
	s, ok := f.section(section)
	title := strings.TrimSpace(q.Get("title"))
	items, itemsOK := f.itemsFromURI(q.Get("uri"), section, false)
	if !ok || collectionTypes[s.Type] == "" || q.Get("type") != collectionTypes[s.Type] || title == "" || q.Get("smart") == "1" || !itemsOK {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	c := &collection{ratingKey: strconv.Itoa(f.nextKey), section: section, subtype: s.Type, title: title, addedAt: f.now().Unix()}
	f.nextKey++
	for _, k := range items {
		if !slices.Contains(c.items, k) {
			c.items = append(c.items, k)
		}
	}
	f.cols[c.ratingKey] = c
	f.colOrder = append(f.colOrder, c.ratingKey)
	out := collectionJSON(c)
	f.mu.Unlock()
	writeCollection(w, out)
}

func (f *Fake) addToCollection(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.cols[r.PathValue("id")]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	items, ok := f.itemsFromURI(r.URL.Query().Get("uri"), c.section, false)
	if !ok {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	for _, k := range items {
		if !slices.Contains(c.items, k) {
			c.items = append(c.items, k)
		}
	}
	writeCollection(w, collectionJSON(c))
}

// removeFromCollection removes one item. Real Plex answers a PUT on this
// path with not found, so the fake takes only DELETE.
func (f *Fake) removeFromCollection(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.cols[r.PathValue("id")]
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	i := slices.Index(c.items, r.PathValue("item"))
	if i < 0 {
		// Plex answers 400 when the item is not in the collection.
		http.Error(w, "item not found", http.StatusBadRequest)
		return
	}
	c.items = slices.Delete(c.items, i, i+1)
	writeCollection(w, collectionJSON(c))
}

// deleteMetadata deletes a collection. Real Plex would delete a movie or a
// show and its files through the same route; the fake refuses, so a client
// that sends such a key here fails loudly.
func (f *Fake) deleteMetadata(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	id := r.PathValue("id")
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.cols[id]; !ok {
		if _, isMovie := f.movie(id); isMovie {
			http.Error(w, "fakeplex refuses to delete a movie", http.StatusBadRequest)
			return
		}
		if _, isTV := f.tv.byKey[id]; isTV {
			http.Error(w, "fakeplex refuses to delete a show", http.StatusBadRequest)
			return
		}
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	delete(f.cols, id)
	f.colOrder = slices.DeleteFunc(f.colOrder, func(k string) bool { return k == id })
	w.WriteHeader(http.StatusOK)
}

// deleteCollection is the collection-only delete route. Real Plex also
// answers DELETE /library/sections/{key}/collection/{id} without deleting
// the collection, so the fake has no such route.
func (f *Fake) deleteCollection(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	id := r.PathValue("id")
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.cols[id]; !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	delete(f.cols, id)
	f.colOrder = slices.DeleteFunc(f.colOrder, func(k string) bool { return k == id })
	w.WriteHeader(http.StatusOK)
}
