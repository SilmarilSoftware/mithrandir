package fakeplex

import (
	"bytes"
	"image/png"
	"net/http"
	"strconv"
)

// maxPhotoSide bounds a generated poster, so a request cannot make the fake
// allocate a huge image.
const maxPhotoSide = 2000

// transcodePhoto serves Plex's photo transcoder for posters: a PNG of the
// requested size for any url that is a movie's or a show's thumb, showing its
// title in a colourway picked from the poster path (see poster).
func (f *Fake) transcodePhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := f.reader(w, r); !ok {
		return
	}
	q := r.URL.Query()
	thumb := q.Get("url")
	title, year, ok := f.thumbTitle(thumb)
	if !ok {
		http.Error(w, "not found", http.StatusNotFound)
		return
	}
	width, err1 := strconv.Atoi(q.Get("width"))
	height, err2 := strconv.Atoi(q.Get("height"))
	if err1 != nil || err2 != nil || width <= 0 || height <= 0 || width > maxPhotoSide || height > maxPhotoSide {
		http.Error(w, "bad size", http.StatusBadRequest)
		return
	}
	f.mu.Lock()
	f.photos++
	f.mu.Unlock()
	var buf bytes.Buffer
	if err := png.Encode(&buf, poster(width, height, thumb, title, year)); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(buf.Bytes())
}

// Photos returns how many posters the photo transcoder has served.
func (f *Fake) Photos() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.photos
}

// thumbTitle is the title and year of the movie or show whose poster path is
// thumb.
func (f *Fake) thumbTitle(thumb string) (string, int, bool) {
	if thumb == "" {
		return "", 0, false
	}
	f.secMu.RLock()
	defer f.secMu.RUnlock()
	for _, s := range f.fx.Sections {
		for _, m := range s.Movies {
			if m.Thumb == thumb {
				return m.Title, m.Year, true
			}
		}
		for _, sh := range s.Shows {
			if sh.Thumb == thumb {
				return sh.Title, sh.Year, true
			}
		}
	}
	return "", 0, false
}
