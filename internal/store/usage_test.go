package store

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

func TestUsageReport(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, owner := mustUser(t, s, "plex-a", RoleAdmin)
	_, member := mustUser(t, s, "plex-m", RoleMember)
	a := mustAdmin(t, owner)

	// The owner's library of three films, searchable by one model, and the
	// member's copy of it, shared from the same server, with two.
	lib, _ := mustLibraryItems(t, owner, "conn-a", "Alpha", "Beta", "Gamma")
	if _, err := owner.FinishLibrarySync(ctx, lib.ID, "sync-1", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	buildIndex(t, owner, lib.ID, "fp-1", 0.5)
	shared, err := member.SavePlexConnection(ctx, PlexConnection{
		ID: "conn-m", MachineIdentifier: "pms-conn-a", Role: PlexRoleShared, BaseURL: "https://pms.example",
		EndpointKind: EndpointLocal, ServerTokenSealed: []byte("sealed"), VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	memberLib, err := member.SaveLibrary(ctx, shared.ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := member.SaveLibraryItems(ctx, memberLib.ID, "sync-m", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha"}, {RatingKey: "b", MediaType: "movie", Title: "Beta"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := member.FinishLibrarySync(ctx, memberLib.ID, "sync-m", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}

	col, err := owner.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: "70", Title: "Trilogy"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := owner.SetAutoApply(ctx, col.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := member.AdoptOutput(ctx, Adoption{LibraryID: memberLib.ID, Kind: "playlist", RatingKey: "80", Title: "Picks"}); err != nil {
		t.Fatal(err)
	}

	// The period is the week to the end of t0's day; t0 is in its last
	// bucket, two days before in the fifth, and eight days before outside.
	r := UsageRange{Until: t0.Truncate(24 * time.Hour).Add(24 * time.Hour), Bucket: 24 * time.Hour, Buckets: 7}
	at := func(daysBefore int) { *now = t0.Add(-time.Duration(daysBefore) * 24 * time.Hour) }

	at(8)
	if _, err := owner.CreateConversation(ctx, lib.ID, "Too old"); err != nil {
		t.Fatal(err)
	}
	at(2)
	if _, err := owner.CreateConversation(ctx, lib.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := member.CreateConversation(ctx, memberLib.ID, ""); err != nil {
		t.Fatal(err)
	}
	finishJob(t, s, member, "chat.turn")
	at(0)
	if _, err := owner.CreateSeededConversation(ctx, lib.ID, "", ConversationSeed{OutputID: col.ID}); err != nil {
		t.Fatal(err)
	}
	finishJob(t, s, owner, "chat.turn")
	finishJob(t, s, owner, "chat.turn")
	finishJob(t, s, owner, "plex.sync")

	for _, p := range []AIProvider{{ID: "prov-c", Type: "anthropic", Name: "Claude"}, {ID: "prov-o", Type: "ollama", Name: "Ollama", BaseURL: "http://ollama:11434"}} {
		if _, err := a.CreateAIProvider(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	record := func(daysBefore int, u AIUsage) {
		t.Helper()
		at(daysBefore)
		if err := s.RecordAIUsage(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	record(9, AIUsage{ProviderID: "prov-c", Role: "chat", Model: "sonnet", InputTokens: 1000, OK: true})
	record(2, AIUsage{ProviderID: "prov-o", Role: "categorize", Model: "qwen", InputTokens: 10, OutputTokens: 5, OK: true})
	record(0, AIUsage{ProviderID: "prov-c", Role: "chat", Model: "sonnet", InputTokens: 300, OutputTokens: 20, CacheReadTokens: 200, OK: true})
	record(0, AIUsage{ProviderID: "prov-c", Role: "chat", Model: "sonnet", InputTokens: 100})

	got, err := a.Usage(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	wantUsers := []UsageUser{
		{ID: owner.userID, Name: "plex-a", Role: RoleAdmin, OwnedServers: 1, Libraries: 1, Films: 3, Chats: 3, Collections: 1, AutoApply: 1},
		{ID: member.userID, Name: "plex-m", Role: RoleMember, SharedServers: 1, Libraries: 1, Films: 2, Chats: 1, Playlists: 1},
	}
	if !reflect.DeepEqual(got.Users, wantUsers) {
		t.Errorf("Users = %+v\nwant %+v", got.Users, wantUsers)
	}
	// One server and one library, counted once with the most films.
	if got.Servers != 1 || got.Libraries != 1 || got.Films != 3 || got.Searchable != 3 {
		t.Errorf("Servers, Libraries, Films, Searchable = %d, %d, %d, %d, want 1, 1, 3, 3", got.Servers, got.Libraries, got.Films, got.Searchable)
	}
	wantChats := map[string][]int64{
		ChatNew:            {0, 0, 0, 0, 2, 0, 0},
		ChatFromCollection: {0, 0, 0, 0, 0, 0, 1},
		ChatFromFilm:       {0, 0, 0, 0, 0, 0, 0},
	}
	if !reflect.DeepEqual(got.Chats, wantChats) {
		t.Errorf("Chats = %v, want %v", got.Chats, wantChats)
	}
	if want := []int64{0, 0, 0, 0, 1, 0, 2}; !reflect.DeepEqual(got.Messages, want) {
		t.Errorf("Messages = %v, want %v (chat turns only)", got.Messages, want)
	}
	wantModels := []UsageModel{
		{Provider: "Claude", Model: "sonnet", Tokens: []int64{0, 0, 0, 0, 0, 0, 420}, Calls: 2, FailedCalls: 1, InputTokens: 400, OutputTokens: 20, CacheReadTokens: 200},
		{Provider: "Ollama", Model: "qwen", Tokens: []int64{0, 0, 0, 0, 15, 0, 0}, Calls: 1, InputTokens: 10, OutputTokens: 5},
	}
	if !reflect.DeepEqual(got.Models, wantModels) {
		t.Errorf("Models = %+v\nwant %+v", got.Models, wantModels)
	}
	if want := (UsageVectors{Stored: 3, Bytes: 12, Dimensions: 1}); got.Vectors != want {
		t.Errorf("Vectors = %+v, want %+v", got.Vectors, want)
	}

	// A member has no usage report, and the scope of an admin since
	// disabled reads nothing.
	if _, err := member.Admin(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("member Admin = %v, want ErrNotFound", err)
	}
	other, otherTn := mustUser(t, s, "plex-b", RoleAdmin)
	b := mustAdmin(t, otherTn)
	if err := a.DisableUser(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := b.Usage(ctx, r); err != nil || len(got.Users) != 0 || len(got.Models) != 0 || got.Servers != 0 {
		t.Errorf("Usage of a disabled admin = %+v, %v, want nothing", got, err)
	}
}

// finishJob runs one job of jobType for tn to success at the store's time.
func finishJob(t *testing.T, s *Store, tn *Tenant, jobType string) {
	t.Helper()
	ctx := context.Background()
	if _, err := tn.EnqueueJob(ctx, jobType, nil); err != nil {
		t.Fatal(err)
	}
	run, ok, err := s.ReceiveJob(ctx)
	if err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	if err := s.FinishJob(ctx, run.ID, ""); err != nil {
		t.Fatal(err)
	}
}

func TestUsageReportCountsVectorsOfEarlierModelsApart(t *testing.T) {
	t.Parallel()
	got := usageRows{vectors: []db.AdminUsageVectorsRow{
		{Fingerprint: "new", Vectors: 10, VectorBytes: 1536, InUse: 1},
		{Fingerprint: "old", Vectors: 4, VectorBytes: 3072},
	}}.report(UsageRange{Until: t0, Bucket: time.Hour, Buckets: 1})
	if want := (UsageVectors{Stored: 10, Bytes: 15360, Dimensions: 384, Earlier: 4, EarlierBytes: 12288}); got.Vectors != want {
		t.Errorf("Vectors = %+v, want %+v", got.Vectors, want)
	}
	// Two sizes in use, as while one library moves to a new model: no one
	// dimension to show.
	got = usageRows{vectors: []db.AdminUsageVectorsRow{
		{Fingerprint: "a", Vectors: 1, VectorBytes: 1536, InUse: 1},
		{Fingerprint: "b", Vectors: 1, VectorBytes: 3072, InUse: 1},
	}}.report(UsageRange{Until: t0, Bucket: time.Hour, Buckets: 1})
	if got.Vectors.Dimensions != 0 || got.Vectors.Stored != 2 {
		t.Errorf("Vectors with two models in use = %+v, want 2 stored and no dimension", got.Vectors)
	}
}
