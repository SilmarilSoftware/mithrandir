package httpapi

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// noneReply is the categorize model finding no collection for a film.
var noneReply = fakellm.Reply{Text: `{"collections":[],"reason":"none fits"}`}

// pickStep answers a new-media call about the film titled title with the
// collection numbers picked.
func pickStep(title string, picked ...int) fakellm.Step {
	return fakellm.Step{
		Expect: fakellm.Expect{LastUserContains: "New movie: " + title},
		Reply:  fakellm.Reply{Text: fmt.Sprintf(`{"collections":%s,"reason":"it fits"}`, jsonInts(picked))},
	}
}

func jsonInts(n []int) string {
	if len(n) == 0 {
		return "[]"
	}
	s := "["
	for i, v := range n {
		if i > 0 {
			s += ","
		}
		s += fmt.Sprint(v)
	}
	return s + "]"
}

// useCategorizeModel points the categorize role at a fakellm following
// steps in any order, answering any other call with no match.
func (e *authEnv) useCategorizeModel(t *testing.T, steps ...fakellm.Step) {
	t.Helper()
	url, _ := startFakeLLM(t, fakellm.Script{Models: []string{"judge"}, Unordered: true, Steps: steps, Fallback: &noneReply})
	if _, err := e.st.BootstrapAIProvider(context.Background(), store.AIProvider{
		ID: "prov-1", Type: ai.TypeOpenAICompatible, Name: "Fake", BaseURL: url + "/v1",
	}, map[string]string{ai.ModelRoleCategorize: "judge"}); err != nil {
		t.Fatal(err)
	}
	e.outputs.Model = func(ctx context.Context) (ai.Model, error) {
		return e.aiSettings.RoleModel(ctx, ai.ModelRoleCategorize)
	}
	e.outputs.Publish = e.events.Publish
}

// applyCollectionOf stages, approves and applies a collection of the
// reviewer's items, a minute later, and returns its managed output.
func (e *authEnv) applyCollectionOf(t *testing.T, r reviewer, title string, itemIDs ...string) store.ManagedOutput {
	t.Helper()
	p, err := r.tn.CreateProposal(context.Background(), store.NewProposal{
		RunID: r.runID, Type: "series", Title: title, Target: "collection", ItemIDs: itemIDs,
	})
	if err != nil {
		t.Fatal(err)
	}
	r.collection = p.ID
	return e.applyCollection(t, r)
}

// drainNewMedia runs every queued new-media job to the end, once each.
func (e *authEnv) drainNewMedia(t *testing.T) {
	t.Helper()
	runner := jobs.New(e.st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 1})
	runner.Register(outputs.NewMediaJobType, e.outputs.NewMedia)
	if _, err := runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *authEnv) newMediaRuns(t *testing.T, r reviewer) []store.JobRun {
	t.Helper()
	all, err := r.tn.JobRuns(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var runs []store.JobRun
	for _, run := range all {
		if run.Type == outputs.NewMediaJobType {
			runs = append(runs, run)
		}
	}
	return runs
}

// titlesOf maps the reviewer's item IDs to their titles.
func titlesOf(t *testing.T, r reviewer) map[string]string {
	t.Helper()
	items, err := r.tn.LibraryItems(context.Background(), r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, it := range items {
		out[it.ID] = it.Title
	}
	return out
}

// addProposals returns the reviewer's proposals that add films to an
// output, by output ID, each as its item IDs.
func addProposals(t *testing.T, r reviewer) map[string][][]string {
	t.Helper()
	runs, err := r.tn.ProposalRuns(context.Background(), r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][][]string{}
	for _, run := range runs {
		ps, err := r.tn.Proposals(context.Background(), run.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.OutputID != "" {
				out[p.OutputID] = append(out[p.OutputID], p.ItemIDs)
			}
		}
	}
	return out
}

func TestNewFilmsJoinRuleCollectionsOrWaitForReview(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	title := titlesOf(t, r)
	rule := e.applyCollectionOf(t, r, "Rule picks", r.items[0], r.items[1])
	e.advance(time.Minute)
	plain := e.applyCollectionOf(t, r, "Plain picks", r.items[2], r.items[3])
	if _, err := r.tn.SetAutoApply(ctx, rule.ID, true); err != nil {
		t.Fatal(err)
	}
	// Collections are listed newest first: 1 is Plain picks, 2 Rule picks.
	ruleFilm, plainFilm, noFilm, unknownFilm := r.items[4], r.items[5], r.items[6], r.items[7]
	steps := []fakellm.Step{}
	for range 2 { // the job runs twice
		steps = append(steps,
			pickStep(title[ruleFilm], 2),
			pickStep(title[plainFilm], 1),
			pickStep(title[noFilm]),
			pickStep(title[unknownFilm], 9),
		)
	}
	e.useCategorizeModel(t, steps...)
	sub := e.events.Subscribe(r.s.Session.UserID)
	defer sub.Close()

	newFilms := []string{ruleFilm, plainFilm, noFilm, unknownFilm}
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, newFilms); err != nil {
		t.Fatal(err)
	}
	e.drainNewMedia(t)
	if runs := e.newMediaRuns(t, r); len(runs) != 1 || runs[0].Status != store.JobSucceeded {
		t.Fatalf("new-media runs = %+v, want one that succeeded", runs)
	}

	// The rule collection got its film, in Plex and in the record.
	ruleKeys := ratingKeys(t, r, r.items[0], r.items[1], ruleFilm)
	slices.Sort(ruleKeys)
	if got := collectionKeys(t, e, r, rule.RatingKey); !slices.Equal(got, ruleKeys) {
		t.Errorf("rule collection in Plex = %v, want %v", got, ruleKeys)
	}
	if items, _ := r.tn.ManagedOutputItems(ctx, rule.ID); len(items) != 3 || items[2].ID != ruleFilm {
		t.Errorf("rule collection's recorded films = %+v, want the new film last", items)
	}
	added, err := r.tn.AutoAdditions(ctx, 10)
	if err != nil || len(added) != 1 || added[0].OutputID != rule.ID || added[0].ItemID != ruleFilm {
		t.Fatalf("AutoAdditions = %+v, %v, want the rule film", added, err)
	}
	select {
	case ev := <-sub.Events():
		if a, ok := ev.(events.AutoAdded); !ok || a.ID != added[0].ID || a.ItemTitle != title[ruleFilm] || a.OutputTitle != "Rule picks" {
			t.Errorf("event = %#v, want the addition", ev)
		}
	default:
		t.Error("no auto_added event")
	}

	// The other collection waits for review; nothing else was staged and
	// Plex is unchanged there.
	plainKeys := ratingKeys(t, r, r.items[2], r.items[3])
	slices.Sort(plainKeys)
	if got := collectionKeys(t, e, r, plain.RatingKey); !slices.Equal(got, plainKeys) {
		t.Errorf("plain collection in Plex = %v, want it unchanged", got)
	}
	want := map[string][][]string{plain.ID: {{plainFilm}}}
	if got := addProposals(t, r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("add proposals = %v, want %v", got, want)
	}

	// The same films again change nothing: the rule film is recorded and
	// the plain film's proposal already waits.
	writes := len(e.plex.Writes())
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, newFilms); err != nil {
		t.Fatal(err)
	}
	e.drainNewMedia(t)
	if got := e.writesSince(writes); len(got) != 0 {
		t.Errorf("second run wrote %v, want nothing", got)
	}
	if got := addProposals(t, r); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("add proposals after the second run = %v, want %v", got, want)
	}
	if added, _ := r.tn.AutoAdditions(ctx, 10); len(added) != 1 {
		t.Errorf("AutoAdditions after the second run = %+v, want one", added)
	}
}

func TestApprovingAnAddProposalAddsTheFilmToItsCollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	newFilm := r.items[4]
	e.useCategorizeModel(t, pickStep(titlesOf(t, r)[newFilm], 1))
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, []string{newFilm}); err != nil {
		t.Fatal(err)
	}
	e.drainNewMedia(t)
	runs, err := r.tn.ProposalRuns(ctx, r.libraryID)
	if err != nil || len(runs) != 2 {
		t.Fatalf("ProposalRuns = %v, %v, want the new-media run", runs, err)
	}
	ps, err := r.tn.Proposals(ctx, runs[0].ID)
	if err != nil || len(ps) != 1 || ps[0].OutputID != col.ID {
		t.Fatalf("Proposals = %+v, %v", ps, err)
	}
	path := "/api/v1/proposals/" + ps[0].ID
	if _, body := e.review(t, r.s, "GET", path, nil); body["outputId"] != col.ID || body["target"] != "collection" {
		t.Errorf("GET proposal = %v, want it to name the collection", body)
	}

	creates := e.creates()
	if status, body := e.review(t, r.s, "POST", path+"/add-to-plex", nil); status != http.StatusAccepted {
		t.Fatalf("add to Plex = %d %v", status, body)
	}
	e.drainApplies(t)
	if e.creates() != creates {
		t.Error("applying an add proposal created a collection")
	}
	if got := r.state(t, ps[0].ID); got != "applied" {
		t.Errorf("state = %s, want applied", got)
	}
	// The applied addition reads back, linking to the collection it joined.
	want := "https://app.plex.tv/desktop/#!/server/" + ownedServer + "/details?key=%2Flibrary%2Fmetadata%2F" + col.RatingKey
	if status, body := e.review(t, r.s, "GET", path, nil); status != http.StatusOK || body["state"] != "applied" || body["plexUrl"] != want {
		t.Errorf("GET applied add proposal = %d %v, want applied with plexUrl %s", status, body, want)
	}
	keys := ratingKeys(t, r, r.items[0], r.items[1], newFilm)
	slices.Sort(keys)
	if got := collectionKeys(t, e, r, col.RatingKey); !slices.Equal(got, keys) {
		t.Errorf("collection in Plex = %v, want %v", got, keys)
	}
	if items, _ := r.tn.ManagedOutputItems(ctx, col.ID); len(items) != 3 || items[2].ID != newFilm {
		t.Errorf("recorded films = %+v, want the new film last", items)
	}

	// Once the collection is gone the addition still reads as applied, with
	// nothing to link to.
	if err := r.tn.MarkOutputDeleted(ctx, col.ID); err != nil {
		t.Fatal(err)
	}
	if status, body := e.review(t, r.s, "GET", path, nil); status != http.StatusOK || body["state"] != "applied" || body["plexUrl"] != nil {
		t.Errorf("GET add proposal after its collection went = %d %v, want applied with no plexUrl", status, body)
	}
}

func TestUndoTakesAnAutoAddedFilmBackOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	if _, err := r.tn.SetAutoApply(ctx, col.ID, true); err != nil {
		t.Fatal(err)
	}
	newFilm := r.items[4]
	e.useCategorizeModel(t, pickStep(titlesOf(t, r)[newFilm], 1))
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, []string{newFilm}); err != nil {
		t.Fatal(err)
	}
	e.drainNewMedia(t)

	kinds, entries := e.activityKinds(t, r)
	if len(kinds) == 0 || kinds[0] != store.ActivityAutoAdded || entries[0]["autoAdditionId"] == nil {
		t.Fatalf("activity = %v, want the addition first with Undo", entries)
	}
	a := entries[0]
	if films := a["addedFilms"].([]any); a["outputId"] != col.ID || a["title"] != "A collection" ||
		len(films) != 1 || films[0].(map[string]any)["title"] != titlesOf(t, r)[newFilm] {
		t.Errorf("addition = %v", a)
	}

	undo := "/api/v1/auto-additions/" + a["autoAdditionId"].(string) + "/undo"
	other := e.newReviewer(t, "plex-friend", "fake-friend-token")
	if status, _ := e.review(t, other.s, "POST", undo, nil); status != http.StatusNotFound {
		t.Errorf("another user's undo = %d, want 404", status)
	}
	if status, body := e.review(t, r.s, "POST", undo, nil); status != http.StatusAccepted {
		t.Fatalf("undo = %d %v", status, body)
	}
	e.drainUpdates(t)
	keys := ratingKeys(t, r, r.items[0], r.items[1])
	slices.Sort(keys)
	if got := collectionKeys(t, e, r, col.RatingKey); !slices.Equal(got, keys) {
		t.Errorf("collection in Plex after undo = %v, want %v", got, keys)
	}
	if run := e.updateJob(t, r, col.ID); run.Status != store.JobSucceeded {
		t.Errorf("update = %+v, want succeeded", run)
	}
	if _, entries := e.activityKinds(t, r); slices.ContainsFunc(entries, func(e map[string]any) bool { return e["autoAdditionId"] != nil }) {
		t.Errorf("activity after undo = %v, want no Undo left", entries)
	}
	if status, _ := e.review(t, r.s, "POST", undo, nil); status != http.StatusNotFound {
		t.Errorf("second undo = %d, want 404", status)
	}
}

func TestUndoNeverEmptiesTheCollection(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	col := e.applyCollection(t, r)
	if _, err := r.tn.SetAutoApply(ctx, col.ID, true); err != nil {
		t.Fatal(err)
	}
	newFilm := r.items[4]
	e.useCategorizeModel(t, pickStep(titlesOf(t, r)[newFilm], 1))
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, []string{newFilm}); err != nil {
		t.Fatal(err)
	}
	e.drainNewMedia(t)
	_, entries := e.activityKinds(t, r)
	if len(entries) == 0 || entries[0]["autoAdditionId"] == nil {
		t.Fatalf("activity = %v, want the addition first with Undo", entries)
	}
	undo := "/api/v1/auto-additions/" + entries[0]["autoAdditionId"].(string) + "/undo"

	// The person keeps only the added title, so undoing it would empty the collection.
	if status, body := e.review(t, r.s, "PUT", "/api/v1/outputs/"+col.ID+"/items", map[string]any{"itemIds": []string{newFilm}}); status != http.StatusAccepted {
		t.Fatalf("PUT items = %d %v", status, body)
	}
	e.drainUpdates(t)
	status, body := e.review(t, r.s, "POST", undo, nil)
	if status != http.StatusConflict || body["detail"] != "this is the collection's only title; delete the collection instead" {
		t.Errorf("undo of the only title = %d %v, want 409 saying to delete the collection", status, body)
	}
}

func TestNewMediaWaitsForACategorizeModel(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	e.applyCollection(t, r)
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, []string{r.items[4]}); err != nil {
		t.Fatal(err)
	}
	if runs := e.newMediaRuns(t, r); len(runs) != 0 {
		t.Errorf("new-media runs with no categorize model = %+v, want none", runs)
	}
}

func TestNewMediaNeedsACollectionAndNewFilms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := newAuthEnv(t, testOrigin)
	r := e.newReviewer(t, "plex-a", fakeAccountToken)
	e.useCategorizeModel(t)
	// No managed collection yet.
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, []string{r.items[4]}); err != nil {
		t.Fatal(err)
	}
	e.applyCollection(t, r)
	// No new films.
	if err := e.outputs.QueueNewMedia(ctx, r.tn, r.libraryID, nil); err != nil {
		t.Fatal(err)
	}
	if runs := e.newMediaRuns(t, r); len(runs) != 0 {
		t.Errorf("new-media runs = %+v, want none", runs)
	}
}
