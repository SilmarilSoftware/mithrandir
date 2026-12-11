package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/auth"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// posterPlaceholder is served for an item with no poster: a plain 2:3 tile.
const posterPlaceholder = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 2 3" width="320" height="480">` +
	`<rect width="2" height="3" fill="#71717a" fill-opacity="0.25"/></svg>`

const (
	// posterMaxAge is how long a browser keeps a poster.
	posterMaxAge = "private, max-age=86400"
	// placeholderMaxAge is shorter, so a poster Plex gains soon shows up.
	placeholderMaxAge = "private, max-age=300"
)

type posterInput struct {
	ID    string `path:"id" maxLength:"64"`
	Width int    `query:"w" enum:"160,320,480" default:"320" doc:"Width in pixels; the poster is 2:3"`
}

type posterOutput struct {
	ContentType  string `header:"Content-Type"`
	CacheControl string `header:"Cache-Control"`
	NoSniff      string `header:"X-Content-Type-Options"`
	CSP          string `header:"Content-Security-Policy"`
	Body         []byte
}

// registerPosters adds item posters, fetched from the user's Plex server so
// the browser never sees a Plex URL or token.
func registerPosters(api huma.API, d Deps) {
	image := &huma.Response{
		Description: "The poster image, or a placeholder when the item has none",
		Content: map[string]*huma.MediaType{
			"image/jpeg": {}, "image/png": {}, "image/webp": {}, "image/gif": {}, "image/svg+xml": {},
		},
	}
	huma.Register(api, huma.Operation{
		OperationID: "getItemPoster",
		Method:      http.MethodGet,
		Path:        "/api/v1/items/{id}/poster",
		Summary:     "An item's poster from its Plex server, scaled to one of a few widths",
		Tags:        []string{"libraries"},
		Responses:   map[string]*huma.Response{"200": image},
		Errors:      []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusBadGateway},
	}, d.getItemPoster)
}

// getItemPoster serves GET /api/v1/items/{id}/poster.
func (d Deps) getItemPoster(ctx context.Context, in *posterInput) (*posterOutput, error) {
	p, ok := auth.PrincipalFrom(ctx)
	if !ok {
		return nil, huma.Error401Unauthorized("sign in to continue")
	}
	src, err := p.Tenant.ItemPosterSource(ctx, in.ID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, huma.Error404NotFound("no such item")
	}
	if err != nil {
		return nil, internalError(ctx, d, "get item poster source", err)
	}
	conn, err := entitled(ctx, d, p, src.ConnectionID)
	if err != nil {
		return nil, err
	}
	out := &posterOutput{NoSniff: "nosniff", CSP: "default-src 'none'; frame-ancestors 'none'"}
	img, err := d.Posters.Poster(ctx, conn, src.Thumb, in.Width)
	if errors.Is(err, catalog.ErrNoPoster) {
		out.ContentType, out.CacheControl, out.Body = "image/svg+xml", placeholderMaxAge, []byte(posterPlaceholder)
		return out, nil
	}
	if err != nil {
		d.Logger.WarnContext(ctx, "get item poster", "err", err)
		return nil, huma.Error502BadGateway("could not load the poster from Plex")
	}
	out.ContentType, out.CacheControl, out.Body = img.ContentType, posterMaxAge, img.Bytes
	return out, nil
}
