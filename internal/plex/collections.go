package plex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// The collection writes change a section's regular (not smart) collections
// of movies or shows. Plex lets only the server owner's token do this; callers must
// check the user's role and have the person's approval before calling.
//
// The calls follow the Library Collections and Library operations in the
// official PMS API reference, https://developer.plex.tv/pms/ (operation IDs
// are noted on each method). The reference page renders client-side, so the
// operations were checked against a published copy of its OpenAPI document
// on 2026-11-24, and against python-plexapi, which makes the same calls.

// collectionType is the PMS metadata type number of the items a collection
// in a section of the given type holds: movies or shows.
var collectionType = map[string]string{"movie": movieType, "show": showType}

// itemsURI is the library URI that names items on this server:
// server://{machineIdentifier}/com.plexapp.plugins.library/library/metadata/{keys}.
func (c *PMSClient) itemsURI(ctx context.Context, op string, ratingKeys []string) (string, error) {
	if len(ratingKeys) == 0 {
		return "", fmt.Errorf("plex %s: no items", op)
	}
	for _, k := range ratingKeys {
		if !numericKey(k) {
			return "", fmt.Errorf("plex %s: key %q is not numeric", op, k)
		}
	}
	id, err := c.Identity(ctx)
	if err != nil {
		return "", err
	}
	if strings.ContainsAny(id.MachineIdentifier, "/?#") {
		return "", fmt.Errorf("plex %s: odd machine identifier", op)
	}
	return "server://" + id.MachineIdentifier + "/com.plexapp.plugins.library/library/metadata/" +
		strings.Join(ratingKeys, ","), nil
}

func numericKey(k string) bool { return k != "" && strings.Trim(k, "0123456789") == "" }

// ErrServerOwnerRequired means Plex refused a collection write with 403:
// the token is a shared user's, not the server owner's.
var ErrServerOwnerRequired = errors.New("plex: server_owner_required")

// ownerWrite is write for calls only the server owner may make.
func (c *PMSClient) ownerWrite(ctx context.Context, op, method, path string, q url.Values, out any) error {
	err := c.write(ctx, op, method, path, q, out)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusForbidden {
		return fmt.Errorf("plex %s: %w", op, ErrServerOwnerRequired)
	}
	return err
}

// write sends a write request. Status 404 becomes ErrNotFound. A nil out
// ignores the answer's body.
func (c *PMSClient) write(ctx context.Context, op, method, path string, q url.Values, out any) error {
	err := doJSON(ctx, c.hc, c.base, c.id, op, method, path, q, c.token, out)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusNotFound {
		return fmt.Errorf("plex %s: %w", op, ErrNotFound)
	}
	return err
}

// CreateCollection creates a regular collection in a section with the
// given items and returns it. sectionType is the section's type, "movie" or
// "show", which names the type of its items. Operation
// libraryCollectionPostSlash: POST
// /library/collections?type=&title=&smart=0&sectionId=&uri=, with type 1
// for movies and 2 for shows, as python-plexapi sends.
func (c *PMSClient) CreateCollection(ctx context.Context, sectionKey, sectionType, title string, ratingKeys []string) (Collection, error) {
	const op = "create collection"
	if !numericKey(sectionKey) {
		return Collection{}, fmt.Errorf("plex %s: key %q is not numeric", op, sectionKey)
	}
	typ, ok := collectionType[sectionType]
	if !ok {
		return Collection{}, fmt.Errorf("plex %s: no collections in a %q section", op, sectionType)
	}
	if strings.TrimSpace(title) == "" {
		return Collection{}, fmt.Errorf("plex %s: empty title", op)
	}
	uri, err := c.itemsURI(ctx, op, ratingKeys)
	if err != nil {
		return Collection{}, err
	}
	q := url.Values{"type": {typ}, "title": {title}, "smart": {"0"}, "sectionId": {sectionKey}, "uri": {uri}}
	var out containerJSON
	if err := c.ownerWrite(ctx, op, http.MethodPost, "/library/collections", q, &out); err != nil {
		return Collection{}, err
	}
	for _, m := range out.MediaContainer.Metadata {
		if m.Type == "collection" && numericKey(m.RatingKey) {
			return m.collection(), nil
		}
	}
	return Collection{}, fmt.Errorf("plex %s: answer has no collection", op)
}

// AddToCollection adds items to a collection. Items already in it stay.
// Operation libraryCollectionCollectionPutItems:
// PUT /library/collections/{collectionId}/items?uri=.
func (c *PMSClient) AddToCollection(ctx context.Context, collectionKey string, ratingKeys []string) error {
	const op = "add to collection"
	path, err := keyPath(op, "/library/collections/", collectionKey, "/items")
	if err != nil {
		return err
	}
	uri, err := c.itemsURI(ctx, op, ratingKeys)
	if err != nil {
		return err
	}
	return c.ownerWrite(ctx, op, http.MethodPut, path, url.Values{"uri": {uri}}, nil)
}

// RemoveFromCollection removes one item from a collection, with
// DELETE /library/collections/{collectionId}/items/{itemId} as
// python-plexapi does. The reference (operation updateCollectionItem)
// documents a PUT on this path, but real Plex answers that PUT with not found
// (issue 301). Plex answers 400 when the item is not in the collection, which
// this reports as ErrNotFound.
func (c *PMSClient) RemoveFromCollection(ctx context.Context, collectionKey, ratingKey string) error {
	const op = "remove from collection"
	path, err := keyPath(op, "/library/collections/", collectionKey, "/items/")
	if err != nil {
		return err
	}
	if path, err = keyPath(op, path, ratingKey, ""); err != nil {
		return err
	}
	err = c.ownerWrite(ctx, op, http.MethodDelete, path, nil, nil)
	var se *StatusError
	if errors.As(err, &se) && se.Code == http.StatusBadRequest {
		return fmt.Errorf("plex %s: %w", op, ErrNotFound)
	}
	return err
}

// ErrNotCollection means a key passed to DeleteCollection names something
// other than a collection.
var ErrNotCollection = errors.New("plex: not a collection")

// DeleteCollection deletes a collection. The movies or shows in it are
// untouched. It sends DELETE /library/collections/{collectionId}, as
// python-plexapi does. The reference's collection-only
// DELETE /library/sections/{sectionId}/collection/{collectionId} (operation
// deleteCollection) left the collection in place on real Plex without an
// error (issue 301). The item is read first anyway, because the general
// delete (DELETE /library/metadata/{ids}) removes a movie or a show and its
// files just as readily: anything but a collection is refused with
// ErrNotCollection.
func (c *PMSClient) DeleteCollection(ctx context.Context, collectionKey string) error {
	const op = "delete collection"
	path, err := keyPath(op, "/library/metadata/", collectionKey, "")
	if err != nil {
		return err
	}
	out, err := c.get(ctx, op, path, nil)
	if err != nil {
		return err
	}
	md := out.MediaContainer.Metadata
	if len(md) != 1 || md[0].Type != "collection" || md[0].RatingKey != collectionKey {
		return fmt.Errorf("plex %s: %s: %w", op, collectionKey, ErrNotCollection)
	}
	return c.ownerWrite(ctx, op, http.MethodDelete, "/library/collections/"+collectionKey, nil, nil)
}
