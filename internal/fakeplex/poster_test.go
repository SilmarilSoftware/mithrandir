package fakeplex

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestPosterIsInThePaletteAndShowsTheTitle(t *testing.T) {
	for _, tc := range []struct {
		name          string
		title         string
		width, height int
	}{
		{"a full-size poster", "Harry Potter and the Deathly Hallows: Part 2", 400, 600},
		{"a short title", "Elf", 400, 600},
		{"a thumbnail", "The Lord of the Rings: The Fellowship of the Ring", 60, 90},
		{"one pixel", "Alien", 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			img := poster(tc.width, tc.height, "/library/metadata/1/thumb/1", tc.title, 2001)
			if got := img.Bounds(); got != image.Rect(0, 0, tc.width, tc.height) {
				t.Fatalf("bounds = %v, want %dx%d", got, tc.width, tc.height)
			}
			bg := img.At(0, 0)
			if !inPalette(bg) {
				t.Errorf("background %v is not one of the palette's colours", bg)
			}
			if tc.width < 100 {
				return
			}
			ink := 0
			for y := 0; y < tc.height; y++ {
				for x := 0; x < tc.width; x++ {
					if img.At(x, y) != bg {
						ink++
					}
				}
			}
			if ink < tc.width*tc.height/200 {
				t.Errorf("only %d pixels differ from the background: the title is not drawn", ink)
			}
		})
	}
}

func TestPosterColourDependsOnlyOnTheThumb(t *testing.T) {
	a := poster(40, 60, "/library/metadata/7/thumb/1", "Alien", 1979).At(0, 0)
	b := poster(80, 120, "/library/metadata/7/thumb/1", "Alien", 1979).At(0, 0)
	if a != b {
		t.Errorf("the same thumb gave %v and %v", a, b)
	}
	seen := map[color.Color]bool{}
	for i := range 40 {
		seen[poster(1, 1, "/library/metadata/"+string(rune('a'+i%26))+string(rune('a'+i/26))+"/thumb/1", "x", 2000).At(0, 0)] = true
	}
	if len(seen) < 3 {
		t.Errorf("40 thumbs used %d background colours, want a spread", len(seen))
	}
}

func inPalette(c color.Color) bool {
	r, g, b, _ := c.RGBA()
	for _, p := range posterPalette {
		pr, pg, pb, _ := p.bg.RGBA()
		if r == pr && g == pg && b == pb {
			return true
		}
	}
	return false
}

func TestTranscoderDrawsMovieAndShowPosters(t *testing.T) {
	fx := Generate(GenerateOptions{Movies: 1, Shows: 1, Seed: 1})
	var movie, show string
	for _, s := range fx.Sections {
		for _, m := range s.Movies {
			movie = m.Thumb
		}
		for _, sh := range s.Shows {
			show = sh.Thumb
		}
	}
	if movie == "" || show == "" {
		t.Fatalf("fixture has movie thumb %q and show thumb %q, want both", movie, show)
	}
	srv := httptest.NewServer(New(fx, Options{}))
	t.Cleanup(srv.Close)
	for _, tc := range []struct {
		name, thumb string
		want        int
	}{
		{"a movie's poster", movie, http.StatusOK},
		{"a show's poster", show, http.StatusOK},
		{"an unknown thumb", "/library/metadata/0/thumb/1", http.StatusNotFound},
		{"no thumb", "", http.StatusNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u := srv.URL + "/photo/:/transcode?width=40&height=60&url=" + url.QueryEscape(tc.thumb)
			resp, err := do(context.Background(), t, http.MethodGet, u, fx.Server.AccessToken)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = resp.Body.Close() }()
			if resp.StatusCode != tc.want {
				t.Fatalf("status = %d, want %d", resp.StatusCode, tc.want)
			}
			if tc.want != http.StatusOK {
				return
			}
			img, err := png.Decode(resp.Body)
			if err != nil {
				t.Fatalf("decode: %v", err)
			}
			if got := img.Bounds(); got != image.Rect(0, 0, 40, 60) {
				t.Errorf("bounds = %v, want 40x60", got)
			}
		})
	}
}
