package fakeplex

import (
	"image"
	"image/color"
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
