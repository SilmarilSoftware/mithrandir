package categorize

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 25, 10, 0, 0, 0, time.UTC)

type env struct {
	st     *store.Store
	tn     *store.Tenant
	conn   store.PlexConnection
	cat    *catalog.Service
	svc    *Service
	runner *jobs.Runner
	llm    *fakellm.Fake

	mu sync.Mutex
	// fail, when set, fails a model call before it reaches fakellm.
	fail func(req ai.Request) error
	// queries counts the statements the store runs outside a write.
	queries atomic.Int64
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

// setup connects a user to fakeplex serving the sequels fixture, points the
// categorize role at fakellm following steps, and wires sync and
// categorization on one runner, as the app does. A failed attempt is
// retried once at once.
func setup(t *testing.T, role store.PlexRole, steps ...fakellm.Step) *env {
	t.Helper()
	return setupRoles(t, role, map[string]string{ai.ModelRoleCategorize: "judge"}, steps...)
}

// setupRoles is setup with the model roles picked.
func setupRoles(t *testing.T, role store.PlexRole, roles map[string]string, steps ...fakellm.Step) *env {
	t.Helper()
	return setupFixture(t, role, roles, nil, steps...)
}

// setupFixture is setupRoles with the sequels fixture changed by edit, if
// set, before fakeplex serves it.
func setupFixture(t *testing.T, role store.PlexRole, roles map[string]string, edit func(*fakeplex.Fixture), steps ...fakellm.Step) *env {
	t.Helper()
	ctx := context.Background()
	// Each reading of the clock is a second later, so job runs sort by age.
	var tick sync.Mutex
	now := t0
	clock := func() time.Time { tick.Lock(); defer tick.Unlock(); now = now.Add(time.Second); return now }
	e := &env{}
	// Chunks of 40 items, so whole-library reads take several.
	st := storetest.Open(t, filepath.Join(t.TempDir(), "m.db"), store.Options{
		Clock: clock, ItemChunk: 40, OnQuery: func() { e.queries.Add(1) },
	})
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	e.st = st
	if e.tn, err = st.Tenant(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	// These tests follow the run a sync queues, so the admin turned on
	// categorizing after each sync. TestNothingCategorizesOnItsOwnByDefault
	// covers the default.
	setAfterSync(t, e.tn, true)
	sealer, err := seal.New(make([]byte, seal.KeySize), zeros{})
	if err != nil {
		t.Fatal(err)
	}
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/sequels.json")
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(&fx)
	}
	plexSrv := httptest.NewServer(fakeplex.New(fx, fakeplex.Options{}))
	t.Cleanup(plexSrv.Close)
	token, err := sealer.Seal([]byte(fx.Server.AccessToken), connections.ServerTokenAD("conn-1"))
	if err != nil {
		t.Fatal(err)
	}
	e.conn, err = e.tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-1", MachineIdentifier: fx.Server.MachineIdentifier, Role: role,
		BaseURL: plexSrv.URL, EndpointKind: store.EndpointLocal, ServerTokenSealed: token, VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	pickLibraries(t, e.tn, e.conn.ID, fx)

	e.llm = fakellm.New(fakellm.Script{Models: []string{"judge"}, Steps: steps})
	llmSrv := httptest.NewServer(e.llm)
	t.Cleanup(llmSrv.Close)
	// No native schema output: the schema rides in the prompt, the larger case.
	if _, err := st.BootstrapAIProvider(ctx, store.AIProvider{
		ID: "prov-1", Type: ai.TypeOpenAICompatible, Name: "Fake", BaseURL: llmSrv.URL + "/v1",
	}, roles); err != nil {
		t.Fatal(err)
	}
	settings := &ai.Settings{Sealer: sealer, NewID: func() string { return "id" }, Usage: st, Clock: func() time.Time { return t0 }}

	e.runner = jobs.New(st, jobs.Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), MaxAttempts: 2,
		Backoff: func(int) time.Duration { return 0 },
	})
	e.svc = &Service{Store: st, Wake: e.runner.Wake, Model: func(ctx context.Context) (ai.Model, error) {
		m, err := settings.RoleModel(ctx, ai.ModelRoleCategorize)
		if err != nil {
			return nil, err
		}
		return flaky{Model: m, e: e}, nil
	}}
	e.cat = &catalog.Service{
		Store: st, Sealer: sealer, AfterSync: e.svc.AfterSync,
		NewPMS: func(_, token string) (catalog.PMS, error) {
			return plex.NewPMSClient(plexSrv.URL, token, plex.Identity{ClientIdentifier: "test"}, &http.Client{})
		},
	}
	e.runner.Register(catalog.SyncJobType, e.cat.Sync)
	e.runner.Register(JobType, e.svc.Run)
	e.runner.Register(SummaryJobType, e.svc.Summarize)
	return e
}

type flaky struct {
	ai.Model
	e *env
}

func (m flaky) Chat(ctx context.Context, req ai.Request) (*ai.Response, error) {
	m.e.mu.Lock()
	fail := m.e.fail
	m.e.mu.Unlock()
	if fail != nil {
		if err := fail(req); err != nil {
			return nil, err
		}
	}
	return m.Model.Chat(ctx, req)
}

// sync syncs the connection and drains the queue, which runs the
// categorization the sync queues.
func (e *env) sync(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, _, err := e.cat.StartSync(ctx, e.tn, e.conn.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
}

// drain queues the recounts Status asked for, as RunRecounts would, then
// runs every queued job.
func (e *env) drain(t *testing.T) {
	t.Helper()
	e.queueRecounts(t)
	if _, err := e.runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// queueRecounts queues the recounts Status asked for, as RunRecounts would.
func (e *env) queueRecounts(t *testing.T) {
	t.Helper()
	if err := e.svc.QueueAskedRecounts(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// status reads the library's categorize status once its groups are
// counted: a stale first answer queues a count, which this runs.
func (e *env) status(t *testing.T, libraryID string) (Status, error) {
	t.Helper()
	ctx := context.Background()
	st, err := e.svc.Status(ctx, e.tn, libraryID)
	if err != nil || !st.Stale {
		return st, err
	}
	e.drain(t)
	st, err = e.svc.Status(ctx, e.tn, libraryID)
	if err == nil && st.Stale {
		t.Fatalf("Status after the count = %+v, still stale", st)
	}
	return st, err
}

func (e *env) library(t *testing.T) store.Library {
	t.Helper()
	libs, err := e.tn.Libraries(context.Background())
	if err != nil || len(libs) != 1 {
		t.Fatalf("Libraries = %v, %v", libs, err)
	}
	return libs[0]
}

// categorizeRuns lists the categorize job runs, oldest first.
func (e *env) categorizeRuns(t *testing.T) []store.JobRun {
	t.Helper()
	runs, err := e.tn.JobRuns(context.Background(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var out []store.JobRun
	for _, r := range runs {
		if r.Type == JobType {
			out = append(out, r)
		}
	}
	slices.Reverse(out)
	return out
}

// staged returns the library's proposals as "title [type] item titles".
func (e *env) staged(t *testing.T) []string {
	t.Helper()
	ctx := context.Background()
	lib := e.library(t)
	runs, err := e.tn.ProposalRuns(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	items, err := e.tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	titles := map[string]string{}
	for _, it := range items {
		titles[it.ID] = it.Title
	}
	var out []string
	for _, r := range runs {
		ps, err := e.tn.Proposals(ctx, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if p.State != "staged" || p.Target != "collection" {
				t.Errorf("proposal %s is %s %s", p.Title, p.State, p.Target)
			}
			names := make([]string, len(p.ItemIDs))
			for i, id := range p.ItemIDs {
				names[i] = titles[id]
			}
			out = append(out, p.Title+" ["+p.Type+"] "+strings.Join(names, ", "))
		}
	}
	slices.Sort(out)
	return out
}

func answer(evidence, text string) fakellm.Step {
	return fakellm.Step{Expect: fakellm.Expect{LastUserContains: evidence}, Reply: fakellm.Reply{Text: text}}
}

var cardLine = regexp.MustCompile(`(?m)^\d+ \| (.+? \(\d{4}\))`)

// checkRequests asserts that every request fakellm received fits the budget
// for the default window and that its cards are all items of the one group
// whose evidence it carries.
func (e *env) checkRequests(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	lib := e.library(t)
	in, err := LibraryInput(ctx, e.tn, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	in.Existing = nil // the groups as the first run saw them
	names := map[string]string{}
	for _, it := range in.Items {
		names[it.ID] = it.Title + " (" + strconv.Itoa(it.Year) + ")"
	}
	groups := candidates.Discover(in)
	for i, req := range e.llm.Requests() {
		var all, user strings.Builder
		for _, m := range req.Messages {
			all.WriteString(m.Text + "\n")
			if m.Role == "user" {
				user.WriteString(m.Text)
			}
		}
		var g *candidates.Group
		for k := range groups {
			if strings.Contains(user.String(), groups[k].Evidence+".") {
				g = &groups[k]
			}
		}
		if g == nil {
			t.Errorf("request %d carries no group's evidence: %q", i+1, user.String())
			continue
		}
		var cards strings.Builder
		for _, m := range cardLine.FindAllStringSubmatch(user.String(), -1) {
			cards.WriteString(m[0] + "\n")
			found := false
			for _, id := range g.Items {
				found = found || names[id] == m[1]
			}
			if !found {
				t.Errorf("request %d for %s shows %q, which is not in the group", i+1, g.Key, m[1])
			}
		}
		if !strings.Contains(user.String(), promptsFor(media.Movie.Type).questions[g.Type]) {
			t.Errorf("request %d for %s does not ask the %s question: %q", i+1, g.Key, g.Type, user.String())
		}
		b := candidates.NewBudget(0, candidates.EstimateTokens(promptsFor(media.Movie.Type).system+"\n"+promptsFor(media.Movie.Type).ask(*g))+answerTokens)
		total, rest := candidates.EstimateTokens(all.String()), candidates.EstimateTokens(all.String())-candidates.EstimateTokens(cards.String())
		if total > b.Window-b.Reserve-b.Margin || rest > b.Fixed+b.Retry {
			t.Errorf("request %d for %s is %d tokens, %d besides its cards; budget %+v", i+1, g.Key, total, rest, b)
		}
	}
}

const (
	harbor  = "title root 'harbor watch'"
	glimmer = "title root 'glimmerfall'"
	dev     = "directed by Dev Sample"
	eli     = "directed by Eli Double"
	tide    = "from the studio Tidewater Films"
	rewatch = "Plex label 'Rewatch'"
	dropped = `{"keep": false, "members": [], "title": "", "type": "series", "reason": "A coincidence."}`
)

func TestSyncCategorizesAndStagesValidAnswers(t *testing.T) {
	e := setup(t, store.PlexRoleOwner,
		// An unknown alias, then a valid retry.
		answer(harbor, `{"keep": true, "members": [1, 2, 5], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		answer("member 5 is not a number from the list", `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		// A repeat, twice: skipped.
		answer(glimmer, `{"keep": true, "members": [1, 1], "title": "Glimmerfall", "type": "series", "reason": "Same title."}`),
		answer("member 1 is listed twice", `{"keep": true, "members": [2, 2], "title": "Glimmerfall", "type": "series", "reason": "Same title."}`),
		// A bad type, then a drop.
		answer(dev, `{"keep": true, "members": [1, 2], "title": "Dev Sample", "type": "franchise", "reason": "One director."}`),
		answer(`type "franchise"`, dropped),
		// Broken JSON, twice: skipped.
		answer(eli, `Sure! These three belong together.`),
		answer("not JSON in the requested format", `{"keep": true,`),
		answer(tide, `{"keep": true, "members": [3, 1, 2], "title": "  Tidewater Films  ", "type": "studio", "reason": "One studio."}`),
		// Kept as another kind of collection than the label it is: a drop.
		answer(rewatch, `{"keep": true, "members": [1, 2], "title": "War Nights", "type": "genre", "reason": "Both are war films."}`),
	)
	e.sync(t)

	// The Moon Lantern films are already a Plex collection: never judged.
	runs := e.categorizeRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobSucceeded || runs[0].ProgressDone != 6 || runs[0].ProgressTotal != 6 {
		t.Fatalf("categorize runs = %+v, want one that judged 6 of 6 groups", runs)
	}
	want := []string{
		"Harbor Watch [series] Harbor Watch, Harbor Watch 2, Harbor Watch III, Harbor Watch: The Reckoning",
		"Tidewater Films [studio] Salt Road, Low Tide, Night Ferry",
	}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Errorf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if judged, _, _ := e.tn.CategorizeProgress(context.Background(), e.library(t).ID); judged != 0 {
		t.Errorf("%d work rows left after staging", judged)
	}

	// A later sync starts no run while proposals from the last one wait for
	// review, and a run started by hand has nothing left to judge: the kept
	// groups are proposals, and the dropped and skipped ones are remembered.
	e.sync(t)
	if runs := e.categorizeRuns(t); len(runs) != 1 {
		t.Errorf("categorize runs after the second sync = %+v, want still one", runs)
	}
	lib := e.library(t)
	if _, started, err := e.svc.Start(context.Background(), e.tn, lib.ID); err != nil || !started {
		t.Fatalf("Start = %v, %v", started, err)
	}
	e.drain(t)
	if runs := e.categorizeRuns(t); len(runs) != 2 || runs[1].Status != store.JobSucceeded || runs[1].ProgressTotal != 0 {
		t.Errorf("categorize runs after a second run = %+v, want a second that judged nothing", runs)
	}
	if got := e.staged(t); len(got) != 2 {
		t.Errorf("staged after the second run = %v, want the same 2", got)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
	e.checkRequests(t)
}

// A model often ends a title with "Collection", which Plex already shows.
// The word goes, unless the studio or label the group is named for has it.
func TestKeptTitlesDropTheWordCollection(t *testing.T) {
	criterion := func(fx *fakeplex.Fixture) {
		for i, m := range fx.Sections[0].Movies {
			if m.Studio == "Tidewater Films" {
				fx.Sections[0].Movies[i].Studio = "The Tidewater Collection"
			}
		}
	}
	e := setupFixture(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleCategorize: "judge"}, criterion,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch Collection", "type": "series", "reason": "Sequels."}`),
		answer(glimmer, dropped),
		answer(dev, `{"keep": true, "members": [1, 2], "title": "Dev Sample: Collection", "type": "director", "reason": "One director."}`),
		answer(eli, dropped),
		answer("from the studio The Tidewater Collection", `{"keep": true, "members": [1, 2, 3], "title": "The Tidewater Collection", "type": "studio", "reason": "One studio."}`),
		answer(rewatch, dropped),
	)
	e.sync(t)
	var got []string
	for _, p := range e.staged(t) {
		title, _, _ := strings.Cut(p, " [")
		got = append(got, title)
	}
	slices.Sort(got)
	if want := []string{"Dev Sample", "Harbor Watch", "The Tidewater Collection"}; !slices.Equal(got, want) {
		t.Errorf("staged titles = %q, want %q", got, want)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

func TestARunJudgesOneBatch(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		answer(glimmer, dropped), answer(dev, dropped), answer(eli, dropped),
		// The second batch.
		answer(tide, `{"keep": true, "members": [1, 2, 3], "title": "Tidewater Films", "type": "studio", "reason": "One studio."}`),
		answer(rewatch, dropped),
	)
	e.svc.BatchSize = 4
	e.sync(t)

	// The four strongest groups are judged, and the other two wait.
	lib := e.library(t)
	runs := e.categorizeRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobSucceeded || runs[0].ProgressDone != 4 || runs[0].ProgressTotal != 4 {
		t.Fatalf("categorize runs = %+v, want one that judged 4 of 4 groups", runs)
	}
	if st, err := e.status(t, lib.ID); err != nil || st.JudgedBefore != 4 || st.Remaining != 2 {
		t.Errorf("Status = %+v, %v; want 4 groups judged and 2 remaining", st, err)
	}
	if got := e.staged(t); len(got) != 1 {
		t.Errorf("staged = %v, want Harbor Watch only", got)
	}

	// Running again judges the next batch.
	if _, started, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil || !started {
		t.Fatalf("Start = %v, %v", started, err)
	}
	e.drain(t)
	if runs = e.categorizeRuns(t); len(runs) != 2 || runs[1].ProgressDone != 2 || runs[1].ProgressTotal != 2 {
		t.Fatalf("categorize runs = %+v, want a second that judged 2 of 2 groups", runs)
	}
	if st, err := e.status(t, lib.ID); err != nil || st.Remaining != 0 {
		t.Errorf("Status = %+v, %v; want nothing remaining", st, err)
	}
	if got := e.staged(t); len(got) != 2 {
		t.Errorf("staged = %v, want Harbor Watch and Tidewater Films", got)
	}

	// Once nothing waits for review, a sync starts a run again.
	prs, err := e.tn.ProposalRuns(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range prs {
		ps, err := e.tn.Proposals(ctx, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range ps {
			if err := e.tn.SetProposalState(ctx, p.ID, "staged", "rejected"); err != nil {
				t.Fatal(err)
			}
		}
	}
	e.sync(t)
	if runs = e.categorizeRuns(t); len(runs) != 3 || runs[2].Status != store.JobSucceeded || runs[2].ProgressTotal != 0 {
		t.Errorf("categorize runs = %+v, want a third that found nothing new", runs)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

func TestFailedRunStagesNothingAndARerunContinues(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		answer(glimmer, `{"keep": true, "members": [1, 2], "title": "Glimmerfall", "type": "series", "reason": "One world."}`),
		answer(dev, dropped),
		// The rerun.
		answer(eli, `{"keep": true, "members": [1, 2, 3], "title": "Eli Double", "type": "director", "reason": "One director."}`),
		answer(tide, dropped), answer(rewatch, dropped),
	)
	// The model host goes away after three calls.
	var failed []string
	calls := 0
	e.fail = func(req ai.Request) error {
		if calls++; calls <= 3 {
			return nil
		}
		failed = append(failed, req.Messages[0].Text)
		return errors.New("connection refused")
	}
	e.sync(t)

	runs := e.categorizeRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobFailed || runs[0].Attempts != 2 ||
		!strings.Contains(runs[0].Error, "judge group director:eli double") || !strings.Contains(runs[0].Error, "connection refused") {
		t.Fatalf("categorize runs = %+v, want one failed with a readable error after 2 attempts", runs)
	}
	// The second attempt resumed at the fourth group instead of starting over.
	if len(failed) != 2 || !strings.Contains(failed[0], eli) || !strings.Contains(failed[1], eli) {
		t.Errorf("failed calls = %q, want two for the Eli Double group", failed)
	}
	if got := e.staged(t); len(got) != 0 {
		t.Errorf("a failed run staged %v", got)
	}
	lib := e.library(t)
	if judged, kept, _ := e.tn.CategorizeProgress(ctx, lib.ID); judged != 3 || kept != 2 {
		t.Errorf("saved results = %d judged, %d kept; want 3 and 2", judged, kept)
	}

	// Meanwhile the user makes their own Harbor Watch proposal, so the saved
	// Harbor Watch result no longer applies.
	mine, err := e.tn.CreateProposalRun(ctx, lib.ID, "chat")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := e.tn.CategorizeResults(ctx, runs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range saved {
		if r.GroupKey != "series:harbor watch" {
			continue
		}
		if _, err := e.tn.CreateProposal(ctx, store.NewProposal{
			RunID: mine.ID, Type: "series", Title: "My Harbor Watch", Target: "collection", ItemIDs: r.ItemIDs,
		}); err != nil {
			t.Fatal(err)
		}
	}

	// Run categorization again: it continues from the saved results.
	e.fail = nil
	run, started, err := e.svc.Start(ctx, e.tn, lib.ID)
	if err != nil || !started {
		t.Fatalf("Start = %v, %v", started, err)
	}
	e.drain(t)
	if run, _ = e.tn.JobRun(ctx, run.ID); run.Status != store.JobSucceeded || run.ProgressDone != 5 || run.ProgressTotal != 5 {
		t.Errorf("rerun = %+v, want 5 of 5 groups judged", run)
	}
	want := []string{
		"Eli Double [director] Crossing, Return to Glimmerfall, Night Ferry",
		"Glimmerfall [series] Glimmerfall, Glimmerfall 2",
		"My Harbor Watch [series] Harbor Watch, Harbor Watch 2, Harbor Watch III, Harbor Watch: The Reckoning",
	}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Errorf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
	e.checkRequests(t)
}

func TestOneCollectionIsProposedOnce(t *testing.T) {
	e := setup(t, store.PlexRoleOwner,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		// Named like the Harbor Watch result: its films join that proposal.
		answer(glimmer, `{"keep": true, "members": [1, 2], "title": "The Harbor Watch Films", "type": "universe", "reason": "The same world."}`),
		// Cut down to the two Glimmerfall films, which a series result has.
		answer(dev, `{"keep": true, "members": [3, 4], "title": "Dev Sample", "type": "director", "reason": "His two best."}`),
		// Named like the Plex collection the library has.
		answer(eli, `{"keep": true, "members": [1, 2, 3], "title": "Moon Lantern Saga", "type": "director", "reason": "One director."}`),
		answer(tide, `{"keep": true, "members": [1, 2, 3], "title": "Tidewater Films", "type": "studio", "reason": "One studio."}`),
		answer(rewatch, dropped),
	)
	e.sync(t)

	runs := e.categorizeRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobSucceeded || runs[0].ProgressDone != 6 {
		t.Fatalf("categorize runs = %+v, want one that judged 6 groups", runs)
	}
	want := []string{
		"Harbor Watch [series] Harbor Watch, Harbor Watch 2, Harbor Watch III, Harbor Watch: The Reckoning, Glimmerfall, Glimmerfall 2",
		"Tidewater Films [studio] Low Tide, Night Ferry, Salt Road",
	}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Errorf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

func TestALaterRunAddsToAProposalInReview(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner,
		// The model keeps two of the four Harbor Watch films.
		answer(harbor, `{"keep": true, "members": [1, 2], "title": "Harbor Watch", "type": "series", "reason": "The first two."}`),
		// The next run names its result like the proposal in review.
		answer(glimmer, `{"keep": true, "members": [1, 2], "title": "The Harbor Watch Films", "type": "series", "reason": "The same world."}`),
	)
	e.svc.BatchSize = 1
	e.sync(t)
	want := []string{"Harbor Watch [series] Harbor Watch, Harbor Watch 2"}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Fatalf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	// The Harbor Watch group has films its proposal lacks, so it is still a
	// group, but the model has seen them all: the next run moves on.
	lib := e.library(t)
	if _, started, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil || !started {
		t.Fatalf("Start = %v, %v", started, err)
	}
	e.drain(t)
	runs := e.categorizeRuns(t)
	if len(runs) != 2 || runs[1].Status != store.JobSucceeded || runs[1].ProgressDone != 1 {
		t.Fatalf("categorize runs = %+v, want a second that judged 1 group", runs)
	}
	want = []string{"Harbor Watch [series] Harbor Watch, Harbor Watch 2, Glimmerfall, Glimmerfall 2"}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Errorf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

func TestStagePicksResultsThatStillApply(t *testing.T) {
	groups := []candidates.Group{{Key: "series:a", Items: []string{"1", "2", "3"}}, {Key: "series:c", Items: []string{"7", "8"}}}
	lib := candidates.Library{Existing: []candidates.Existing{
		{ID: "p1", Type: "director", Title: "Dee", Open: true, Items: []string{"4", "5"}},
	}}
	st := stage(append(groups, candidates.Group{Key: "director:dee", Items: []string{"4", "5", "6", "9"}}), lib,
		map[string][]string{"director:dee": {"4", "5", "6"}}, func(string, string) bool { return false })
	if len(st.Groups) != 3 || !slices.Equal(st.Groups["series:c"], []string{"7", "8"}) {
		t.Errorf("stage remembers %v, want the three groups found", st.Groups)
	}
	kept := func(key, title string, items ...string) store.CategorizeResult {
		typ, _, _ := strings.Cut(key, ":")
		return store.CategorizeResult{GroupKey: key, Type: typ, Title: title, ItemIDs: items}
	}
	tests := []struct {
		name string
		in   []store.CategorizeResult
		want [][]string
		into string
	}{
		{"still a candidate", []store.CategorizeResult{kept("series:a", "A", "3", "1")}, [][]string{{"3", "1"}}, ""},
		{"group gone", []store.CategorizeResult{kept("series:b", "B", "1", "2")}, nil, ""},
		{"an item gone", []store.CategorizeResult{kept("series:a", "A", "1", "9", "2")}, [][]string{{"1", "2"}}, ""},
		{"too few left", []store.CategorizeResult{kept("series:a", "A", "1", "9")}, nil, ""},
		{"the same name twice", []store.CategorizeResult{kept("series:c", "The Alpha Films", "7", "8"), kept("series:a", "Alpha", "1", "2", "3")}, [][]string{{"1", "2", "3", "7", "8"}}, ""},
		// 6 was in the group when it was last judged and is not in the
		// proposal, so it stays out. 9 is new.
		{"only films new to the group join a proposal in review", []store.CategorizeResult{kept("director:dee", "Dee", "4", "5", "6", "9")}, [][]string{{"9"}}, "p1"},
		{"nothing new for the proposal", []store.CategorizeResult{kept("director:dee", "Dee", "4", "5", "6")}, nil, ""},
	}
	for _, tt := range tests {
		var got [][]string
		for _, r := range st.Pick(tt.in) {
			got = append(got, r.ItemIDs)
			if r.ProposalID != tt.into {
				t.Errorf("%s: result goes into %q, want %q", tt.name, r.ProposalID, tt.into)
			}
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: picked %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestOnlyAnOwnerWithACategorizeModelIsCategorized(t *testing.T) {
	ctx := context.Background()
	shared := setup(t, store.PlexRoleShared)
	shared.sync(t)
	if runs := shared.categorizeRuns(t); len(runs) != 0 {
		t.Errorf("a shared user's sync queued %+v", runs)
	}
	if _, _, err := shared.svc.Start(ctx, shared.tn, shared.library(t).ID); !errors.Is(err, ErrServerOwnerRequired) {
		t.Errorf("Start for a shared user = %v, want ErrServerOwnerRequired", err)
	}

	owner := setupRoles(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleChat: "judge"})
	owner.sync(t)
	if runs := owner.categorizeRuns(t); len(runs) != 0 {
		t.Errorf("a sync with no categorize model queued %+v", runs)
	}
	if _, _, err := owner.svc.Start(ctx, owner.tn, owner.library(t).ID); !errors.Is(err, ErrNoModel) {
		t.Errorf("Start with no model = %v, want ErrNoModel", err)
	}
	if _, _, err := owner.svc.Start(ctx, owner.tn, "no-such-library"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("Start for an unknown library = %v, want ErrNotFound", err)
	}
}

// setAfterSync turns categorizing after each sync on or off, as an admin
// does in Settings.
func setAfterSync(t *testing.T, tn *store.Tenant, on bool) {
	t.Helper()
	a, err := tn.Admin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetCategorizeAfterSync(context.Background(), on); err != nil {
		t.Fatal(err)
	}
}

func TestNothingCategorizesOnItsOwnByDefault(t *testing.T) {
	ctx := context.Background()
	e := setupRoles(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleCategorize: "judge", ai.ModelRoleEmbed: "judge"})
	setAfterSync(t, e.tn, false)
	e.sync(t)
	lib := e.library(t)
	idx, err := e.tn.StartEmbeddingIndex(ctx, lib.ID, "fp", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AfterIndex(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	if runs := e.categorizeRuns(t); len(runs) != 0 {
		t.Fatalf("with categorizing after sync off, a sync and the first ready index queued %+v", runs)
	}

	// Turned on, the next sync queues one run.
	setAfterSync(t, e.tn, true)
	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	if runs := e.categorizeRuns(t); len(runs) != 1 || !runs[0].Scheduled {
		t.Errorf("with categorizing after sync on, a sync queued %+v, want one run Mithrandir started", runs)
	}
}

func TestSyncWaitsForTheFirstReadyIndexOnceTheIndexExists(t *testing.T) {
	ctx := context.Background()
	e := setupRoles(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleCategorize: "judge", ai.ModelRoleEmbed: "judge"})
	if _, _, err := e.cat.StartSync(ctx, e.tn, e.conn.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if runs := e.categorizeRuns(t); len(runs) != 0 {
		t.Fatalf("a sync before the first ready index queued %+v", runs)
	}

	// The index job publishes the library's first index.
	lib := e.library(t)
	idx, err := e.tn.StartEmbeddingIndex(ctx, lib.ID, "fp", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AfterIndex(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	runs := e.categorizeRuns(t)
	if len(runs) != 1 || runs[0].Status != store.JobQueued || !runs[0].Scheduled {
		t.Fatalf("after the first ready index, categorize runs = %+v, want one queued that Mithrandir started", runs)
	}

	e.drain(t)

	// With a ready index, a later sync queues the next run directly.
	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	if again := e.categorizeRuns(t); len(again) != 2 || again[1].Status != store.JobQueued || !again[1].Scheduled {
		t.Errorf("categorize runs after a later sync = %+v, want a second one queued that Mithrandir started", again)
	}

	// A run a person starts is theirs, so Home can tell the two apart (#396).
	e.drain(t)
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil {
		t.Fatal(err)
	}
	if runs := e.categorizeRuns(t); len(runs) != 3 || runs[2].Scheduled {
		t.Errorf("categorize runs after Start = %+v, want a third one a person started", runs)
	}
}

func TestADisabledLibraryIsNotCategorized(t *testing.T) {
	ctx := context.Background()
	e := setupRoles(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleChat: "judge"})
	e.sync(t)
	lib := e.library(t)
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.SetLibraryEnabled(ctx, lib.ID, false); err != nil {
		t.Fatal(err)
	}
	if err := a.SetAIRoleModel(ctx, store.AIRoleModel{Role: ai.ModelRoleCategorize, ProviderID: "prov-1", Model: "judge"}); err != nil {
		t.Fatal(err)
	}

	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	if runs := e.categorizeRuns(t); len(runs) != 0 {
		t.Errorf("a sync of a disabled library queued %+v", runs)
	}
	if _, _, err := e.svc.Start(ctx, e.tn, lib.ID); !errors.Is(err, ErrLibraryDisabled) {
		t.Errorf("Start for a disabled library = %v, want ErrLibraryDisabled", err)
	}
	if st, err := e.svc.Status(ctx, e.tn, lib.ID); err != nil || !errors.Is(st.Unavailable, ErrLibraryDisabled) {
		t.Errorf("Status of a disabled library = %+v, %v, want unavailable with ErrLibraryDisabled", st, err)
	}

	// A run queued before the library was turned off asks the model nothing.
	if _, _, err := e.svc.enqueue(ctx, lib.ID, e.tn.EnqueueJobOnce); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if runs := e.categorizeRuns(t); len(runs) != 1 || runs[0].Status != store.JobSucceeded || len(e.llm.Requests()) != 0 {
		t.Errorf("categorize runs = %+v with %d model calls, want one succeeded with none", runs, len(e.llm.Requests()))
	}

	// Turned on again, the next sync queues a run.
	if err := a.SetLibraryEnabled(ctx, lib.ID, true); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AfterSync(ctx, e.tn, e.conn.ID, e.libraryIDs(t)); err != nil {
		t.Fatal(err)
	}
	if runs := e.categorizeRuns(t); len(runs) != 2 || runs[1].Status != store.JobQueued {
		t.Errorf("categorize runs after turning the library on = %+v, want a second one queued", runs)
	}
}

// pickLibraries turns on the fixture's movie libraries before the first
// sync, as an admin does in setup: an admin's libraries start off.
func pickLibraries(t *testing.T, tn *store.Tenant, connectionID string, fx fakeplex.Fixture) {
	t.Helper()
	for _, sec := range fx.Sections {
		if sec.Type != "movie" {
			continue
		}
		if _, err := tn.SaveLibrary(context.Background(), connectionID, sec.Key, sec.Title, "movie", true); err != nil {
			t.Fatal(err)
		}
	}
}

func TestADeletedRejectedProposalDoesNotComeBack(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner,
		answer(harbor, `{"keep": true, "members": [1, 2, 3, 4], "title": "Harbor Watch", "type": "series", "reason": "Sequels."}`),
		answer(glimmer, dropped), answer(dev, dropped), answer(eli, dropped), answer(tide, dropped), answer(rewatch, dropped),
	)
	e.sync(t)
	lib := e.library(t)
	list, err := e.tn.LibraryProposals(ctx, lib.ID, store.ProposalFilter{Limit: 10})
	if err != nil || len(list) != 1 {
		t.Fatalf("LibraryProposals = %+v, %v, want the Harbor Watch proposal", list, err)
	}
	id := list[0].ID
	if err := e.tn.SetProposalState(ctx, id, "staged", "rejected"); err != nil {
		t.Fatal(err)
	}
	if err := e.tn.DeleteRejectedProposal(ctx, id); err != nil {
		t.Fatal(err)
	}

	// The verdict outlives the proposal: a later sync and a run started by
	// hand judge nothing and stage nothing.
	e.sync(t)
	if _, started, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil || !started {
		t.Fatalf("Start = %v, %v", started, err)
	}
	e.drain(t)
	runs := e.categorizeRuns(t)
	if len(runs) < 2 {
		t.Fatalf("categorize runs = %+v, want a later run", runs)
	}
	for _, r := range runs[1:] {
		if r.Status != store.JobSucceeded || r.ProgressTotal != 0 {
			t.Errorf("a later categorize run = %+v, want one that judged nothing", r)
		}
	}
	if got := e.staged(t); len(got) != 0 {
		t.Errorf("staged after the deleted proposal = %v, want none", got)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

// Status costs the same few queries whatever the library's size: it reads
// the saved summary and the next groups' films, never the whole library.
func TestStatusCostsAFixedNumberOfQueries(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner)
	e.svc.Quote = func(context.Context) (ai.RoleQuote, error) {
		return ai.RoleQuote{Price: &ai.Price{Input: 1, Output: 1}}, nil
	}
	e.sync(t)
	lib := e.library(t)
	count := func() (int64, Status) {
		t.Helper()
		if _, err := e.status(t, lib.ID); err != nil {
			t.Fatal(err)
		}
		// Measure a status that builds its estimate, not a cached one.
		e.svc.estimates = estimateCache{}
		e.queries.Store(0)
		st, err := e.svc.Status(ctx, e.tn, lib.ID)
		if err != nil || st.Stale || st.Next == nil {
			t.Fatalf("Status = %+v, %v; want fresh counts with an estimate", st, err)
		}
		return e.queries.Load(), st
	}
	small, before := count()

	// Asked again, it reuses its estimate and reads no items; a different
	// window builds a new one.
	e.queries.Store(0)
	again, err := e.svc.Status(ctx, e.tn, lib.ID)
	sameSize := func(a, b *Estimate) bool { x, y := *a, *b; x.Price, y.Price = nil, nil; return x == y }
	if err != nil || again.Next == nil || !sameSize(again.Next, before.Next) || e.queries.Load() >= small {
		t.Errorf("second Status = %+v after %d queries, %v; want the same estimate in fewer than %d", again.Next, e.queries.Load(), err, small)
	}
	e.svc.Quote = func(context.Context) (ai.RoleQuote, error) {
		return ai.RoleQuote{ContextTokens: 2048, Price: &ai.Price{Input: 1, Output: 1}}, nil
	}
	e.queries.Store(0)
	if st, err := e.svc.Status(ctx, e.tn, lib.ID); err != nil || st.Next == nil || e.queries.Load() != small {
		t.Errorf("Status with a new window = %+v after %d queries, %v; want a new estimate in %d", st.Next, e.queries.Load(), err, small)
	}
	e.svc.Quote = func(context.Context) (ai.RoleQuote, error) {
		return ai.RoleQuote{Price: &ai.Price{Input: 1, Output: 1}}, nil
	}

	// The library grows by 300 films in 30 new director groups.
	old, err := e.tn.LibraryItems(ctx, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	var items []store.CatalogItem
	for _, it := range old {
		items = append(items, it.CatalogItem)
	}
	for i := range 300 {
		items = append(items, store.CatalogItem{
			RatingKey: fmt.Sprint("grow-", i), MediaType: "movie", Title: fmt.Sprintf("Grown %d Story", i), Year: 1950 + i%40,
			Directors: []string{fmt.Sprintf("Director %c%c", 'A'+i%30/6, 'a'+i%30)},
		})
	}
	if _, err := e.tn.SaveLibraryItems(ctx, lib.ID, "grow", items); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.FinishLibrarySync(ctx, lib.ID, "grow", time.Time{}, nil); err != nil {
		t.Fatal(err)
	}
	big, after := count()
	if after.Remaining <= before.Remaining {
		t.Fatalf("remaining groups %d after growing, %d before; want more", after.Remaining, before.Remaining)
	}
	if big != small {
		t.Errorf("Status ran %d queries on the grown library, %d before; want the same", big, small)
	}
}

// A stale status answers at once and asks for a recount without writing:
// the recount is queued in the background, once however often status is
// asked (issue #508). Once it runs, status matches what the library holds.
func TestAStaleStatusQueuesOneRecount(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner)
	e.sync(t)
	lib := e.library(t)
	var first store.JobRun
	for i := range 3 {
		st, err := e.svc.Status(ctx, e.tn, lib.ID)
		if err != nil || !st.Stale || st.Remaining != 0 {
			t.Fatalf("Status before a count = %+v, %v; want stale with nothing counted", st, err)
		}
		if i == 0 {
			// Status queued nothing itself: queueing is a write, which waits
			// behind a sync's writes on a large library.
			if run, err := e.tn.ActiveJobRun(ctx, SummaryJobType, []byte(lib.ID)); !errors.Is(err, store.ErrNotFound) {
				t.Fatalf("Status queued recount %+v, %v itself; want it left to RunRecounts", run, err)
			}
		}
		e.queueRecounts(t)
		run, err := e.tn.ActiveJobRun(ctx, SummaryJobType, []byte(lib.ID))
		if err != nil {
			t.Fatalf("no recount queued: %v", err)
		}
		if i == 0 {
			first = run
		} else if run.ID != first.ID {
			t.Errorf("status %d queued another recount %s, want %s only", i+1, run.ID, first.ID)
		}
	}
	e.drain(t)
	st, err := e.svc.Status(ctx, e.tn, lib.ID)
	if err != nil || st.Stale {
		t.Fatalf("Status after the count = %+v, %v; want fresh", st, err)
	}
	in, err := LibraryInput(ctx, e.tn, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if want := len(candidates.Discover(in)); st.Remaining != want || want == 0 {
		t.Errorf("Remaining = %d, want the %d groups Discover finds", st.Remaining, want)
	}
}

// A Plex collection the user adopted is still one the library has: the
// engine reads it as a collection, so its films are never proposed again.
// Mithrandir manages it now, but no proposal of it exists to cover them.
func TestAnAdoptedCollectionIsNotProposedAgain(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner)
	setAfterSync(t, e.tn, false)
	e.sync(t)
	lib := e.library(t)
	if _, err := e.tn.AdoptOutput(ctx, store.Adoption{
		LibraryID: lib.ID, Kind: "collection", RatingKey: "9101", Title: "Moon Lantern Saga",
		ItemRatingKeys: []string{"3010", "3011", "3012"},
	}); err != nil {
		t.Fatal(err)
	}
	in, err := LibraryInput(ctx, e.tn, lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(in.Collections, func(c candidates.Collection) bool {
		return c.Title == "Moon Lantern Saga" && len(c.Items) == 3
	}) {
		t.Errorf("collections = %+v, want the adopted Moon Lantern Saga with its 3 films", in.Collections)
	}
	for _, g := range candidates.Discover(in) {
		if strings.Contains(g.Key, "moon lantern") {
			t.Errorf("Discover proposes %s again: %s", g.Key, g.Evidence)
		}
	}
}

func TestASeriesMostlyInAnAdoptedCollectionIsProposedAsAnAddition(t *testing.T) {
	ctx := context.Background()
	// Plex's Moon Lantern Saga lacks Part III, the way Mike's Middle Earth
	// lacked The War of the Rohirrim.
	lacking := func(fx *fakeplex.Fixture) { fx.Sections[0].Collections[0].Items = []string{"3010", "3011"} }
	e := setupFixture(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleCategorize: "judge"}, lacking,
		answer(harbor, dropped),
		answer("The collection 'Moon Lantern Saga' has 2 movies, among them The Moon Lantern (2001); The Moon Lantern Part II (2002). "+
			"It holds 2 of the 3 movies that share the title root 'moon lantern'",
			`{"keep": true, "members": [1], "reason": "The third part of the saga."}`),
	)
	setAfterSync(t, e.tn, false)
	e.svc.BatchSize = 2
	e.sync(t)
	lib := e.library(t)
	if _, err := e.tn.AdoptOutput(ctx, store.Adoption{
		LibraryID: lib.ID, Kind: "collection", RatingKey: "9101", Title: "Moon Lantern Saga",
		ItemRatingKeys: []string{"3010", "3011"},
	}); err != nil {
		t.Fatal(err)
	}
	if _, started, err := e.svc.Start(ctx, e.tn, lib.ID); err != nil || !started {
		t.Fatalf("Start = %v, %v", started, err)
	}
	e.drain(t)

	want := []string{"Add The Moon Lantern Part III to Moon Lantern Saga [plex_collection] The Moon Lantern Part III"}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Fatalf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	runs, err := e.tn.ProposalRuns(ctx, lib.ID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("ProposalRuns = %v, %v", runs, err)
	}
	ps, err := e.tn.Proposals(ctx, runs[0].ID)
	if err != nil || len(ps) != 1 || ps[0].OutputID == "" || ps[0].Explanation != "The third part of the saga." {
		t.Errorf("Proposals = %+v, %v; want one adding to the adopted collection, with the model's reason", ps, err)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

// A TV library is categorized in its own words: the model hears about
// shows and networks, each card counts seasons, and nothing says movie.
// An embed model is picked, as on a default install, yet the sync does not
// wait for an index: a TV library has none, since it has no chat yet.
func TestATVLibraryIsCategorizedAsShows(t *testing.T) {
	ctx := context.Background()
	show := func(key, title string, year int, network string, seasons int) fakeplex.Show {
		return fakeplex.Show{RatingKey: key, GUID: "plex://show/" + key, Title: title, Year: year, Studio: network, SeasonCount: seasons, EpisodeCount: 10 * seasons}
	}
	onlyShows := func(fx *fakeplex.Fixture) {
		fx.Sections = []fakeplex.Section{{Key: "5", Title: "TV Shows", Type: "show", Shows: []fakeplex.Show{
			show("500", "Harbor Patrol", 1990, "Fixture Network", 4),
			show("501", "Harbor Patrol: Night Shift", 1996, "Fixture Network", 7),
			show("502", "The Quiet Valley", 2005, "Stubvision", 1),
			show("503", "Salt Road", 2008, "Stubvision", 2),
			show("504", "Low Tide", 2011, "Stubvision", 3),
		}}}
	}
	e := setupFixture(t, store.PlexRoleOwner, map[string]string{ai.ModelRoleCategorize: "judge", ai.ModelRoleEmbed: "judge"}, onlyShows,
		answer("All 2 share the title root 'harbor patrol'. Are they one franchise: a show with its spin-offs",
			`{"keep": true, "members": [1, 2], "title": "Harbor Patrol", "type": "series", "reason": "A show and its spin-off."}`),
		answer("All 3 are from the network Stubvision. Is this a network or streaming service",
			`{"keep": true, "members": [1, 2, 3], "title": "Stubvision Originals", "type": "studio", "reason": "One network."}`),
	)
	tv, err := e.tn.SaveLibrary(ctx, e.conn.ID, "5", "TV Shows", "show", true)
	if err != nil {
		t.Fatal(err)
	}
	e.sync(t)
	if runs := e.categorizeRuns(t); len(runs) != 0 {
		t.Fatalf("a sync before the TV library's first ready index queued %+v", runs)
	}
	// A TV library is indexed like a film library, and categorized once
	// its first index is ready.
	idx, err := e.tn.StartEmbeddingIndex(ctx, tv.ID, "fp", 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.PublishEmbeddingIndex(ctx, idx.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.AfterIndex(ctx, e.tn, tv.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)

	want := []string{
		"Harbor Patrol [series] Harbor Patrol, Harbor Patrol: Night Shift",
		"Stubvision Originals [studio] The Quiet Valley, Salt Road, Low Tide",
	}
	if got := e.staged(t); !slices.Equal(got, want) {
		t.Fatalf("staged:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	reqs := e.llm.Requests()
	if len(reqs) != 2 {
		t.Fatalf("%d requests; want 2", len(reqs))
	}
	for _, req := range reqs {
		var all strings.Builder
		for _, m := range req.Messages {
			all.WriteString(m.Text + "\n")
		}
		text := all.String()
		if !strings.Contains(text, "You help organize a TV library into collections") || strings.Contains(strings.ToLower(text), "movie") {
			t.Errorf("request does not speak of a TV library, or speaks of movies:\n%s", text)
		}
	}
	if !strings.Contains(reqs[0].Messages[len(reqs[0].Messages)-1].Text, "1 | Harbor Patrol (1990, 4 seasons)") {
		t.Errorf("first request's cards do not count seasons: %q", reqs[0].Messages[len(reqs[0].Messages)-1].Text)
	}
	if err := e.llm.AssertDone(); err != nil {
		t.Error(err)
	}
}

// libraryIDs returns the IDs of the connection's libraries, as a sync of
// the whole server hands them to AfterSync.
func (e *env) libraryIDs(t *testing.T) []string {
	t.Helper()
	libs, err := e.tn.Libraries(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, l := range libs {
		if l.ConnectionID == e.conn.ID {
			ids = append(ids, l.ID)
		}
	}
	return ids
}

// RunRecounts queues the recount a stale status asked for, and returns once
// its context ends.
func TestRunRecountsQueuesWhatStatusAsks(t *testing.T) {
	ctx := context.Background()
	e := setup(t, store.PlexRoleOwner)
	e.sync(t)
	lib := e.library(t)
	woke := make(chan struct{}, 1)
	e.svc.Wake = func() { woke <- struct{}{} }
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); e.svc.RunRecounts(runCtx, func(err error) { t.Error(err) }) }()

	if st, err := e.svc.Status(ctx, e.tn, lib.ID); err != nil || !st.Stale {
		t.Fatalf("Status = %+v, %v; want stale", st, err)
	}
	<-woke
	if _, err := e.tn.ActiveJobRun(ctx, SummaryJobType, []byte(lib.ID)); err != nil {
		t.Errorf("no recount queued: %v", err)
	}
	cancel()
	<-done
}

// A recount for a user who is gone queues nothing and is not a failure.
func TestQueueRecountForAGoneUser(t *testing.T) {
	e := setup(t, store.PlexRoleOwner)
	if err := e.svc.queueRecount(context.Background(), recount{userID: "gone", libraryID: "lib"}); err != nil {
		t.Errorf("queueRecount = %v, want nil", err)
	}
}

// A full recount queue drops a request rather than hold Status up; the next
// status of that still-stale library asks again.
func TestAFullRecountQueueDropsTheRequest(t *testing.T) {
	var q recountQueue
	for i := range maxRecounts + 1 {
		q.ask(recount{userID: "u", libraryID: fmt.Sprint(i)})
	}
	if got := len(q.c()); got != maxRecounts {
		t.Errorf("queued %d recounts, want %d", got, maxRecounts)
	}
}

func TestAdditionTitle(t *testing.T) {
	titles := map[string]string{"a": "Heat", "b": "Ronin", "s": "Star Trek: Voyager"}
	tests := []struct {
		items     []string
		mediaType string
		want      string
	}{
		{[]string{"a"}, "movie", "Add Heat to Crime"},
		{[]string{"a", "b"}, "movie", "Add 2 movies to Crime"},
		{[]string{"s"}, "show", "Add Star Trek: Voyager to Crime"},
		{[]string{"s", "a"}, "show", "Add 2 shows to Crime"},
	}
	for _, tt := range tests {
		if got := additionTitle(tt.items, titles, "Crime", tt.mediaType); got != tt.want {
			t.Errorf("additionTitle(%v, %s) = %q; want %q", tt.items, tt.mediaType, got, tt.want)
		}
	}
}

// Every kind of library has its prompts, with a question for each type of
// group the candidate engine finds.
func TestEveryMediaKindHasPrompts(t *testing.T) {
	for _, k := range media.Kinds {
		p, ok := kindPrompts[k.Type]
		if !ok {
			t.Errorf("%s: no prompts", k.Type)
			continue
		}
		for _, typ := range []proposals.Type{proposals.TypeSeries, proposals.TypeDirector, proposals.TypeStudio, proposals.TypeLabel} {
			if p.questions[typ] == "" {
				t.Errorf("%s: no %s question", k.Type, typ)
			}
		}
	}
}
