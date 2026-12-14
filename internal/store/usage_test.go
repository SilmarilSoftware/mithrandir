package store

import (
	"context"
	"errors"
	"reflect"
	"regexp"
	"strconv"
	"strings"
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

func TestUsageReportActivityProposalsAndReplies(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	_, owner := mustUser(t, s, "plex-a", RoleAdmin)
	_, member := mustUser(t, s, "plex-m", RoleMember)
	a := mustAdmin(t, owner)
	mustConnection(t, owner, "conn-a")
	day := t0.Truncate(24 * time.Hour)
	r := UsageRange{Until: day.Add(24 * time.Hour), Bucket: 24 * time.Hour, Buckets: 14}
	at := func(daysBefore int, d time.Duration) { *now = day.Add(-time.Duration(daysBefore)*24*time.Hour + d) }

	// The owner was on today and two days ago, twice that day; the member
	// only nine days ago, outside the last week.
	sessionAt := func(tn *Tenant, token string) {
		t.Helper()
		if _, err := tn.CreateSession(ctx, NewSession{
			TokenHash: hash(token), CSRFSealed: []byte("c"), IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
	}
	at(0, time.Hour)
	sessionAt(owner, "o-0")
	at(2, time.Hour)
	sessionAt(owner, "o-2a")
	at(2, 5*time.Hour)
	sessionAt(owner, "o-2b")
	at(9, time.Hour)
	sessionAt(member, "m-9")

	// Three replies: one took 2s and called two tools, one 10s, one failed.
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-c", Type: "anthropic", Name: "Claude"}); err != nil {
		t.Fatal(err)
	}
	reply := func(took time.Duration, tools int, failure string) {
		t.Helper()
		at(1, 0)
		if _, err := owner.EnqueueJob(ctx, "chat.turn", nil); err != nil {
			t.Fatal(err)
		}
		run, ok, err := s.ReceiveJob(ctx)
		if err != nil || !ok {
			t.Fatalf("ReceiveJob = %v, %v", ok, err)
		}
		u := AIUsage{ProviderID: "prov-c", Role: "chat", Model: "sonnet", OK: failure == "", ToolCalls: tools}
		if failure != "" {
			u.Failure = "timeout"
		}
		if err := s.RecordAIUsage(WithJobRun(ctx, run.ID), u); err != nil {
			t.Fatal(err)
		}
		at(1, took)
		if err := s.FinishJob(ctx, run.ID, failure); err != nil {
			t.Fatal(err)
		}
	}
	reply(2*time.Second, 2, "")
	reply(10*time.Second, 0, "")
	reply(time.Minute, 1, "timed out")
	// A message sent just before the period is in neither its messages nor
	// its replies, though the reply finished inside it.
	*now = r.Since().Add(-time.Second)
	if _, err := owner.EnqueueJob(ctx, "chat.turn", nil); err != nil {
		t.Fatal(err)
	}
	early, ok, err := s.ReceiveJob(ctx)
	if err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	*now = r.Since().Add(5 * time.Second)
	if err := s.FinishJob(ctx, early.ID, ""); err != nil {
		t.Fatal(err)
	}

	// Proposals as the triggers count them: one model's in the period, and
	// a draft from before it.
	for _, c := range []struct {
		daysBefore  int
		kind, model string
		n           int
	}{
		{1, "proposal_drafted", "haiku", 4}, {1, "proposal_approved", "haiku", 3}, {0, "proposal_rejected", "haiku", 1},
		{0, "proposal_drafted", "sonnet", 5}, {20, "proposal_drafted", "sonnet", 9},
	} {
		at(c.daysBefore, 0)
		if _, err := s.db.Exec(`INSERT INTO usage_counts (hour, kind, provider, model, n) VALUES (?, ?, 'Claude', ?, ?)`,
			now.UnixMilli(), c.kind, c.model, c.n); err != nil {
			t.Fatal(err)
		}
	}

	rep, err := a.Usage(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	owners, shared := make([]int64, 14), make([]int64, 14)
	owners[13], owners[11], shared[4] = 1, 1, 1
	if want := map[string][]int64{ActiveOwners: owners, ActiveShared: shared}; !reflect.DeepEqual(rep.Active, want) {
		t.Errorf("Active = %v, want %v", rep.Active, want)
	}
	if rep.ActivePeople != 2 || rep.ActiveLastWeek != 1 {
		t.Errorf("active in the period %d and last week %d, want 2 and 1", rep.ActivePeople, rep.ActiveLastWeek)
	}
	wantProposals := []UsageProposals{
		{Provider: "Claude", Model: "sonnet", Drafted: 5},
		{Provider: "Claude", Model: "haiku", Drafted: 4, Approved: 3, Rejected: 1},
	}
	if !reflect.DeepEqual(rep.Proposals, wantProposals) {
		t.Errorf("Proposals = %+v, want %+v", rep.Proposals, wantProposals)
	}
	if want := (UsageReplies{Count: 3, Failed: 1, ToolCalls: 3, Median: 2 * time.Second, P90: 10 * time.Second}); rep.Replies != want {
		t.Errorf("Replies = %+v, want %+v", rep.Replies, want)
	}
	var messages int64
	for _, n := range rep.Messages {
		messages += n
	}
	if messages != rep.Replies.Count {
		t.Errorf("%d messages sent and %d replies to them, want the same", messages, rep.Replies.Count)
	}
	if len(rep.Models) != 1 || rep.Models[0].FailedCalls != 1 || rep.Models[0].TimedOut != 1 {
		t.Errorf("Models = %+v, want one failed call that timed out", rep.Models)
	}
}

func TestUsageRepliesTakeTheMedianAndSlowestTenthOfThoseThatWorked(t *testing.T) {
	t.Parallel()
	var replies []db.AdminUsageChatRepliesRow
	for i := int64(1); i <= 20; i++ {
		replies = append(replies, db.AdminUsageChatRepliesRow{TookMs: i * 1000, Status: "succeeded", ToolCalls: 1})
	}
	replies = append(replies, db.AdminUsageChatRepliesRow{TookMs: 999_000, Status: "failed"})
	got := usageRows{replies: replies}.report(UsageRange{Until: t0, Bucket: time.Hour, Buckets: 1}).Replies
	if want := (UsageReplies{Count: 21, Failed: 1, ToolCalls: 20, Median: 10 * time.Second, P90: 18 * time.Second}); got != want {
		t.Errorf("Replies = %+v, want %+v", got, want)
	}
}

// TestUsageQueriesWalkEachUsersRows checks that the usage report finds job
// runs and active hours through each user's index of them by time, never by
// scanning every row: an instance keeps a year of them.
func TestUsageQueriesWalkEachUsersRows(t *testing.T) {
	t.Parallel()
	s := openTest(t, nil)
	param := regexp.MustCompile(`\?(\d+)`)
	scan := regexp.MustCompile(`^SCAN (j|h|job_runs|user_activity)\b`)
	checked := 0
	for name, sql := range generatedQueries(t) {
		if !strings.HasPrefix(name, "AdminUsage") {
			continue
		}
		checked++
		n := 0
		for _, m := range param.FindAllStringSubmatch(sql, -1) {
			if v, _ := strconv.Atoi(m[1]); v > n {
				n = v
			}
		}
		for _, step := range planSteps(t, s, sql, make([]any, n)) {
			if scan.MatchString(step) {
				t.Errorf("%s: %s; join from users with CROSS JOIN to walk each user's rows", name, step)
			}
		}
	}
	if checked < 10 {
		t.Fatalf("checked %d usage queries, want them all", checked)
	}
}

func TestUsageReportSyncsChangesInPlexAndHousekeeping(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	ownerUser, owner := mustUser(t, s, "plex-a", RoleAdmin)
	a := mustAdmin(t, owner)
	lib, _ := mustLibraryItems(t, owner, "conn-a", "Alpha", "Beta", "Gamma")
	day := t0.Truncate(24 * time.Hour)
	r := UsageRange{Until: day.Add(24 * time.Hour), Bucket: 24 * time.Hour, Buckets: 7}

	// Three adopted collections; the next sync finds one changed, one as it
	// was and one gone from Plex.
	col := func(key string, items ...string) CatalogCollection {
		return CatalogCollection{RatingKey: key, Title: "Collection " + key, ItemRatingKeys: items}
	}
	if _, err := owner.FinishLibrarySync(ctx, lib.ID, "sync-1", day, []CatalogCollection{col("70", "a", "b"), col("71", "c"), col("72", "a")}); err != nil {
		t.Fatal(err)
	}
	for key, items := range map[string][]string{"70": {"a", "b"}, "71": {"c"}, "72": {"a"}} {
		if _, err := owner.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "collection", RatingKey: key, Title: "Collection " + key, ItemRatingKeys: items}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := owner.SaveLibraryItems(ctx, lib.ID, "sync-2", []CatalogItem{
		{RatingKey: "a", MediaType: "movie", Title: "Alpha"}, {RatingKey: "b", MediaType: "movie", Title: "Beta"}, {RatingKey: "c", MediaType: "movie", Title: "Gamma"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := owner.FinishLibrarySync(ctx, lib.ID, "sync-2", day.Add(time.Hour), []CatalogCollection{col("70", "a", "b", "c"), col("71", "c")}); err != nil {
		t.Fatal(err)
	}

	// Three syncs of the server: two whole, one failed, and one of the
	// library, which a webhook queues.
	*now = day.Add(2 * time.Hour)
	sync := func(jobType, payload string, took time.Duration, failure string) {
		t.Helper()
		if _, err := owner.EnqueueJob(ctx, jobType, []byte(payload)); err != nil {
			t.Fatal(err)
		}
		run, ok, err := s.ReceiveJob(ctx)
		if err != nil || !ok {
			t.Fatalf("ReceiveJob = %v, %v", ok, err)
		}
		*now = now.Add(took)
		if err := s.FinishJob(ctx, run.ID, failure); err != nil {
			t.Fatal(err)
		}
	}
	sync("plex.sync", "conn-a", 3*time.Second, "")
	sync("plex.sync", "conn-a", 9*time.Second, "plex did not answer")
	sync("plex.sync_library", lib.ID, time.Second, "")
	// A second server Plex gives the same name, and a sync of it queued a
	// second before the period that finishes inside it, which counts in
	// the period before: syncs are picked by when they were queued.
	mustConnection(t, owner, "conn-b")
	if _, err := s.db.Exec(`UPDATE plex_connections SET name = 'Home'`); err != nil {
		t.Fatal(err)
	}
	sync("plex.sync", "conn-b", 2*time.Second, "")
	afterSyncs := *now
	*now = r.Since().Add(-time.Second)
	sync("plex.sync", "conn-b", 6*time.Second, "")
	*now = afterSyncs

	// A compaction, and groups no categorize run has judged yet.
	*now = day.Add(3 * time.Hour)
	if _, _, err := a.StartCompact(ctx); err != nil {
		t.Fatal(err)
	}
	run, ok, err := s.ReceiveJob(ctx)
	if err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	if err := s.FinishJob(ctx, run.ID, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`INSERT INTO categorize_summaries (library_id, user_id, inputs, unjudged, judged_before, next_groups, computed_at)
		VALUES (?, ?, 0, 12, 3, '[]', 0)`, lib.ID, ownerUser.ID); err != nil {
		t.Fatal(err)
	}

	rep, err := a.Usage(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	lastA := day.Add(2*time.Hour + 3*time.Second + 9*time.Second + time.Second)
	want := []UsageServerSyncs{{
		MachineID: "pms-conn-a", Name: "Home", Syncs: 3, Failed: 1, Median: 3 * time.Second, Longest: 9 * time.Second, LastAt: lastA,
	}, {
		MachineID: "pms-conn-b", Name: "Home", Syncs: 1, Median: 2 * time.Second, Longest: 2 * time.Second, LastAt: lastA.Add(2 * time.Second),
	}}
	if !reflect.DeepEqual(rep.Syncs, want) {
		t.Errorf("Syncs = %+v, want %+v", rep.Syncs, want)
	}
	if want := map[string]int64{"collection": 2}; !reflect.DeepEqual(rep.ChangedInPlex, want) {
		t.Errorf("ChangedInPlex = %v, want %v: one changed and one gone", rep.ChangedInPlex, want)
	}
	if rep.Uncategorized != 12 || !rep.CompactedAt.Equal(day.Add(3*time.Hour)) {
		t.Errorf("Uncategorized %d, CompactedAt %v; want 12 and %v", rep.Uncategorized, rep.CompactedAt, day.Add(3*time.Hour))
	}
}
