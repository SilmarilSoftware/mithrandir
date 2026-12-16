package outputs

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// ErrNotAdoptable means the last sync did not see that collection or
// playlist in the library, Mithrandir already manages it, or (for a
// playlist) it holds films of more than one library.
var ErrNotAdoptable = errors.New("no such collection or playlist to adopt")

// ErrPlexRead means Plex did not answer the read an adoption needs.
var ErrPlexRead = errors.New("could not read it in Plex")

// Adopt brings an existing Plex collection, or one of the user's own
// playlists, under management: it reads the films or shows Plex holds in it
// now (a playlist's show for each of its episodes) and records them as a
// managed output. It never writes to Plex. A collection
// needs Plex to report the user as the server owner (ErrServerOwnerRequired
// otherwise); a playlist is read with the user's own token. The target must
// be one the library's last sync saw and Mithrandir does not manage
// (ErrNotAdoptable otherwise). If Plex holds something that is not a live
// item of the library, such as a film added since the last sync or an
// episode of a show in another library, it returns store.ErrUnknownItem
// and records nothing, since a later re-sync would remove it.
func (s *Service) Adopt(ctx context.Context, tn *store.Tenant, libraryID, kind, ratingKey string) (store.ManagedOutput, error) {
	_, conn, pms, err := s.libraryClient(ctx, tn, libraryID)
	if err != nil {
		return store.ManagedOutput{}, err
	}
	collection := kind == string(proposals.TargetCollection)
	if collection && conn.Role != store.PlexRoleOwner {
		return store.ManagedOutput{}, ErrServerOwnerRequired
	}
	list, err := tn.AdoptableOutputs(ctx, libraryID, collection)
	if err != nil {
		return store.ManagedOutput{}, err
	}
	i := slices.IndexFunc(list, func(a store.Adoptable) bool { return a.Kind == kind && a.RatingKey == ratingKey })
	if i < 0 {
		return store.ManagedOutput{}, ErrNotAdoptable
	}
	keys, err := liveKeys(ctx, pms, collection, ratingKey)
	if errors.Is(err, plex.ErrNotFound) {
		return store.ManagedOutput{}, ErrNotAdoptable
	}
	if err != nil {
		return store.ManagedOutput{}, fmt.Errorf("%w: the %s %q: %w", ErrPlexRead, kind, list[i].Title, err)
	}
	return tn.AdoptOutput(ctx, store.Adoption{
		LibraryID: libraryID, Kind: kind, RatingKey: ratingKey, Title: list[i].Title, ItemRatingKeys: keys,
	})
}

// liveKeys reads the rating keys of the items Plex holds in a collection or
// playlist now, in Plex's order, once each: a playlist holds a show once
// for each of its episodes.
func liveKeys(ctx context.Context, pms *plex.PMSClient, collection bool, ratingKey string) ([]string, error) {
	var keys []string
	if collection {
		items, err := pms.CollectionItems(ctx, ratingKey)
		if err != nil {
			return nil, err
		}
		for _, m := range items {
			keys = append(keys, m.RatingKey)
		}
		return keys, nil
	}
	entries, err := pms.PlaylistItems(ctx, ratingKey)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !slices.Contains(keys, e.Item.RatingKey) {
			keys = append(keys, e.Item.RatingKey)
		}
	}
	return keys, nil
}
