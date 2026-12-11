package fakeplex

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
)

// The PMS library admin routes the seeder uses (cmd/plexseed): create a
// section and scan it. Real Plex takes the same query parameters
// python-plexapi sends: name, type, agent, scanner, language and location.

// sectionKinds are the agent and scanner Plex needs for each section type.
// cmd/plexseed keeps its own copy on purpose: the fake checks what a client
// sends and must not share the client's constants.
var sectionKinds = map[string]struct{ agent, scanner string }{
	"movie": {"tv.plex.agents.movie", "Plex Movie"},
	"show":  {"tv.plex.agents.series", "Plex TV Series"},
}

func (f *Fake) createSection(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("name"))
	kind, ok := sectionKinds[q.Get("type")]
	if name == "" || !ok || q.Get("agent") != kind.agent || q.Get("scanner") != kind.scanner ||
		q.Get("language") == "" || !strings.HasPrefix(q.Get("location"), "/") {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	f.secMu.Lock()
	defer f.secMu.Unlock()
	highest := 0
	for _, s := range f.fx.Sections {
		if s.Title == name {
			// Plex would allow it, but a seeder creating a section twice is a bug.
			http.Error(w, "fakeplex: section exists", http.StatusBadRequest)
			return
		}
		highest = max(highest, mustAtoi(s.Key))
	}
	s := Section{Key: strconv.Itoa(highest + 1), Title: name, Type: q.Get("type"), Location: q.Get("location")}
	f.fx.Sections = append(f.fx.Sections, s)
	f.keys = nil
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
		"size": 1, "Directory": []map[string]any{{"key": s.Key, "title": s.Title, "type": s.Type}},
	}})
}

// refreshSection starts a scan: after Options.ScanDelay listings of the
// section, it holds every item Fixture.Media has for its location.
func (f *Fake) refreshSection(w http.ResponseWriter, r *http.Request) {
	if !f.owner(w, r) {
		return
	}
	key := r.PathValue("key")
	if _, ok := f.section(key); !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	if f.opts.ScanDelay == 0 {
		f.scan(key)
	} else {
		f.secMu.Lock()
		f.scans[key] = f.opts.ScanDelay
		f.secMu.Unlock()
	}
	w.WriteHeader(http.StatusOK)
}

// tickScan counts one listing of a section and finishes its scan when the
// delay has passed.
func (f *Fake) tickScan(key string) {
	f.secMu.Lock()
	left, ok := f.scans[key]
	if ok {
		left--
		f.scans[key] = left
		if left <= 0 {
			delete(f.scans, key)
		}
	}
	f.secMu.Unlock()
	if ok && left <= 0 {
		f.scan(key)
	}
}

// scan adds the section's missing media, matched by title, with new rating
// keys. Nothing is ever removed.
func (f *Fake) scan(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.secMu.Lock()
	defer f.secMu.Unlock()
	i := slices.IndexFunc(f.fx.Sections, func(s Section) bool { return s.Key == key })
	if i < 0 {
		return
	}
	s := &f.fx.Sections[i]
	movies := slices.Clip(s.Movies)
	for _, m := range f.fx.Media[s.Location] {
		if slices.ContainsFunc(movies, func(have Movie) bool { return have.Title == m.Title }) {
			continue
		}
		m.RatingKey = strconv.Itoa(f.nextKey)
		f.nextKey++
		movies = append(movies, m)
	}
	s.Movies = movies
	f.keys = nil
}
