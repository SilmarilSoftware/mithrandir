package fakeplex

import (
	"hash/fnv"
	"image"
	"image/color"
	"image/draw"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// posterColors is one poster colourway: background, title and accent.
type posterColors struct{ bg, fg, accent color.RGBA }

// posterPalette holds the colourways of generated posters, all from the
// app's own palette (Twilight, Silver, Coral, Linen, Ember), so a demo
// library looks like one set rather than random squares. Plain Twilight and
// Linen backgrounds are left out: they vanish against the dark and light
// themes' own backgrounds.
var posterPalette = []posterColors{
	{rgb(0xC0402C), rgb(0xF4EEE6), rgb(0x3A3140)}, // ember
	{rgb(0xFF9585), rgb(0x3A3140), rgb(0xC0402C)}, // coral
	{rgb(0xD4C8D2), rgb(0x3A3140), rgb(0xC0402C)}, // silver
	{rgb(0x2A2230), rgb(0xD4C8D2), rgb(0xFF9585)}, // night
	{rgb(0x4B2B3F), rgb(0xF4EEE6), rgb(0xFF9585)}, // plum
}

func rgb(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 0xff} } //nolint:gosec // G115: truncating to a colour byte is the point

var posterFont = sync.OnceValues(func() (*opentype.Font, error) { return opentype.Parse(gobold.TTF) })

// poster draws a generated poster: a colourway picked from the thumb path,
// the film's full title in large type at the bottom left, a short accent
// rule above it and the year below. Titles shrink until they fit.
func poster(width, height int, thumb, title string, year int) image.Image {
	h := fnv.New32a()
	_, _ = h.Write([]byte(thumb))
	c := posterPalette[h.Sum32()%uint32(len(posterPalette))] //nolint:gosec // G115: the palette has a handful of entries
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(c.bg), image.Point{}, draw.Src)
	fnt, err := posterFont()
	if err != nil || width < 24 || height < 24 {
		return img
	}
	margin := width / 12
	textWidth := width - 2*margin
	size := float64(width) / 5.5
	var lines []string
	var face font.Face
	for ; size >= 6; size *= 0.9 {
		face, err = opentype.NewFace(fnt, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return img
		}
		lines = wrap(face, title, textWidth)
		if len(lines) <= 5 && widest(face, lines) <= textWidth {
			break
		}
		_ = face.Close()
		face = nil
	}
	if face == nil {
		return img
	}
	defer func() { _ = face.Close() }()
	lineHeight := face.Metrics().Height.Ceil()
	small, err := opentype.NewFace(fnt, &opentype.FaceOptions{Size: max(float64(width)/18, 6), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		return img
	}
	defer func() { _ = small.Close() }()
	bottom := height - margin
	yearY := bottom
	titleBottom := yearY - small.Metrics().Height.Ceil() - lineHeight/4
	top := titleBottom - lineHeight*(len(lines)-1) - face.Metrics().Ascent.Ceil()
	rule := max(width/80, 2)
	draw.Draw(img, image.Rect(margin, top-lineHeight/2-rule, margin+width/5, top-lineHeight/2), image.NewUniform(c.accent), image.Point{}, draw.Src)
	d := font.Drawer{Dst: img, Src: image.NewUniform(c.fg), Face: face}
	for i, line := range lines {
		d.Dot = fixed.P(margin, titleBottom-lineHeight*(len(lines)-1-i))
		d.DrawString(line)
	}
	d.Face, d.Src = small, image.NewUniform(c.accent)
	d.Dot = fixed.P(margin, yearY)
	d.DrawString(strconv.Itoa(year))
	return img
}

// wrap breaks text into lines no wider than width, at spaces. A word wider
// than width gets a line of its own.
func wrap(face font.Face, text string, width int) []string {
	var lines []string
	line := ""
	for _, w := range strings.Fields(text) {
		next := strings.TrimSpace(line + " " + w)
		if line != "" && font.MeasureString(face, next).Ceil() > width {
			lines = append(lines, line)
			next = w
		}
		line = next
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

func widest(face font.Face, lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, font.MeasureString(face, l).Ceil())
	}
	return w
}
