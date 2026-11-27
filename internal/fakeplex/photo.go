package fakeplex

import (
	"bytes"
	"hash/fnv"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"strconv"
)

// maxPhotoSide bounds a generated poster, so a request cannot make the fake
// allocate a huge image.
const maxPhotoSide = 2000

// transcodePhoto serves Plex's photo transcoder for movie posters: a PNG of
// the requested size, in a color picked from the poster path, for any url
// that is a movie's thumb.
func (f *Fake) transcodePhoto(w http.ResponseWriter, r *http.Request) {
	if _, ok := f.reader(w, r); !ok {
		return
	}
	q := r.URL.Query()
	thumb := q.Get("url")
	if !f.hasThumb(thumb) {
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
	h := fnv.New32a()
	_, _ = h.Write([]byte(thumb))
	sum := h.Sum32()
	img := image.NewUniform(color.RGBA{R: uint8(sum), G: uint8(sum >> 8), B: uint8(sum >> 16), A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, rect{img, image.Rect(0, 0, width, height)}); err != nil {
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

func (f *Fake) hasThumb(thumb string) bool {
	if thumb == "" {
		return false
	}
	f.secMu.RLock()
	defer f.secMu.RUnlock()
	for _, s := range f.fx.Sections {
		for _, m := range s.Movies {
			if m.Thumb == thumb {
				return true
			}
		}
	}
	return false
}

// rect bounds a uniform image to a rectangle.
type rect struct {
	*image.Uniform
	r image.Rectangle
}

func (i rect) Bounds() image.Rectangle { return i.r }
