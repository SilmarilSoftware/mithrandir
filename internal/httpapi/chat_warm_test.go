package httpapi

import (
	"context"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// Opening a library's chat page starts loading its search vectors, once
// the library has a ready index.
func TestChatPageWarmsLibrarySearch(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	vectors := &chat.Vectors{}
	e := newAuthEnvDeps(t, testOrigin, fx, func(d *Deps) { d.Chat.Vectors = vectors })
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	path := "/api/v1/libraries/" + r.libraryID + "/conversations"
	if status, body := e.review(t, r.s, "GET", path, nil); status != http.StatusOK || vectors.Loaded() != 0 {
		t.Fatalf("chat page with no index = %d %v, %d libraries loaded; want none", status, body, vectors.Loaded())
	}

	idx, err := r.tn.StartEmbeddingIndex(ctx, r.libraryID, "fp", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.tn.SaveEmbeddings(ctx, idx.ID, []store.ItemEmbedding{{ItemID: r.items[0], ContentHash: "h", Vector: []float32{1, 0}}}); err != nil {
		t.Fatal(err)
	}
	ready, err := r.tn.PublishEmbeddingIndex(ctx, idx.ID)
	if err != nil {
		t.Fatal(err)
	}
	if status, body := e.review(t, r.s, "GET", path, nil); status != http.StatusOK || vectors.Loaded() != 1 {
		t.Fatalf("chat page with a ready index = %d %v, %d libraries loaded; want its vectors loading", status, body, vectors.Loaded())
	}
	if got, err := vectors.Embeddings(ctx, r.tn, ready); err != nil || len(got) != 1 || got[0].ItemID != r.items[0] {
		t.Errorf("warmed vectors = %+v, %v; want the index's one", got, err)
	}
}
