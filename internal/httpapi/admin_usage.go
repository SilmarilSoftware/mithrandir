package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

type usageInput struct {
	Days      int `query:"days" enum:"7,30,90,365" default:"30" doc:"How many days back the period goes. 7 and 30 are counted by day, 90 and 365 by week"`
	UTCOffset int `query:"utcOffset" minimum:"-840" maximum:"840" default:"0" doc:"The viewer's offset from UTC in minutes, so days start at their midnight"`
}

type usageTotals struct {
	Users       int   `json:"users" doc:"Active users"`
	Owners      int   `json:"owners" doc:"Active users who own a Plex server they connected"`
	SharedUsers int   `json:"sharedUsers" doc:"Active users whose connected servers are all shared with them"`
	Servers     int   `json:"servers" doc:"Plex servers connected, each counted once"`
	Libraries   int   `json:"libraries" doc:"Turned-on libraries, each counted once however many users have it"`
	Films       int64 `json:"films" doc:"Films in those libraries"`
	Searchable  int64 `json:"searchable" doc:"Films the published search indexes hold"`
	Collections int64 `json:"collections" doc:"Collections Mithrandir manages"`
	Playlists   int64 `json:"playlists" doc:"Playlists Mithrandir manages"`
	AutoApply   int64 `json:"autoApply" doc:"Managed collections that add new films that fit by themselves"`
	Chats       int64 `json:"chats" doc:"Conversations people have, whenever started"`
}

type usageUser struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Role          string `json:"role" enum:"admin,member"`
	Disabled      bool   `json:"disabled"`
	OwnedServers  int    `json:"ownedServers" doc:"Plex servers the user connected as their owner"`
	SharedServers int    `json:"sharedServers" doc:"Plex servers the user connected as a shared user"`
	Libraries     int    `json:"libraries" doc:"The user's turned-on libraries"`
	Films         int64  `json:"films"`
	Chats         int64  `json:"chats"`
	Collections   int64  `json:"collections"`
	Playlists     int64  `json:"playlists"`
	AutoApply     int64  `json:"autoApply"`
}

type usageChats struct {
	New            []int64 `json:"new" doc:"Conversations started in a new chat, per bucket"`
	FromCollection []int64 `json:"fromCollection" doc:"Conversations started from a collection, per bucket"`
	FromFilm       []int64 `json:"fromFilm" doc:"Conversations started from a film, per bucket"`
	Messages       []int64 `json:"messages" doc:"Messages sent in chat, per bucket"`
}

type usageModel struct {
	Provider        string  `json:"provider"`
	Model           string  `json:"model"`
	Tokens          []int64 `json:"tokens" doc:"Input plus output tokens, per bucket"`
	Calls           int64   `json:"calls"`
	FailedCalls     int64   `json:"failedCalls"`
	InputTokens     int64   `json:"inputTokens" doc:"Every input token, including those read from the prompt cache"`
	OutputTokens    int64   `json:"outputTokens"`
	CacheReadTokens int64   `json:"cacheReadTokens" doc:"Input tokens read from the host's prompt cache"`
	TimedOut        int64   `json:"timedOut" doc:"Failed calls that ran out of time"`
}

type usageActivity struct {
	Owners   []int64 `json:"owners" doc:"People active in each bucket who connected a Plex server they own"`
	Shared   []int64 `json:"shared" doc:"The other people active in each bucket"`
	People   int     `json:"people" doc:"People active in the period"`
	LastWeek int     `json:"lastWeek" doc:"People active in the period's last seven days"`
}

type usageProposals struct {
	Provider string `json:"provider" doc:"The provider's name when the proposals were drafted"`
	Model    string `json:"model"`
	Drafted  int64  `json:"drafted" doc:"Proposals the model drafted in the period"`
	Approved int64  `json:"approved" doc:"Proposals people approved in the period"`
	Rejected int64  `json:"rejected" doc:"Proposals people rejected in the period"`
}

type usageReplies struct {
	Count     int64 `json:"count" doc:"Finished replies to the messages sent in the period"`
	Failed    int64 `json:"failed" doc:"Those that failed"`
	ToolCalls int64 `json:"toolCalls" doc:"Tools the chat model asked to call for them"`
	MedianMs  int64 `json:"medianMs" doc:"How long half the replies that worked took, from sending to the end of the reply"`
	P90Ms     int64 `json:"p90Ms" doc:"How long nine in ten of them took"`
}

type usageServerSyncs struct {
	ID        string    `json:"id" doc:"The server's Plex machine identifier, which tells apart servers with the same name"`
	Name      string    `json:"name"`
	Syncs     int64     `json:"syncs" doc:"Finished syncs of the server, whole or of one library, queued in the period"`
	Failed    int64     `json:"failed" doc:"Those that failed"`
	MedianMs  int64     `json:"medianMs" doc:"How long half of them took"`
	LongestMs int64     `json:"longestMs"`
	LastAt    time.Time `json:"lastAt" doc:"When the latest finished"`
}

type usagePlex struct {
	Webhooks           []int64            `json:"webhooks" doc:"Plex webhook events received, per bucket"`
	Added              []int64            `json:"added" doc:"Films Mithrandir added to collections and playlists in Plex, per bucket"`
	Removed            []int64            `json:"removed" doc:"Films Mithrandir removed from them, per bucket"`
	Syncs              []usageServerSyncs `json:"syncs" doc:"Plex servers with finished syncs queued in the period, each once however many people synced it, by name"`
	ChangedCollections int64              `json:"changedCollections" doc:"Managed collections a sync found changed or gone in Plex, waiting for a person to sync from or to Plex"`
	ChangedPlaylists   int64              `json:"changedPlaylists" doc:"Managed playlists a sync found changed or gone in Plex"`
}

type usageHousekeeping struct {
	Uncategorized int64         `json:"uncategorized" doc:"Groups of films no auto-categorize run has judged in turned-on libraries, as last counted"`
	Database      DatabaseSpace `json:"database"`
	CompactedAt   *time.Time    `json:"compactedAt" doc:"When the last compaction of the database queued in the period finished, or null"`
}

type usageVectors struct {
	Stored       int64 `json:"stored" doc:"Vectors the published search indexes use, each stored once"`
	Bytes        int64 `json:"bytes" doc:"Their size"`
	Dimensions   int   `json:"dimensions" doc:"Their length, or 0 when none or several models are in use"`
	Earlier      int64 `json:"earlier" doc:"Vectors left from models no index uses, until clean-up deletes them"`
	EarlierBytes int64 `json:"earlierBytes"`
}

type usageOutput struct {
	Body usageOutputBody
}

type usageOutputBody struct {
	Since        time.Time         `json:"since"`
	Until        time.Time         `json:"until"`
	BucketDays   int               `json:"bucketDays" doc:"How many days each bucket covers"`
	Buckets      []time.Time       `json:"buckets" doc:"When each bucket starts, oldest first"`
	Totals       usageTotals       `json:"totals" doc:"What the instance has now"`
	Users        []usageUser       `json:"users" doc:"Every user, oldest first"`
	Chats        usageChats        `json:"chats"`
	Models       []usageModel      `json:"models" doc:"Every model called in the period, most tokens first"`
	Vectors      usageVectors      `json:"vectors"`
	Activity     usageActivity     `json:"activity"`
	Proposals    []usageProposals  `json:"proposals" doc:"Proposals by the model that drafted them, most drafted first"`
	Replies      usageReplies      `json:"replies"`
	Plex         usagePlex         `json:"plex"`
	Housekeeping usageHousekeeping `json:"housekeeping"`
}

func registerAdminUsage(api huma.API, d Deps) {
	huma.Register(api, huma.Operation{
		OperationID: "getUsage", Method: http.MethodGet, Path: "/api/v1/admin/usage",
		Summary:     "How this instance is used",
		Description: "Counts from the instance's own database for Settings > Usage: people, servers, libraries, managed collections and playlists, chats and model tokens over a period. Counts and names only; nothing is sent anywhere.",
		Tags:        []string{"admin"},
		Errors:      []int{http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound, http.StatusUnprocessableEntity},
	}, d.getUsage)
}

// usageRange is the period of days days that ends at the next midnight at
// the viewer's offset from UTC, in daily buckets up to a month and weekly
// ones beyond.
func usageRange(now time.Time, days, utcOffsetMinutes int) store.UsageRange {
	const day = 24 * time.Hour
	offset := time.Duration(utcOffsetMinutes) * time.Minute
	until := now.Add(offset).Truncate(day).Add(day).Add(-offset)
	if days <= 31 {
		return store.UsageRange{Until: until, Bucket: day, Buckets: days}
	}
	return store.UsageRange{Until: until, Bucket: 7 * day, Buckets: (days + 6) / 7}
}

// getUsage serves GET /api/v1/admin/usage.
func (d Deps) getUsage(ctx context.Context, in *usageInput) (*usageOutput, error) {
	a, err := adminScope(ctx)
	if err != nil {
		return nil, scopeError(ctx, d, err)
	}
	r := usageRange(d.Clock().UTC(), in.Days, in.UTCOffset)
	rep, err := a.Usage(ctx, r)
	if err != nil {
		return nil, internalError(ctx, d, "usage report", err)
	}
	out := &usageOutput{}
	b := &out.Body
	b.Since, b.Until, b.BucketDays = r.Since(), r.Until, int(r.Bucket/(24*time.Hour))
	for i := range r.Buckets {
		b.Buckets = append(b.Buckets, r.Since().Add(time.Duration(i)*r.Bucket))
	}
	b.Totals = usageTotals{
		Servers: rep.Servers, Libraries: rep.Libraries, Films: rep.Films, Searchable: rep.Searchable,
	}
	b.Users = make([]usageUser, 0, len(rep.Users))
	for _, u := range rep.Users {
		b.Users = append(b.Users, usageUser{
			ID: u.ID, Name: u.Name, Role: string(u.Role), Disabled: u.Disabled,
			OwnedServers: u.OwnedServers, SharedServers: u.SharedServers, Libraries: u.Libraries, Films: u.Films,
			Chats: u.Chats, Collections: u.Collections, Playlists: u.Playlists, AutoApply: u.AutoApply,
		})
		t := &b.Totals
		t.Collections += u.Collections
		t.Playlists += u.Playlists
		t.AutoApply += u.AutoApply
		t.Chats += u.Chats
		if u.Disabled {
			continue
		}
		t.Users++
		switch {
		case u.OwnedServers > 0:
			t.Owners++
		case u.SharedServers > 0:
			t.SharedUsers++
		}
	}
	b.Chats = usageChats{
		New: rep.Chats[store.ChatNew], FromCollection: rep.Chats[store.ChatFromCollection],
		FromFilm: rep.Chats[store.ChatFromFilm], Messages: rep.Messages,
	}
	b.Activity = usageActivity{
		Owners: rep.Active[store.ActiveOwners], Shared: rep.Active[store.ActiveShared],
		People: rep.ActivePeople, LastWeek: rep.ActiveLastWeek,
	}
	usageAI(rep, b)
	usagePlexHealth(rep, b)
	space, err := a.DatabaseSpace(ctx)
	if err != nil {
		return nil, internalError(ctx, d, "usage database space", err)
	}
	b.Housekeeping = usageHousekeeping{Uncategorized: rep.Uncategorized, Database: DatabaseSpace{FileBytes: space.FileBytes, FreeBytes: space.FreeBytes}}
	if !rep.CompactedAt.IsZero() {
		b.Housekeeping.CompactedAt = &rep.CompactedAt
	}
	v := rep.Vectors
	b.Vectors = usageVectors{Stored: v.Stored, Bytes: v.Bytes, Dimensions: v.Dimensions, Earlier: v.Earlier, EarlierBytes: v.EarlierBytes}
	return out, nil
}

// usageAI puts the report's models, proposals and chat replies in the body.
func usageAI(rep store.UsageReport, b *usageOutputBody) {
	b.Models = make([]usageModel, 0, len(rep.Models))
	for _, m := range rep.Models {
		b.Models = append(b.Models, usageModel{
			Provider: m.Provider, Model: m.Model, Tokens: m.Tokens, Calls: m.Calls, FailedCalls: m.FailedCalls,
			InputTokens: m.InputTokens, OutputTokens: m.OutputTokens, CacheReadTokens: m.CacheReadTokens, TimedOut: m.TimedOut,
		})
	}
	b.Proposals = make([]usageProposals, 0, len(rep.Proposals))
	for _, p := range rep.Proposals {
		b.Proposals = append(b.Proposals, usageProposals{
			Provider: p.Provider, Model: p.Model, Drafted: p.Drafted, Approved: p.Approved, Rejected: p.Rejected,
		})
	}
	r := rep.Replies
	b.Replies = usageReplies{
		Count: r.Count, Failed: r.Failed, ToolCalls: r.ToolCalls, MedianMs: r.Median.Milliseconds(), P90Ms: r.P90.Milliseconds(),
	}
}

// usagePlexHealth puts the report's syncs, webhook events, writes to Plex
// and outputs changed in Plex in the body.
func usagePlexHealth(rep store.UsageReport, b *usageOutputBody) {
	b.Plex = usagePlex{
		Webhooks: rep.Plex[store.PlexWebhookEvents], Added: rep.Plex[store.PlexFilmsAdded], Removed: rep.Plex[store.PlexFilmsRemoved],
		Syncs:              make([]usageServerSyncs, 0, len(rep.Syncs)),
		ChangedCollections: rep.ChangedInPlex["collection"], ChangedPlaylists: rep.ChangedInPlex["playlist"],
	}
	for _, sv := range rep.Syncs {
		b.Plex.Syncs = append(b.Plex.Syncs, usageServerSyncs{
			ID: sv.MachineID, Name: sv.Name, Syncs: sv.Syncs, Failed: sv.Failed,
			MedianMs: sv.Median.Milliseconds(), LongestMs: sv.Longest.Milliseconds(), LastAt: sv.LastAt,
		})
	}
}
