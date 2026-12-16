package fakeplex

import (
	"net/http"
	"slices"
	"strconv"
)

// The Plex Media Server read routes: paged movies, single items, and
// collections with their items. They follow the PMS JSON shapes,
// where every answer is wrapped in a MediaContainer.

type tag struct {
	Tag string `json:"tag"`
}

type guid struct {
	ID string `json:"id"`
}

type metadataJSON struct {
	RatingKey string `json:"ratingKey"`
	Key       string `json:"key"`
	GUID      string `json:"guid"`
	Type      string `json:"type"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	Studio    string `json:"studio,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Thumb     string `json:"thumb,omitempty"`
	Duration  int    `json:"duration,omitempty"`
	Guids     []guid `json:"Guid,omitempty"`
	Director  []tag  `json:"Director,omitempty"`
	Genre     []tag  `json:"Genre,omitempty"`
	Role      []tag  `json:"Role,omitempty"`
	Label     []tag  `json:"Label,omitempty"`
	// PlaylistItemID names the entry when the movie is listed in a playlist.
	PlaylistItemID int `json:"playlistItemID,omitempty"`
	// LibrarySectionID is set on a single item's answer, as Plex does.
	LibrarySectionID int `json:"librarySectionID,omitempty"`

	// TV fields: a season or episode names its parents, and Index is its
	// number. A show counts its seasons (ChildCount) and episodes
	// (LeafCount).
	Index                int    `json:"index,omitempty"`
	ParentIndex          int    `json:"parentIndex,omitempty"`
	ParentRatingKey      string `json:"parentRatingKey,omitempty"`
	ParentTitle          string `json:"parentTitle,omitempty"`
	GrandparentRatingKey string `json:"grandparentRatingKey,omitempty"`
	GrandparentTitle     string `json:"grandparentTitle,omitempty"`
	ChildCount           int    `json:"childCount,omitempty"`
	LeafCount            int    `json:"leafCount,omitempty"`
	Writer               []tag  `json:"Writer,omitempty"`
}

func movieJSON(m Movie, withGUIDs bool) metadataJSON {
	out := metadataJSON{
		RatingKey: m.RatingKey, Key: "/library/metadata/" + m.RatingKey,
		GUID: m.GUID, Type: "movie", Title: m.Title, Year: m.Year,
		Studio: m.Studio, Summary: m.Summary, Thumb: m.Thumb, Duration: m.Minutes * 60_000,
	}
	if m.Director != "" {
		out.Director = []tag{{m.Director}}
	}
	for _, g := range m.Genres {
		out.Genre = append(out.Genre, tag{g})
	}
	for _, c := range m.Cast {
		out.Role = append(out.Role, tag{c})
	}
	for _, l := range m.Labels {
		out.Label = append(out.Label, tag{l})
	}
	if withGUIDs {
		for _, g := range m.GUIDs {
			out.Guids = append(out.Guids, guid{g})
		}
	}
	return out
}

func (f *Fake) section(key string) (Section, bool) {
	f.secMu.RLock()
	defer f.secMu.RUnlock()
	for _, s := range f.fx.Sections {
		if s.Key == key {
			return s, true
		}
	}
	return Section{}, false
}

func (f *Fake) movie(ratingKey string) (Movie, bool) {
	m, _, ok := f.movieIn(ratingKey)
	return m, ok
}

// movieIn is movie with the key of the section that holds it.
func (f *Fake) movieIn(ratingKey string) (Movie, string, bool) {
	f.secMu.RLock()
	if f.keys != nil {
		defer f.secMu.RUnlock()
		return f.lookupMovie(ratingKey)
	}
	f.secMu.RUnlock()
	f.secMu.Lock()
	defer f.secMu.Unlock()
	if f.keys == nil {
		f.keys = map[string][2]int{}
		for si, s := range f.fx.Sections {
			for mi, m := range s.Movies {
				f.keys[m.RatingKey] = [2]int{si, mi}
			}
		}
	}
	return f.lookupMovie(ratingKey)
}

// lookupMovie finds a movie in the rating key index. The caller holds
// secMu and has built the index.
func (f *Fake) lookupMovie(ratingKey string) (Movie, string, bool) {
	at, ok := f.keys[ratingKey]
	if !ok {
		return Movie{}, "", false
	}
	s := f.fx.Sections[at[0]]
	return s.Movies[at[1]], s.Key, true
}

// containerParam reads a paging value from the query or, as Plex also
// accepts, the header of the same name.
func containerParam(r *http.Request, name string) (int, bool) {
	v := r.URL.Query().Get(name)
	if v == "" {
		v = r.Header.Get(name)
	}
	n, err := strconv.Atoi(v)
	return n, err == nil && n >= 0
}

func (f *Fake) movies(w http.ResponseWriter, r *http.Request) {
	u, ok := f.reader(w, r)
	if !ok {
		return
	}
	f.tickScan(r.PathValue("key"))
	s, ok := f.section(r.PathValue("key"))
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if s.Type == "show" && len(s.Shows) > 0 {
		// A section filled by a scan (cmd/plexseed) has no shows: it lists
		// what the scan found, as before.
		f.showSectionItems(w, r, s)
		return
	}
	movies := s.Movies
	if len(u.HiddenLabels) > 0 {
		// A restricted share: the listing and its total leave out what the
		// account may not see.
		movies = slices.DeleteFunc(slices.Clone(movies), u.hides)
	}
	total := len(movies)
	start, _ := containerParam(r, "X-Plex-Container-Start")
	start = min(start, total)
	end := total
	if size, ok := containerParam(r, "X-Plex-Container-Size"); ok {
		end = min(start+size, total)
	}
	if start > 0 && f.failing("GET /library/sections/{key}/all", EndPagingEarly) {
		end = start
	}
	withGUIDs := r.URL.Query().Get("includeGuids") == "1"
	items := make([]metadataJSON, 0, end-start)
	for _, m := range movies[start:end] {
		items = append(items, movieJSON(m, withGUIDs))
	}
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
		"size": len(items), "totalSize": total, "offset": start, "Metadata": items,
	}})
}

func (f *Fake) item(w http.ResponseWriter, r *http.Request) {
	u, ok := f.reader(w, r)
	if !ok {
		return
	}
	if m, section, ok := f.movieIn(r.PathValue("id")); ok {
		if u.hides(m) {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		md := movieJSON(m, true)
		md.LibrarySectionID, _ = strconv.Atoi(section)
		writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
			"size": 1, "Metadata": []metadataJSON{md},
		}})
		return
	}
	if ref, ok := f.tv.byKey[r.PathValue("id")]; ok {
		md := ref.metadata(true)
		md.LibrarySectionID = mustAtoi(ref.section)
		writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
			"size": 1, "Metadata": []metadataJSON{md},
		}})
		return
	}
	f.mu.Lock()
	c, ok := f.cols[r.PathValue("id")]
	var out map[string]any
	if ok {
		out = collectionJSON(c)
	}
	f.mu.Unlock()
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	writeCollection(w, out)
}

func (f *Fake) collections(w http.ResponseWriter, r *http.Request) {
	if _, ok := f.reader(w, r); !ok {
		return
	}
	key := r.PathValue("key")
	if _, ok := f.section(key); !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	f.mu.Lock()
	items := []map[string]any{}
	for _, k := range f.colOrder {
		if c := f.cols[k]; c.section == key {
			items = append(items, collectionJSON(c))
		}
	}
	f.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(items), "Metadata": items}})
}

func (f *Fake) collectionItems(w http.ResponseWriter, r *http.Request) {
	u, ok := f.reader(w, r)
	if !ok {
		return
	}
	f.mu.Lock()
	c, ok := f.cols[r.PathValue("id")]
	var keys []string
	if ok {
		keys = slices.Clone(c.items)
	}
	f.mu.Unlock()
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	items := make([]metadataJSON, 0, len(keys))
	for _, key := range keys {
		if m, ok := f.movie(key); ok && !u.hides(m) {
			items = append(items, movieJSON(m, true))
		} else if ref, ok := f.tv.byKey[key]; ok && ref.season < 0 {
			items = append(items, ref.metadata(true))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{"size": len(items), "Metadata": items}})
}
