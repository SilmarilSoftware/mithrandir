package plex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// MaxPosterBytes caps a poster Plex sends back. A larger answer is an error.
const MaxPosterBytes = 4 << 20

// ErrNotImage means Plex answered a poster request with something other
// than an image, which is never passed on.
var ErrNotImage = errors.New("plex poster: answer is not an image")

// Image is a poster as Plex's photo transcoder sent it.
type Image struct {
	Bytes       []byte
	ContentType string
}

// imageTypes are the content types a poster may have.
var imageTypes = map[string]bool{"image/jpeg": true, "image/png": true, "image/webp": true, "image/gif": true}

// ValidThumb reports whether thumb is a library metadata path, the only
// kind the photo transcoder is asked for.
func ValidThumb(thumb string) bool {
	rest, ok := strings.CutPrefix(thumb, "/library/metadata/")
	if !ok || rest == "" || strings.Contains(thumb, "//") || strings.Contains(thumb, "..") {
		return false
	}
	return strings.Trim(rest, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789/_-") == ""
}

// Poster fetches the poster at thumb from the server's photo transcoder,
// scaled to width with a 2:3 frame. The token goes in a header, never in
// the URL. A poster the server does not have is ErrNotFound.
func (c *PMSClient) Poster(ctx context.Context, thumb string, width int) (Image, error) {
	if !ValidThumb(thumb) {
		return Image{}, fmt.Errorf("plex poster: thumb %q is not a library metadata path", thumb)
	}
	if width <= 0 || width > 2000 {
		return Image{}, fmt.Errorf("plex poster: bad width %d", width)
	}
	u := c.base.JoinPath("/photo/:/transcode")
	u.RawQuery = url.Values{
		"url":     {thumb},
		"width":   {strconv.Itoa(width)},
		"height":  {strconv.Itoa(width * 3 / 2)},
		"minSize": {"1"},
		"upscale": {"1"},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Image{}, fmt.Errorf("plex poster: %w", err)
	}
	setHeaders(req, c.id, c.token)
	req.Header.Set("Accept", "image/*")
	resp, err := c.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return Image{}, fmt.Errorf("plex poster: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return Image{}, fmt.Errorf("plex poster: %w", ErrNotFound)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Image{}, &StatusError{Op: "poster", Code: resp.StatusCode}
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !imageTypes[ct] {
		return Image{}, ErrNotImage
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, MaxPosterBytes+1))
	if err != nil {
		return Image{}, fmt.Errorf("plex poster: read: %w", err)
	}
	if len(b) > MaxPosterBytes {
		return Image{}, fmt.Errorf("plex poster: larger than %d bytes", MaxPosterBytes)
	}
	return Image{Bytes: b, ContentType: ct}, nil
}
