package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"
)

// usageCount is one usage_counts row.
type usageCount struct {
	Hour            time.Time
	Kind            string
	Provider, Model string
	N               int64
}

func usageCountRows(t *testing.T, s *Store) []usageCount {
	t.Helper()
	rows, err := s.db.Query(`SELECT hour, kind, provider, model, n FROM usage_counts ORDER BY hour, kind, provider, model`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []usageCount
	for rows.Next() {
		var c usageCount
		var hour int64
		if err := rows.Scan(&hour, &c.Kind, &c.Provider, &c.Model, &c.N); err != nil {
			t.Fatal(err)
		}
		c.Hour = time.UnixMilli(hour).UTC()
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func activeHours(t *testing.T, s *Store, userID string) []time.Time {
	t.Helper()
	rows, err := s.db.Query(`SELECT hour FROM user_activity WHERE user_id = ? ORDER BY hour`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []time.Time
	for rows.Next() {
		var hour int64
		if err := rows.Scan(&hour); err != nil {
			t.Fatal(err)
		}
		out = append(out, time.UnixMilli(hour).UTC())
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUsageHistoryRecordsWhatTheAppDid(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	ownerUser, owner := mustUser(t, s, "plex-a", RoleAdmin)
	a := mustAdmin(t, owner)
	lib, items := mustLibraryItems(t, owner, "conn-a", "Alpha", "Beta")
	first := t0.Truncate(time.Hour)
	next := first.Add(time.Hour)

	// A session started in one hour and seen twice in the next.
	*now = first.Add(10 * time.Minute)
	sess, err := owner.CreateSession(ctx, NewSession{
		TokenHash: hash("tok"), CSRFSealed: []byte("c"), IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(24 * time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []time.Duration{70, 80} {
		*now = first.Add(m * time.Minute)
		if err := owner.TouchSession(ctx, sess.ID, now.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := activeHours(t, s, ownerUser.ID), []time.Time{first, next}; !reflect.DeepEqual(got, want) {
		t.Errorf("active hours = %v, want %v", got, want)
	}

	// A run before any model is picked names none; later runs name the
	// model of their role when they began.
	noModel, err := owner.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-c", Type: "anthropic", Name: "Claude"}); err != nil {
		t.Fatal(err)
	}
	for role, model := range map[string]string{"categorize": "haiku", "chat": "sonnet"} {
		if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: role, ProviderID: "prov-c", Model: model}); err != nil {
			t.Fatal(err)
		}
	}
	auto, err := owner.CreateProposalRun(ctx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	// A job's run keeps the categorize model the job last called, even if
	// an admin picked another while it judged.
	jobCtx := WithJobRun(ctx, "job-categorize")
	if err := s.RecordAIUsage(jobCtx, AIUsage{ProviderID: "prov-c", Role: "categorize", Model: "haiku-old", OK: true}); err != nil {
		t.Fatal(err)
	}
	judged, err := owner.CreateProposalRun(jobCtx, lib.ID, "auto")
	if err != nil {
		t.Fatal(err)
	}
	// A chat draft keeps the model that wrote it, even if an admin picks
	// another before the person sends it to review.
	conv, err := owner.CreateConversation(ctx, lib.ID, "Picks")
	if err != nil {
		t.Fatal(err)
	}
	reply, err := owner.AppendChatMessage(ctx, NewChatMessage{ConversationID: conv.ID, Role: "assistant", Text: "Here are some."})
	if err != nil {
		t.Fatal(err)
	}
	// The turn called the model chat used before an admin switched it to
	// sonnet mid-turn; the draft is that model's.
	turnCtx := WithJobRun(ctx, "job-turn")
	if err := s.RecordAIUsage(turnCtx, AIUsage{ProviderID: "prov-c", Role: "chat", Model: "sonnet-old", OK: true}); err != nil {
		t.Fatal(err)
	}
	draft, err := owner.SaveChatDraft(turnCtx, conv.ID, reply.ID, json.RawMessage(`{"title":"Picks"}`))
	if err != nil {
		t.Fatal(err)
	}
	// Outside a turn that called a model, a draft is the chat role's.
	if _, err := owner.SaveChatDraft(ctx, conv.ID, reply.ID, json.RawMessage(`{"title":"More"}`)); err != nil {
		t.Fatal(err)
	}
	var roleDraft string
	if err := s.db.QueryRow(`SELECT model FROM chat_proposals WHERE draft ->> 'title' = 'More'`).Scan(&roleDraft); err != nil || roleDraft != "sonnet" {
		t.Errorf("draft outside a turn by %q, %v; want the chat role's sonnet", roleDraft, err)
	}
	if err := a.SetAIRoleModel(ctx, AIRoleModel{Role: "chat", ProviderID: "prov-c", Model: "opus"}); err != nil {
		t.Fatal(err)
	}
	staged, _, err := owner.StageChatDraft(ctx, draft.ID, NewProposal{Type: "genre", Title: "Picks", Target: "playlist", ItemIDs: items[:1]})
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][2]string{noModel.ID: {"", ""}, auto.ID: {"Claude", "haiku"}, judged.ID: {"Claude", "haiku-old"}, staged.RunID: {"Claude", "sonnet-old"}} {
		var got [2]string
		if err := s.db.QueryRow(`SELECT provider, model FROM proposal_runs WHERE id = ?`, id).Scan(&got[0], &got[1]); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("run %s drafted by %q, want %q", id, got, want)
		}
	}

	// Four drafts: one approved, one rejected, one left staged, and one
	// approved, then rejected, then approved again, each decision counted.
	// Moving a decided proposal on (approved to applying) counts nothing.
	var drafts []Proposal
	for _, title := range []string{"One", "Two", "Three", "Four"} {
		p, err := owner.CreateProposal(ctx, NewProposal{RunID: auto.ID, Type: "series", Title: title, Target: "collection", ItemIDs: items})
		if err != nil {
			t.Fatal(err)
		}
		drafts = append(drafts, p)
	}
	for _, step := range []struct{ id, from, to string }{
		{drafts[0].ID, "staged", "approved"}, {drafts[0].ID, "approved", "applying"}, {drafts[1].ID, "staged", "rejected"},
		{drafts[3].ID, "staged", "approved"}, {drafts[3].ID, "approved", "rejected"}, {drafts[3].ID, "rejected", "approved"},
	} {
		if err := owner.SetProposalState(ctx, step.id, step.from, step.to); err != nil {
			t.Fatal(err)
		}
	}

	// Two webhook events and two rounds of writes to Plex.
	if err := a.SavePlexWebhook(ctx, []byte("sealed")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := s.TouchPlexWebhook(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CountPlexWrites(ctx, 3, 1); err != nil {
		t.Fatal(err)
	}
	if err := s.CountPlexWrites(ctx, 2, 0); err != nil {
		t.Fatal(err)
	}

	want := []usageCount{
		{next, "plex_added", "", "", 5},
		{next, "plex_removed", "", "", 1},
		{next, "plex_webhook", "", "", 2},
		{next, "proposal_approved", "Claude", "haiku", 3},
		{next, "proposal_drafted", "Claude", "haiku", 4},
		{next, "proposal_drafted", "Claude", "sonnet-old", 1},
		{next, "proposal_rejected", "Claude", "haiku", 2},
	}
	if got := usageCountRows(t, s); !reflect.DeepEqual(got, want) {
		t.Errorf("usage counts =\n%+v\nwant\n%+v", got, want)
	}
	rep, err := a.Usage(ctx, UsageRange{Until: next.Add(time.Hour), Bucket: time.Hour, Buckets: 2})
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string][]int64{PlexWebhookEvents: {0, 2}, PlexFilmsAdded: {0, 5}, PlexFilmsRemoved: {0, 1}}; !reflect.DeepEqual(rep.Plex, want) {
		t.Errorf("report's Plex counts = %v, want %v", rep.Plex, want)
	}
}

func TestUsageRetention(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := openIdentity(t)
	_, owner := mustUser(t, s, "plex-a", RoleAdmin)
	_, member := mustUser(t, s, "plex-m", RoleMember)
	a := mustAdmin(t, owner)

	if days, err := a.UsageRetentionDays(ctx); err != nil || days != DefaultUsageRetentionDays {
		t.Fatalf("retention = %d (%v), want %d until an admin picks one", days, err, DefaultUsageRetentionDays)
	}
	for _, days := range []int{MinUsageRetentionDays, 0, 730} {
		if err := a.SetUsageRetentionDays(ctx, days); err != nil {
			t.Fatalf("set %d days: %v", days, err)
		}
		if got, err := s.UsageRetentionDays(ctx); err != nil || got != days {
			t.Errorf("retention = %d (%v), want %d", got, err, days)
		}
	}
	for _, days := range []int{MinUsageRetentionDays - 1, -1} {
		if err := a.SetUsageRetentionDays(ctx, days); err == nil {
			t.Errorf("set %d days: no error, want a refusal", days)
		}
	}
	if _, err := member.Admin(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("member Admin() = %v, want ErrNotFound", err)
	}
	// The scope of an admin since disabled neither reads nor sets it.
	other, otherTn := mustUser(t, s, "plex-b", RoleAdmin)
	b := mustAdmin(t, otherTn)
	if err := a.DisableUser(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if days, err := b.UsageRetentionDays(ctx); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin's retention = %d, %v; want ErrNotFound", days, err)
	}
	if err := b.SetUsageRetentionDays(ctx, 180); !errors.Is(err, ErrNotFound) {
		t.Errorf("disabled admin set retention: %v, want ErrNotFound", err)
	}
}

func TestPruneUsageDeletesHistoryPastTheRetention(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, now := openIdentity(t)
	ownerUser, owner := mustUser(t, s, "plex-a", RoleAdmin)
	a := mustAdmin(t, owner)
	if _, err := a.CreateAIProvider(ctx, AIProvider{ID: "prov-c", Type: "anthropic", Name: "Claude"}); err != nil {
		t.Fatal(err)
	}
	if err := a.SetUsageRetentionDays(ctx, MinUsageRetentionDays); err != nil {
		t.Fatal(err)
	}
	lib, err := owner.SaveLibrary(ctx, mustConnection(t, owner, "conn-a").ID, "1", "Movies", "movie", true)
	if err != nil {
		t.Fatal(err)
	}
	// One of each kind of history at each age, recorded at that time.
	record := func(daysAgo int) {
		t.Helper()
		*now = t0.Add(-time.Duration(daysAgo) * 24 * time.Hour)
		if err := s.RecordAIUsage(ctx, AIUsage{ProviderID: "prov-c", Role: "chat", Model: "sonnet", InputTokens: 10, OK: true}); err != nil {
			t.Fatal(err)
		}
		if err := s.CountPlexWrites(ctx, 1, 0); err != nil {
			t.Fatal(err)
		}
		if _, err := owner.CreateSession(ctx, NewSession{
			TokenHash: hash(now.String()), CSRFSealed: []byte("c"), IdleExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := owner.AdoptOutput(ctx, Adoption{LibraryID: lib.ID, Kind: "playlist", RatingKey: fmt.Sprint(daysAgo), Title: "Old"}); err != nil {
			t.Fatal(err)
		}
	}
	record(MinUsageRetentionDays + 1)
	record(MinUsageRetentionDays - 1)
	*now = t0

	tokens := func() int64 {
		t.Helper()
		b, err := s.AITokenBudget(ctx, "prov-c", time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		return b.Used
	}
	n, err := s.PruneUsage(ctx)
	if err != nil || n != 4 {
		t.Fatalf("PruneUsage = %d, %v; want 4 rows: a model call, an active hour, a count and a change", n, err)
	}
	if got, err := owner.Activity(ctx, everywhere(t, owner, 10)); err != nil || len(got) != 1 || got[0].At.Before(t0.Add(-MinUsageRetentionDays*24*time.Hour)) {
		t.Errorf("activity left = %+v, %v; want only the change inside the retention", got, err)
	}
	if got := tokens(); got != 10 {
		t.Errorf("tokens left = %d, want 10 from the call inside the retention", got)
	}
	if got := activeHours(t, s, ownerUser.ID); len(got) != 1 || got[0].Before(t0.Add(-MinUsageRetentionDays*24*time.Hour)) {
		t.Errorf("active hours left = %v, want only the one inside the retention", got)
	}
	if got := usageCountRows(t, s); len(got) != 1 {
		t.Errorf("counts left = %+v, want only the one inside the retention", got)
	}

	// Keeping history for good prunes nothing.
	record(1000)
	*now = t0
	if err := a.SetUsageRetentionDays(ctx, 0); err != nil {
		t.Fatal(err)
	}
	if n, err := s.PruneUsage(ctx); err != nil || n != 0 {
		t.Errorf("PruneUsage with no retention = %d, %v; want 0", n, err)
	}
	if got := tokens(); got != 20 {
		t.Errorf("tokens left = %d, want 20", got)
	}
}
