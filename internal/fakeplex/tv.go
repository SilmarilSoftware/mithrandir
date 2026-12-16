package fakeplex

import (
	"net/http"
	"strconv"
)

// The PMS routes for show sections, in the shapes Plex serves them: a
// section lists its shows, or with type=3 its seasons and type=4 its
// episodes, flattened in show order; /library/metadata/{id}/children lists a
// show's seasons or a season's episodes, and allLeaves a show's episodes.
// Mithrandir reads shows only; the load test reads episodes too, to size
// an episode sync.

// Plex's metadata type numbers for the type parameter of a section listing.
const (
	plexTypeShow    = "2"
	plexTypeSeason  = "3"
	plexTypeEpisode = "4"
)

// tvRef places one show, season or episode in its section. season and
// episode are -1 when the ref is above them.
type tvRef struct {
	show            *Show
	season, episode int
	section         string
}

// tvIndex finds shows, seasons and episodes by rating key, and lists each
// show section's seasons and episodes in order. Shows never change after
// New, so it is built once.
type tvIndex struct {
	byKey    map[string]tvRef
	seasons  map[string][]tvRef
	episodes map[string][]tvRef
}

func buildTV(sections []Section) tvIndex {
	ix := tvIndex{byKey: map[string]tvRef{}, seasons: map[string][]tvRef{}, episodes: map[string][]tvRef{}}
	for _, sec := range sections {
		for i := range sec.Shows {
			sh := &sec.Shows[i]
			ix.byKey[sh.RatingKey] = tvRef{show: sh, season: -1, episode: -1, section: sec.Key}
			for si, se := range sh.Seasons {
				ref := tvRef{show: sh, season: si, episode: -1, section: sec.Key}
				ix.byKey[se.RatingKey] = ref
				ix.seasons[sec.Key] = append(ix.seasons[sec.Key], ref)
				for ei, ep := range se.Episodes {
					ref := tvRef{show: sh, season: si, episode: ei, section: sec.Key}
					ix.byKey[ep.RatingKey] = ref
					ix.episodes[sec.Key] = append(ix.episodes[sec.Key], ref)
				}
			}
		}
	}
	return ix
}

// metadata renders the show, season or episode the ref names.
func (ref tvRef) metadata(withGUIDs bool) metadataJSON {
	sh := ref.show
	if ref.season < 0 {
		out := metadataJSON{
			RatingKey: sh.RatingKey, Key: "/library/metadata/" + sh.RatingKey + "/children",
			GUID: sh.GUID, Type: "show", Title: sh.Title, Year: sh.Year,
			Studio: sh.Studio, Summary: sh.Summary, Thumb: sh.Thumb, ChildCount: len(sh.Seasons),
		}
		for _, se := range sh.Seasons {
			out.LeafCount += len(se.Episodes)
		}
		if len(sh.Seasons) == 0 {
			out.ChildCount, out.LeafCount = sh.SeasonCount, sh.EpisodeCount
		}
		for _, g := range sh.Genres {
			out.Genre = append(out.Genre, tag{g})
		}
		for _, c := range sh.Cast {
			out.Role = append(out.Role, tag{c})
		}
		for _, l := range sh.Labels {
			out.Label = append(out.Label, tag{l})
		}
		if withGUIDs {
			out.Guids = guids(sh.GUIDs)
		}
		return out
	}
	se := sh.Seasons[ref.season]
	if ref.episode < 0 {
		return metadataJSON{
			RatingKey: se.RatingKey, Key: "/library/metadata/" + se.RatingKey + "/children",
			Type: "season", Title: "Season " + strconv.Itoa(se.Index), Index: se.Index,
			ParentRatingKey: sh.RatingKey, ParentTitle: sh.Title, Thumb: sh.Thumb, LeafCount: len(se.Episodes),
		}
	}
	ep := se.Episodes[ref.episode]
	out := metadataJSON{
		RatingKey: ep.RatingKey, Key: "/library/metadata/" + ep.RatingKey,
		GUID: ep.GUID, Type: "episode", Title: ep.Title, Year: ep.Year, Summary: ep.Summary,
		Index: ep.Index, ParentIndex: se.Index, ParentRatingKey: se.RatingKey, ParentTitle: "Season " + strconv.Itoa(se.Index),
		GrandparentRatingKey: sh.RatingKey, GrandparentTitle: sh.Title, Thumb: sh.Thumb, Duration: ep.Minutes * 60_000,
	}
	for _, d := range ep.Directors {
		out.Director = append(out.Director, tag{d})
	}
	for _, w := range ep.Writers {
		out.Writer = append(out.Writer, tag{w})
	}
	if withGUIDs {
		out.Guids = guids(ep.GUIDs)
	}
	return out
}

func guids(ids []string) []guid {
	out := make([]guid, 0, len(ids))
	for _, g := range ids {
		out = append(out, guid{g})
	}
	return out
}

// showSectionItems answers a show section's listing: shows by default,
// seasons for type=3 and episodes for type=4, one page of them.
func (f *Fake) showSectionItems(w http.ResponseWriter, r *http.Request, s Section) {
	var refs []tvRef
	switch r.URL.Query().Get("type") {
	case "", plexTypeShow:
		refs = make([]tvRef, len(s.Shows))
		for i := range s.Shows {
			refs[i] = f.tv.byKey[s.Shows[i].RatingKey]
		}
	case plexTypeSeason:
		refs = f.tv.seasons[s.Key]
	case plexTypeEpisode:
		refs = f.tv.episodes[s.Key]
	default:
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	writePage(w, r, refs)
}

// tvChildren answers /library/metadata/{id}/children: a show's seasons or a
// season's episodes.
func (f *Fake) tvChildren(w http.ResponseWriter, r *http.Request) {
	if _, ok := f.reader(w, r); !ok {
		return
	}
	ref, ok := f.tv.byKey[r.PathValue("id")]
	if !ok || ref.episode >= 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var refs []tvRef
	if ref.season < 0 {
		for si := range ref.show.Seasons {
			refs = append(refs, tvRef{show: ref.show, season: si, episode: -1, section: ref.section})
		}
	} else {
		for ei := range ref.show.Seasons[ref.season].Episodes {
			refs = append(refs, tvRef{show: ref.show, season: ref.season, episode: ei, section: ref.section})
		}
	}
	writePage(w, r, refs)
}

// tvLeaves answers /library/metadata/{id}/allLeaves: every episode of a show.
func (f *Fake) tvLeaves(w http.ResponseWriter, r *http.Request) {
	if _, ok := f.reader(w, r); !ok {
		return
	}
	ref, ok := f.tv.byKey[r.PathValue("id")]
	if !ok || ref.season >= 0 {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	var refs []tvRef
	for si, se := range ref.show.Seasons {
		for ei := range se.Episodes {
			refs = append(refs, tvRef{show: ref.show, season: si, episode: ei, section: ref.section})
		}
	}
	writePage(w, r, refs)
}

// writePage writes the page of refs the request's container start and size
// ask for.
func writePage(w http.ResponseWriter, r *http.Request, refs []tvRef) {
	total := len(refs)
	start, _ := containerParam(r, "X-Plex-Container-Start")
	start = min(start, total)
	end := total
	if size, ok := containerParam(r, "X-Plex-Container-Size"); ok {
		end = min(start+size, total)
	}
	withGUIDs := r.URL.Query().Get("includeGuids") == "1"
	items := make([]metadataJSON, 0, end-start)
	for _, ref := range refs[start:end] {
		md := ref.metadata(withGUIDs)
		md.LibrarySectionID = mustAtoi(ref.section)
		items = append(items, md)
	}
	writeJSON(w, http.StatusOK, map[string]any{"MediaContainer": map[string]any{
		"size": len(items), "totalSize": total, "offset": start, "Metadata": items,
	}})
}
