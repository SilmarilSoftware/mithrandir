package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"testing"
)

// userRows counts the user's rows in each table that has a user_id column.
func userRows(t *testing.T, s *Store, userID string) map[string]int {
	t.Helper()
	rows, err := s.db.Query(`SELECT m.name FROM sqlite_schema m JOIN pragma_table_info(m.name) c
		WHERE m.type = 'table' AND c.name = 'user_id' ORDER BY m.name`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var tables []string
	for rows.Next() {
		var table string
		if err := rows.Scan(&table); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, table)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	if len(tables) < 20 {
		t.Fatalf("tables with user_id = %v, want the whole schema", tables)
	}
	out := map[string]int{}
	for _, table := range tables {
		var n int
		if err := s.db.QueryRow(fmt.Sprintf(`SELECT count(*) FROM %q WHERE user_id = ?`, table), userID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		out[table] = n
	}
	return out
}

// films are n films with a genre each, so they have details, facets and
// GUIDs.
func films(prefix string, n int) []CatalogItem {
	out := make([]CatalogItem, n)
	for i := range out {
		out[i] = CatalogItem{
			RatingKey: strconv.Itoa(i + 1), MediaType: "movie", Title: prefix + " " + strconv.Itoa(i),
			Year: 1990 + i, Genres: []string{"Drama"}, GUIDs: []string{"imdb://tt" + prefix + strconv.Itoa(i)},
		}
	}
	return out
}

// Disconnecting deletes everything the user kept for that server, and
// nothing of their other servers or of another user of the same server.
func TestDisconnectPlexConnectionDeletesOnlyThatServersRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	// A small batch walks the batched item delete more than once.
	s.unlinkedBatch = 2
	_, a := mustUser(t, s, "plex-a", RoleAdmin)
	_, b := mustUser(t, s, "plex-b", RoleMember)
	shared := films("Shared", 1)

	// a's other server, which stays.
	other, err := a.SaveLibrary(ctx, mustConnection(t, a, "conn-x").ID, "1", "Other", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, a, other.ID, "sync-x", films("Other", 2)...)
	keptA := userRows(t, s, a.UserID())

	// b is a user of the same server and has a film a has too.
	conn, err := b.SavePlexConnection(ctx, PlexConnection{
		ID: "conn-b", MachineIdentifier: "pms-conn-a", Role: PlexRoleShared, BaseURL: "https://pms.example",
		EndpointKind: EndpointLocal, ServerTokenSealed: []byte("sealed"), VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	libB, err := b.SaveLibrary(ctx, conn.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, b, libB.ID, "sync-b", shared...)
	keptB := userRows(t, s, b.UserID())
	detailsB := detailsOf(t, s, libB.ID)

	// The server a disconnects, with a proposal, a chat that staged a
	// draft, and a managed collection.
	lib, err := a.SaveLibrary(ctx, mustConnection(t, a, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	syncAll(t, a, lib.ID, "sync-a", append(films("Mine", 5), shared...)...)
	items, err := a.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{items[0].ID, items[1].ID}
	p := mustProposal(t, a, lib.ID, "collection", "staged", ids)
	conv, err := a.CreateConversation(ctx, lib.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	msg, err := a.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "assistant", Text: "Here"})
	if err != nil {
		t.Fatal(err)
	}
	draft, err := a.SaveChatDraft(ctx, conv.ID, msg.ID, json.RawMessage(`{"title":"Pair"}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.StageChatDraft(ctx, draft.ID, NewProposal{Type: "genre", Title: "Pair", Target: "playlist", ItemIDs: ids}); err != nil {
		t.Fatal(err)
	}
	out, err := a.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Mine"})
	if err != nil {
		t.Fatal(err)
	}

	// Another user cannot disconnect it, and that changes nothing.
	if err := b.DisconnectPlexConnection(ctx, "conn-a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("another user's DisconnectPlexConnection = %v, want ErrNotFound", err)
	}
	if _, err := a.Library(ctx, lib.ID); err != nil {
		t.Fatalf("a refused disconnect removed the library: %v", err)
	}

	if err := a.DisconnectPlexConnection(ctx, "conn-a"); err != nil {
		t.Fatalf("DisconnectPlexConnection = %v", err)
	}
	if _, err := a.PlexConnection(ctx, "conn-a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("connection after disconnect = %v, want ErrNotFound", err)
	}
	for name, err := range map[string]error{
		"library":      func() error { _, err := a.Library(ctx, lib.ID); return err }(),
		"proposal":     func() error { _, err := a.Proposal(ctx, p.ID); return err }(),
		"conversation": func() error { _, err := a.Conversation(ctx, conv.ID); return err }(),
		"output":       func() error { _, err := a.ManagedOutput(ctx, out.ID); return err }(),
	} {
		if !errors.Is(err, ErrNotFound) {
			t.Errorf("%s after disconnect = %v, want ErrNotFound", name, err)
		}
	}
	// Every row a kept for that server is gone: what is left is what a had
	// before it, table by table.
	for table, n := range userRows(t, s, a.UserID()) {
		if want := keptA[table]; n != want && table != "job_runs" {
			t.Errorf("a's %s rows = %d, want %d as before the server was added", table, n, want)
		}
	}
	for table, n := range userRows(t, s, b.UserID()) {
		if n != keptB[table] {
			t.Errorf("b's %s rows = %d, want %d: another user's rows stay", table, n, keptB[table])
		}
	}
	// The shared details b still links to stay; a's own go.
	if got := detailsOf(t, s, libB.ID); got["Shared 0"] != detailsB["Shared 0"] {
		t.Errorf("b's details = %v, want %v", got, detailsB)
	}
	if n := detailsRows(t, s); n != 3 {
		t.Errorf("details rows = %d, want 3: a's two other films and the shared one", n)
	}
	if err := a.DisconnectPlexConnection(ctx, "conn-a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("second DisconnectPlexConnection = %v, want ErrNotFound", err)
	}
	// Connecting the server again starts from nothing.
	again := mustConnection(t, a, "conn-a2")
	if libs, err := a.Libraries(ctx); err != nil || len(libs) != 1 || libs[0].ID != other.ID {
		t.Errorf("libraries after reconnecting %s = %+v, %v, want only the other server's", again.ID, libs, err)
	}
}
