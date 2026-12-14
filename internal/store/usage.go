package store

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/store/internal/db"
)

// UsageRange is the period a usage report covers: Buckets equal buckets,
// each Bucket long, ending at Until.
type UsageRange struct {
	Until   time.Time
	Bucket  time.Duration
	Buckets int
}

// Since is when the period starts.
func (r UsageRange) Since() time.Time { return r.Until.Add(-time.Duration(r.Buckets) * r.Bucket) }

// UsageReport is how the instance is used: who has what now, and what they
// did in a period, bucket by bucket. It holds counts and names only.
type UsageReport struct {
	Users []UsageUser
	// Servers, Libraries, Films and Searchable count each Plex server and
	// library once, however many users have it.
	Servers, Libraries int
	Films, Searchable  int64
	// Chats counts the conversations started in each bucket, by where they
	// were started: ChatNew, ChatFromCollection or ChatFromFilm.
	Chats map[string][]int64
	// Messages counts the messages sent in chat in each bucket.
	Messages []int64
	Models   []UsageModel
	Vectors  UsageVectors
	// Plex counts work with Plex in each bucket: PlexWebhookEvents,
	// PlexFilmsAdded and PlexFilmsRemoved.
	Plex map[string][]int64
	// Active counts the people who used Mithrandir in each bucket, as
	// ActiveOwners (who connected a server they own) and ActiveShared (the
	// rest). ActivePeople counts those active in the period, and
	// ActiveLastWeek those active in its last seven days.
	Active                       map[string][]int64
	ActivePeople, ActiveLastWeek int
	// Proposals are the proposals each model drafted and people decided in
	// the period, most drafted first.
	Proposals []UsageProposals
	Replies   UsageReplies
	// Syncs are the Plex servers with finished syncs queued in the period,
	// each once however many people synced it, by name. Like Replies, a
	// sync is picked by when it was queued, which job_runs indexes.
	Syncs []UsageServerSyncs
	// ChangedInPlex counts the managed collections and playlists, by kind,
	// that a sync found changed or gone in Plex: they wait for a person to
	// sync from or to Plex.
	ChangedInPlex map[string]int64
	// Uncategorized counts the groups of films no auto-categorize run has
	// judged in turned-on libraries, as last counted.
	Uncategorized int64
	// CompactedAt is when the last compaction of the database queued in
	// the period finished, or zero.
	CompactedAt time.Time
}

// UsageServerSyncs sums one Plex server's finished syncs that were queued
// in a period. MachineID tells apart servers Plex gives the same name.
// Median and Longest are how long they took, and LastAt is when the latest
// finished.
type UsageServerSyncs struct {
	MachineID, Name string
	Syncs, Failed   int64
	Median, Longest time.Duration
	LastAt          time.Time
}

// Who was active, for UsageReport.Active.
const (
	ActiveOwners = "owners"
	ActiveShared = "shared"
)

// UsageProposals counts one provider's model's proposals in a period. A
// proposal counts as drafted when it is made and as approved or rejected
// when a person decides it, so the three need not add up.
type UsageProposals struct {
	Provider, Model             string
	Drafted, Approved, Rejected int64
}

// UsageReplies sums the finished replies to the messages sent in a period,
// the messages UsageReport.Messages counts. Median and P90
// are how long half and nine in ten of the replies that worked took, from
// sending the message to the end of the reply. ToolCalls counts the tools
// the chat model asked to call for all of them.
type UsageReplies struct {
	Count, Failed, ToolCalls int64
	Median, P90              time.Duration
}

// Where a conversation was started.
const (
	ChatNew            = "new"
	ChatFromCollection = "collection"
	ChatFromFilm       = "film"
)

// UsageUser is one user and what they have.
type UsageUser struct {
	ID, Name string
	Role     Role
	Disabled bool
	// OwnedServers and SharedServers count the Plex servers the user
	// connected as the owner and as a shared user.
	OwnedServers, SharedServers int
	// Libraries and Films count the user's turned-on libraries and their
	// films.
	Libraries                                int
	Films                                    int64
	Chats, Collections, Playlists, AutoApply int64
}

// UsageModel is one provider's model and its calls in the period.
type UsageModel struct {
	Provider, Model string
	// Tokens counts input plus output tokens in each bucket.
	Tokens                                                         []int64
	Calls, FailedCalls, InputTokens, OutputTokens, CacheReadTokens int64
	// TimedOut counts the failed calls that ran out of time.
	TimedOut int64
}

// UsageVectors sums the stored embedding vectors. Stored and Bytes count
// those a published search index uses; Earlier and EarlierBytes those left
// by a model no index uses, until clean-up deletes them. Dimensions is the
// length of the vectors in use, or 0 when there are none or several.
type UsageVectors struct {
	Stored, Bytes, Earlier, EarlierBytes int64
	Dimensions                           int
}

// Usage reports how the instance is used over r, from one snapshot of the
// database.
func (a *Admin) Usage(ctx context.Context, r UsageRange) (UsageReport, error) {
	var rows usageRows
	err := a.t.s.inReadTx(ctx, func(q *db.Queries) error {
		var err error
		rows, err = readUsage(ctx, q, a.t.userID, r)
		return err
	})
	if err != nil {
		return UsageReport{}, fmt.Errorf("usage: %w", err)
	}
	return rows.report(r), nil
}

type usageRows struct {
	users       []db.AdminUsageUsersRow
	connections []db.AdminUsageConnectionsRow
	libraries   []db.AdminUsageLibrariesRow
	chats       []db.AdminUsageChatStartsRow
	turns       []db.AdminUsageChatTurnsRow
	calls       []db.AdminUsageModelCallsRow
	vectors     []db.AdminUsageVectorsRow
	plex        []db.AdminUsagePlexCountsRow
	replies     []db.AdminUsageChatRepliesRow
	activity    []db.AdminUsageActivityRow
	proposals   []db.AdminUsageProposalsRow
	syncs       []db.AdminUsageSyncsRow
	changed     []db.AdminUsageChangedInPlexRow
	housekeep   db.AdminUsageHousekeepingRow
}

func readUsage(ctx context.Context, q *db.Queries, adminID string, r UsageRange) (usageRows, error) {
	var out usageRows
	var err error
	since, until, bucket := r.Since().UnixMilli(), r.Until.UnixMilli(), r.Bucket.Milliseconds()
	if out.users, err = q.AdminUsageUsers(ctx, adminID); err != nil {
		return out, fmt.Errorf("users: %w", err)
	}
	if out.connections, err = q.AdminUsageConnections(ctx, adminID); err != nil {
		return out, fmt.Errorf("connections: %w", err)
	}
	if out.libraries, err = q.AdminUsageLibraries(ctx, adminID); err != nil {
		return out, fmt.Errorf("libraries: %w", err)
	}
	if out.chats, err = q.AdminUsageChatStarts(ctx, db.AdminUsageChatStartsParams{
		Until: until, BucketMs: bucket, Since: since, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("chats: %w", err)
	}
	if out.turns, err = q.AdminUsageChatTurns(ctx, db.AdminUsageChatTurnsParams{
		Until: until, BucketMs: bucket, Since: since, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("chat messages: %w", err)
	}
	if out.calls, err = q.AdminUsageModelCalls(ctx, db.AdminUsageModelCallsParams{
		Until: until, BucketMs: bucket, Since: since, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("model calls: %w", err)
	}
	if out.vectors, err = q.AdminUsageVectors(ctx, adminID); err != nil {
		return out, fmt.Errorf("vectors: %w", err)
	}
	if out.plex, err = q.AdminUsagePlexCounts(ctx, db.AdminUsagePlexCountsParams{
		Until: until, BucketMs: bucket, Since: since, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("plex counts: %w", err)
	}
	if out.replies, err = q.AdminUsageChatReplies(ctx, db.AdminUsageChatRepliesParams{
		Since: since, Until: until, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("chat replies: %w", err)
	}
	if out.activity, err = q.AdminUsageActivity(ctx, db.AdminUsageActivityParams{
		Until: until, BucketMs: bucket, Since: since, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("activity: %w", err)
	}
	if out.proposals, err = q.AdminUsageProposals(ctx, db.AdminUsageProposalsParams{
		Since: since, Until: until, AdminID: adminID,
	}); err != nil {
		return out, fmt.Errorf("proposals: %w", err)
	}
	if out.syncs, err = q.AdminUsageSyncs(ctx, db.AdminUsageSyncsParams{Since: since, Until: until, AdminID: adminID}); err != nil {
		return out, fmt.Errorf("syncs: %w", err)
	}
	if out.changed, err = q.AdminUsageChangedInPlex(ctx, adminID); err != nil {
		return out, fmt.Errorf("changed in plex: %w", err)
	}
	if out.housekeep, err = q.AdminUsageHousekeeping(ctx, db.AdminUsageHousekeepingParams{
		AdminID: adminID, Since: since, Until: until,
	}); err != nil {
		return out, fmt.Errorf("housekeeping: %w", err)
	}
	return out, nil
}

// report puts the rows together: each user's servers and libraries, each
// server and library once, and each bucket in order from the oldest.
func (u usageRows) report(r UsageRange) UsageReport {
	out := UsageReport{
		Chats:    map[string][]int64{ChatNew: make([]int64, r.Buckets), ChatFromCollection: make([]int64, r.Buckets), ChatFromFilm: make([]int64, r.Buckets)},
		Messages: make([]int64, r.Buckets),
		Plex:     map[string][]int64{},
	}
	u.people(&out)
	slot := bucketSlot(r)
	for _, c := range u.chats {
		if s := slot(c.Bucket); s >= 0 && out.Chats[c.StartedFrom] != nil {
			out.Chats[c.StartedFrom][s] += c.Chats
		}
	}
	for _, t := range u.turns {
		if s := slot(t.Bucket); s >= 0 {
			out.Messages[s] += t.Turns
		}
	}
	for _, kind := range []string{PlexWebhookEvents, PlexFilmsAdded, PlexFilmsRemoved} {
		out.Plex[kind] = make([]int64, r.Buckets)
	}
	for _, c := range u.plex {
		if s := slot(c.Bucket); s >= 0 && out.Plex[c.Kind] != nil {
			out.Plex[c.Kind][s] += c.N
		}
	}
	out.Models = u.models(r)
	out.Vectors = u.vectorTotals()
	u.active(&out, r)
	out.Proposals = u.proposalsByModel()
	out.Replies = u.replyTotals()
	out.Syncs = u.serverSyncs()
	out.ChangedInPlex = map[string]int64{}
	for _, c := range u.changed {
		out.ChangedInPlex[c.Kind] += c.Outputs
	}
	out.Uncategorized = u.housekeep.Uncategorized
	if u.housekeep.CompactedAt > 0 {
		out.CompactedAt = fromMillis(u.housekeep.CompactedAt)
	}
	return out
}

// serverSyncs sums the syncs of each Plex server, by name and then
// machine identifier.
func (u usageRows) serverSyncs() []UsageServerSyncs {
	took := map[string][]int64{}
	byServer := map[string]*UsageServerSyncs{}
	for _, row := range u.syncs {
		sv := byServer[row.MachineIdentifier]
		if sv == nil {
			sv = &UsageServerSyncs{MachineID: row.MachineIdentifier}
			byServer[row.MachineIdentifier] = sv
		}
		sv.Name = cmp.Or(sv.Name, row.ServerName, row.MachineIdentifier)
		sv.Syncs++
		if JobStatus(row.Status) != JobSucceeded {
			sv.Failed++
		}
		took[row.MachineIdentifier] = append(took[row.MachineIdentifier], row.TookMs)
		if at := fromMillis(row.FinishedAt); at.After(sv.LastAt) {
			sv.LastAt = at
		}
	}
	out := make([]UsageServerSyncs, 0, len(byServer))
	for id, sv := range byServer {
		ms := took[id]
		slices.Sort(ms)
		sv.Median = time.Duration(ms[(len(ms)+1)/2-1]) * time.Millisecond
		sv.Longest = time.Duration(ms[len(ms)-1]) * time.Millisecond
		out = append(out, *sv)
	}
	slices.SortFunc(out, func(a, b UsageServerSyncs) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.MachineID, b.MachineID))
	})
	return out
}

// active counts the people active in each bucket and in the period. It
// needs out.Users filled in, to tell owners from the rest.
func (u usageRows) active(out *UsageReport, r UsageRange) {
	owner := map[string]bool{}
	for _, p := range out.Users {
		owner[p.ID] = p.OwnedServers > 0
	}
	out.Active = map[string][]int64{ActiveOwners: make([]int64, r.Buckets), ActiveShared: make([]int64, r.Buckets)}
	slot := bucketSlot(r)
	period, week := map[string]bool{}, map[string]bool{}
	for _, a := range u.activity {
		s := slot(a.Bucket)
		if s < 0 {
			continue
		}
		who := ActiveShared
		if owner[a.UserID] {
			who = ActiveOwners
		}
		out.Active[who][s]++
		period[a.UserID] = true
		if time.Duration(a.Bucket+1)*r.Bucket <= 7*24*time.Hour {
			week[a.UserID] = true
		}
	}
	out.ActivePeople, out.ActiveLastWeek = len(period), len(week)
}

// proposalsByModel sums each model's proposals, most drafted first.
func (u usageRows) proposalsByModel() []UsageProposals {
	byModel := map[[2]string]int{}
	var out []UsageProposals
	for _, p := range u.proposals {
		key := [2]string{p.Provider, p.Model}
		i, ok := byModel[key]
		if !ok {
			i = len(out)
			byModel[key] = i
			out = append(out, UsageProposals{Provider: p.Provider, Model: p.Model})
		}
		m := &out[i]
		switch p.Kind {
		case "proposal_drafted":
			m.Drafted += p.N
		case "proposal_approved":
			m.Approved += p.N
		case "proposal_rejected":
			m.Rejected += p.N
		}
	}
	slices.SortStableFunc(out, func(a, b UsageProposals) int { return cmp.Compare(b.Drafted, a.Drafted) })
	return out
}

// replyTotals counts the chat replies and how long those that worked took.
func (u usageRows) replyTotals() UsageReplies {
	var out UsageReplies
	var took []int64
	for _, r := range u.replies {
		out.Count++
		out.ToolCalls += r.ToolCalls
		if r.Status != "succeeded" {
			out.Failed++
			continue
		}
		took = append(took, r.TookMs)
	}
	if len(took) > 0 {
		slices.Sort(took)
		rank := func(p int) time.Duration {
			return time.Duration(took[(len(took)*p+99)/100-1]) * time.Millisecond
		}
		out.Median, out.P90 = rank(50), rank(90)
	}
	return out
}

// bucketSlot returns a function that turns a bucket counted back from
// r.Until into its place from the oldest, or -1 for one outside r.
func bucketSlot(r UsageRange) func(bucket int64) int {
	return func(bucket int64) int {
		if bucket < 0 || bucket >= int64(r.Buckets) {
			return -1
		}
		return r.Buckets - 1 - int(bucket)
	}
}

// people fills in the users with their servers and libraries, and counts
// each server and library once.
func (u usageRows) people(out *UsageReport) {
	byID := map[string]int{}
	for _, row := range u.users {
		byID[row.ID] = len(out.Users)
		out.Users = append(out.Users, UsageUser{
			ID: row.ID, Name: cmp.Or(row.DisplayName, row.Username), Role: Role(row.Role), Disabled: row.Status == "disabled",
			Chats: row.Chats, Collections: row.Collections, Playlists: row.Playlists, AutoApply: row.AutoApply,
		})
	}
	servers := map[string]bool{}
	for _, c := range u.connections {
		servers[c.MachineIdentifier] = true
		i, ok := byID[c.UserID]
		switch {
		case !ok:
		case c.Role == "owner":
			out.Users[i].OwnedServers++
		default:
			out.Users[i].SharedServers++
		}
	}
	out.Servers = len(servers)

	// Users of one server each have their own copy of its libraries; the
	// one with the most films stands for it.
	type library struct{ films, searchable int64 }
	libraries := map[[2]string]library{}
	for _, l := range u.libraries {
		if i, ok := byID[l.UserID]; ok {
			out.Users[i].Libraries++
			out.Users[i].Films += l.Films
		}
		key := [2]string{l.MachineIdentifier, l.SectionKey}
		have := libraries[key]
		libraries[key] = library{max(have.films, l.Films), max(have.searchable, l.Searchable)}
	}
	out.Libraries = len(libraries)
	for _, l := range libraries {
		out.Films += l.films
		out.Searchable += l.searchable
	}
}

// models sums the calls of each provider's model, most tokens first, so the
// busiest models get the first colours.
func (u usageRows) models(r UsageRange) []UsageModel {
	slot := bucketSlot(r)
	byModel := map[[2]string]*UsageModel{}
	for _, c := range u.calls {
		key := [2]string{c.ProviderName, c.Model}
		m := byModel[key]
		if m == nil {
			m = &UsageModel{Provider: c.ProviderName, Model: c.Model, Tokens: make([]int64, r.Buckets)}
			byModel[key] = m
		}
		if s := slot(c.Bucket); s >= 0 {
			m.Tokens[s] += c.InputTokens + c.OutputTokens
		}
		m.Calls += c.Calls
		m.FailedCalls += c.FailedCalls
		m.InputTokens += c.InputTokens
		m.OutputTokens += c.OutputTokens
		m.CacheReadTokens += c.CacheReadTokens
		m.TimedOut += c.TimedOut
	}
	out := make([]UsageModel, 0, len(byModel))
	for _, m := range byModel {
		out = append(out, *m)
	}
	slices.SortFunc(out, func(a, b UsageModel) int {
		return cmp.Or(cmp.Compare(b.InputTokens+b.OutputTokens, a.InputTokens+a.OutputTokens),
			cmp.Compare(a.Provider, b.Provider), cmp.Compare(a.Model, b.Model))
	})
	return out
}

// vectorTotals sums the vectors in use and those of earlier models.
func (u usageRows) vectorTotals() UsageVectors {
	var out UsageVectors
	sizes := map[int64]bool{}
	for _, v := range u.vectors {
		if v.InUse == 0 {
			out.Earlier += v.Vectors
			out.EarlierBytes += v.Vectors * v.VectorBytes
			continue
		}
		out.Stored += v.Vectors
		out.Bytes += v.Vectors * v.VectorBytes
		sizes[v.VectorBytes] = true
	}
	if len(sizes) == 1 {
		for size := range sizes {
			out.Dimensions = int(size / 4)
		}
	}
	return out
}
