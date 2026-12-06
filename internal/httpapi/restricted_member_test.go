package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// queryVector answers every text with one vector, as the embed model of a
// chat search.
type queryVector []float32

func (v queryVector) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i := range texts {
		out[i] = v
	}
	return out, nil
}

// Plex hides a labelled film from a member whose share is restricted. The
// owner's sync and index stored the film's details and vector, which users
// of the server share (ADR 0037), and still the member never reaches the
// film: not by its ID, not in browse, search or chat.
func TestRestrictedMemberNeverSeesHiddenFilms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	const label = "Grown-ups"
	hidden := fx.Sections[0].Movies[3]
	fx.Sections[0].Movies[3].Labels = []string{label}
	fx.Members[0].HiddenLabels = []string{label}
	films := len(fx.Sections[0].Movies)
	e := newAuthEnvWith(t, testOrigin, fx)
	owner := e.newReviewerAs(t, "plex-a", fakeAccountToken, store.RoleAdmin)
	friend := e.newReviewer(t, "plex-friend", "fake-friend-token")
	if len(owner.items) != films || len(friend.items) != films-1 {
		t.Fatalf("the owner synced %d films and the member %d, want %d and %d", len(owner.items), len(friend.items), films, films-1)
	}
	ownerItems, err := owner.tn.LibraryItems(ctx, owner.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	hiddenID := ""
	for _, it := range ownerItems {
		if it.RatingKey == hidden.RatingKey {
			hiddenID = it.ID
		}
	}
	if hiddenID == "" {
		t.Fatalf("the owner has no item for %q", hidden.Title)
	}

	// The owner's index gives the hidden film the vector a search asks for
	// and every other film another. The member's index run then finds a
	// vector for each of its films and embeds nothing.
	query := queryVector{1, 0}
	fingerprint := index.Fingerprint("test", "embed", len(query))
	publish := func(r reviewer, wantStale int) {
		t.Helper()
		stale, live, err := r.tn.StaleEmbeddingItems(ctx, r.libraryID, fingerprint)
		if err != nil || len(stale) != wantStale {
			t.Fatalf("items to embed = %d, %v; want %d", len(stale), err, wantStale)
		}
		idx, err := r.tn.StartEmbeddingIndex(ctx, r.libraryID, fingerprint, live, live-len(stale))
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range stale {
			vector := []float32{0, 1}
			if id == hiddenID {
				vector = query
			}
			if err := r.tn.SaveEmbeddings(ctx, idx.ID, r.embeddings(t, []string{id}, vector...)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := r.tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
			t.Fatal(err)
		}
	}
	publish(owner, films)
	publish(friend, 0)

	// By ID: the owner's item, in either library, and its poster.
	for _, path := range []string{
		"/api/v1/libraries/" + friend.libraryID + "/items/" + hiddenID,
		"/api/v1/libraries/" + owner.libraryID + "/items/" + hiddenID,
		"/api/v1/items/" + hiddenID + "/poster",
	} {
		if status, body := e.review(t, friend.s, http.MethodGet, path, nil); status != http.StatusNotFound {
			t.Errorf("the member's GET %s = %d %v, want 404", path, status, body)
		}
	}
	if status, body := e.review(t, owner.s, http.MethodGet, "/api/v1/libraries/"+owner.libraryID+"/items/"+hiddenID, nil); status != http.StatusOK {
		t.Fatalf("the owner's GET of the film = %d %v, want 200", status, body)
	}

	// Browse and title search.
	list := func(r reviewer, query string) (int, []string) {
		t.Helper()
		status, body := e.review(t, r.s, http.MethodGet, "/api/v1/libraries/"+r.libraryID+"/items?limit=200"+query, nil)
		if status != http.StatusOK {
			t.Fatalf("items%s = %d %v", query, status, body)
		}
		total, _ := body["total"].(float64)
		return int(total), titles(body)
	}
	search := "&q=" + url.QueryEscape(hidden.Title)
	if total, got := list(owner, search); total != 1 || got[0] != hidden.Title {
		t.Fatalf("the owner's search for %q = %d %v, want the film", hidden.Title, total, got)
	}
	if total, got := list(friend, ""); total != films-1 || strings.Contains(strings.Join(got, "\n"), hidden.Title) {
		t.Errorf("the member browses %d films %v, want %d without %q", total, got, films-1, hidden.Title)
	}
	if total, got := list(friend, search); total != 0 {
		t.Errorf("the member's search for %q = %d %v, want nothing", hidden.Title, total, got)
	}

	// Chat's tools: search by meaning, films like one of the member's own,
	// and the label filter.
	session := func(r reviewer) *chat.Session {
		s := chat.NewSession(r.tn, r.libraryID, 0, nil)
		s.Embed = func(context.Context) (ai.EmbedModel, error) {
			return ai.EmbedModel{Embedder: query, ProviderType: "test", Model: "embed"}, nil
		}
		return s
	}
	call := func(tool chat.Tool, s *chat.Session, input string) string {
		t.Helper()
		raw := string(tool.Call(ctx, s, json.RawMessage(input)))
		if strings.Contains(raw, `"error"`) {
			t.Fatalf("%s(%s) = %s", tool.Name, input, raw)
		}
		return raw
	}
	const all = `{"query":"anything","limit":30}`
	if got := call(chat.SearchLibrary(), session(owner), all); !strings.Contains(got, hidden.Title) {
		t.Fatalf("the owner's chat search = %s, want %q in it", got, hidden.Title)
	}
	if got := call(chat.FilterLibrary(), session(owner), `{"label":"`+label+`"}`); !strings.Contains(got, hidden.Title) {
		t.Fatalf("the owner's label filter = %s, want %q in it", got, hidden.Title)
	}
	fs := session(friend)
	found := call(chat.SearchLibrary(), fs, all)
	if strings.Contains(found, hidden.Title) || strings.Count(found, `\n`) < films-3 {
		t.Errorf("the member's chat search = %s, want the member's films without %q", found, hidden.Title)
	}
	if got := call(chat.SimilarItems(), fs, `{"item":1,"limit":30}`); strings.Contains(got, hidden.Title) {
		t.Errorf("the member's similar films = %s, want none of %q", got, hidden.Title)
	}
	for _, in := range []string{`{"label":"` + label + `"}`, `{"limit":50}`} {
		if got := call(chat.FilterLibrary(), fs, in); strings.Contains(got, hidden.Title) {
			t.Errorf("the member's filter %s = %s, want none of %q", in, got, hidden.Title)
		}
	}
	embs, err := friend.tn.Embeddings(ctx, friend.libraryID, fingerprint)
	if err != nil || len(embs) != films-1 {
		t.Fatalf("the member's vectors = %d, %v; want one for each of its %d films", len(embs), err, films-1)
	}
	for _, em := range embs {
		if em.Vector[0] == 1 {
			t.Errorf("the member reads the hidden film's vector, through item %s", em.ItemID)
		}
	}
}
