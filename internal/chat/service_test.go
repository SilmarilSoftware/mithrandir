package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/auth/seal"
	"github.com/SilmarilSoftware/mithrandir/internal/catalog"
	"github.com/SilmarilSoftware/mithrandir/internal/chat"
	"github.com/SilmarilSoftware/mithrandir/internal/connections"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/fakeplex"
	"github.com/SilmarilSoftware/mithrandir/internal/index"
	"github.com/SilmarilSoftware/mithrandir/internal/jobs"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/plex"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
	"github.com/SilmarilSoftware/mithrandir/internal/store/storetest"
)

var t0 = time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

type turnEnv struct {
	st     *store.Store
	dbPath string
	tn     *store.Tenant
	svc    *chat.Service
	runner *jobs.Runner
	llm    *fakellm.Fake
	events *events.Broker
	conv   store.Conversation
	// keaton are the item IDs of Buster Keaton's films.
	keaton []string
	// stepsMayGoUnused skips the check that the turn used every step of
	// the script, for a test that cuts turns short on purpose.
	stepsMayGoUnused bool
}

// setupTurn syncs the small fixture for a server owner, points the chat
// role at fakellm following script, and starts a conversation.
func setupTurn(t *testing.T, script fakellm.Script, provider store.AIProvider) *turnEnv {
	t.Helper()
	return setupTurnAs(t, store.PlexRoleOwner, script, provider)
}

// setupTurnAs is setupTurn for a user with the given role on the server.
func setupTurnAs(t *testing.T, role store.PlexRole, script fakellm.Script, provider store.AIProvider) *turnEnv {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	e := setupTurnOn(t, fx, role, script, provider)
	page, err := e.tn.FilterItems(context.Background(), e.conv.LibraryID, store.ItemFilter{Director: "Buster Keaton"}, 0, 10)
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("Keaton films = %+v, %v", page, err)
	}
	for _, it := range page.Items {
		e.keaton = append(e.keaton, it.ID)
	}
	return e
}

// setupTurnOn syncs fx, whose server must have one library, for a user with
// the given role, points the chat role at fakellm following script, and
// starts a conversation in the library.
func setupTurnOn(t *testing.T, fx fakeplex.Fixture, role store.PlexRole, script fakellm.Script, provider store.AIProvider) *turnEnv {
	t.Helper()
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "m.db")
	st := storetest.Open(t, dbPath, store.Options{Clock: func() time.Time { return t0 }})
	u, err := st.CreateUser(ctx, store.NewUser{PlexUUID: "plex-a", Role: store.RoleAdmin})
	if err != nil {
		t.Fatal(err)
	}
	e := &turnEnv{st: st, dbPath: dbPath}
	if e.tn, err = st.Tenant(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	sealer, err := seal.New(make([]byte, seal.KeySize), zeros{})
	if err != nil {
		t.Fatal(err)
	}
	plexSrv := httptest.NewServer(fakeplex.New(fx, fakeplex.Options{}))
	t.Cleanup(plexSrv.Close)
	token, err := sealer.Seal([]byte(fx.Server.AccessToken), connections.ServerTokenAD("conn-1"))
	if err != nil {
		t.Fatal(err)
	}
	conn, err := e.tn.SavePlexConnection(ctx, store.PlexConnection{
		ID: "conn-1", MachineIdentifier: fx.Server.MachineIdentifier, Role: role,
		BaseURL: plexSrv.URL, EndpointKind: store.EndpointLocal, ServerTokenSealed: token, VerifiedAt: t0,
	})
	if err != nil {
		t.Fatal(err)
	}
	pickLibraries(t, e.tn, conn.ID, fx)

	script.Models = append(script.Models, "fake-embed")
	e.llm = fakellm.New(script)
	llmSrv := httptest.NewServer(e.llm)
	t.Cleanup(llmSrv.Close)
	t.Cleanup(func() {
		if e.stepsMayGoUnused {
			return
		}
		if err := e.llm.AssertDone(); err != nil {
			t.Error(err)
		}
	})
	provider.ID, provider.Type, provider.Name, provider.BaseURL = "prov-1", ai.TypeOpenAICompatible, "Fake", llmSrv.URL+"/v1"
	provider.Tools = true
	if _, err := st.BootstrapAIProvider(ctx, provider, map[string]string{ai.ModelRoleChat: "fake-chat", ai.ModelRoleEmbed: "fake-embed"}); err != nil {
		t.Fatal(err)
	}
	settings := &ai.Settings{Sealer: sealer, NewID: func() string { return "id" }, Usage: st, Clock: func() time.Time { return t0 }}

	e.runner = jobs.New(st, jobs.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Backoff: func(int) time.Duration { return 0 }})
	e.events = events.NewBroker()
	e.svc = &chat.Service{Store: st, Wake: e.runner.Wake, Events: e.events, Embed: settings.RoleEmbedModel, Model: func(ctx context.Context) (ai.Model, error) {
		return settings.RoleModel(ctx, ai.ModelRoleChat)
	}, PickedModel: func(ctx context.Context, pick store.ChatPick) (ai.Model, error) {
		p, err := st.OfferedChatProvider(ctx, pick.ProviderID, pick.Model)
		if err != nil {
			return nil, err
		}
		return settings.ProviderModel(ctx, p, pick.Model, ai.ModelRoleChat)
	}}
	indexer := &index.Service{Store: st, Wake: e.runner.Wake, Embedder: settings.RoleEmbedModel}
	cat := &catalog.Service{Store: st, Sealer: sealer, AfterSync: indexer.AfterSync, NewPMS: func(_, token string) (catalog.PMS, error) {
		return plex.NewPMSClient(plexSrv.URL, token, plex.Identity{ClientIdentifier: "test"}, &http.Client{})
	}}
	e.runner.Register(catalog.SyncJobType, cat.Sync)
	e.runner.Register(index.JobType, indexer.Run)
	e.runner.Register(chat.JobType, e.svc.Run)
	if _, _, err := cat.StartSync(ctx, e.tn, conn.ID); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	libs, err := e.tn.Libraries(ctx)
	if err != nil || len(libs) != 1 {
		t.Fatalf("Libraries = %+v, %v", libs, err)
	}
	// A titled conversation, so turns make no title call; the title tests
	// start an untitled one.
	if e.conv, err = e.tn.CreateConversation(ctx, libs[0].ID, "Test chat"); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *turnEnv) drain(t *testing.T) {
	t.Helper()
	if _, err := e.runner.Drain(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// send sends text, runs the turn and returns its job run.
func (e *turnEnv) send(t *testing.T, text string) store.JobRun {
	t.Helper()
	ctx := context.Background()
	_, run, err := e.svc.Send(ctx, e.tn, e.conv.ID, text)
	if err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if run, err = e.tn.JobRun(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	return run
}

func (e *turnEnv) messages(t *testing.T) []store.ChatMessage {
	t.Helper()
	msgs, err := e.tn.ChatMessages(context.Background(), e.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	return msgs
}

func roles(msgs []store.ChatMessage) string {
	var out []string
	for _, m := range msgs {
		out = append(out, m.Role)
	}
	return strings.Join(out, ",")
}

func drafts(t *testing.T, e *turnEnv) []chat.Draft {
	t.Helper()
	saved, err := e.tn.ChatDrafts(context.Background(), e.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var out []chat.Draft
	for _, s := range saved {
		var d chat.Draft
		if err := json.Unmarshal(s.Draft, &d); err != nil {
			t.Fatal(err)
		}
		out = append(out, d)
	}
	return out
}

func TestTurnDraftsAProposalFromTheLibrary(t *testing.T) {
	ctx := context.Background()
	script, err := fakellm.LoadFile("../../testdata/fakellm/chat-turn-draft.json")
	if err != nil {
		t.Fatal(err)
	}
	e := setupTurn(t, script, store.AIProvider{ContextTokens: 8192})
	run := e.send(t, "Make me a Buster Keaton collection")
	if run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}

	msgs := e.messages(t)
	if got := roles(msgs); got != "user,assistant,tool,assistant,tool,assistant" {
		t.Fatalf("roles = %s", got)
	}
	if c := msgs[1].ToolCalls; len(c) != 1 || c[0].Name != "filter_library" || msgs[1].InputTokens != 1 {
		t.Errorf("first reply = %+v", msgs[1])
	}
	if r := msgs[2].ToolResults; len(r) != 1 || r[0].CallID != msgs[1].ToolCalls[0].ID || !strings.Contains(string(r[0].Output), "The General") {
		t.Errorf("filter result = %+v", r)
	}
	if !strings.Contains(msgs[5].Text, "Stage it") {
		t.Errorf("final reply = %q", msgs[5].Text)
	}

	// The draft names items by ID, once each, and points at its message.
	d := drafts(t, e)
	if len(d) != 1 || d[0].Title != "Buster Keaton" || d[0].Type != "director" || d[0].Target != "collection" ||
		!slices.Equal(slices.Sorted(slices.Values(d[0].Items)), slices.Sorted(slices.Values(e.keaton))) {
		t.Fatalf("drafts = %+v, want Keaton's films %v", d, e.keaton)
	}
	if saved, _ := e.tn.ChatDrafts(ctx, e.conv.ID); saved[0].MessageID != msgs[3].ID {
		t.Errorf("draft message = %s, want the draft_proposal call %s", saved[0].MessageID, msgs[3].ID)
	}
	// Nothing is staged, the aliases are kept, and every call is metered.
	if props, _ := e.tn.LibraryProposals(ctx, e.conv.LibraryID, store.ProposalFilter{Limit: 10}); len(props) != 0 {
		t.Errorf("staged %d proposals", len(props))
	}
	if ids, _ := e.tn.ChatAliases(ctx, e.conv.ID); len(ids) != 3 {
		t.Errorf("aliases = %v, want the three cards", ids)
	}
	if b, _ := e.st.AITokenBudget(ctx, "prov-1", t0.AddDate(0, -1, 0)); b.Used != 6 {
		t.Errorf("tokens used = %d, want 6 from three calls", b.Used)
	}
	// The model was sent the tool results and its own calls back.
	reqs := e.llm.Requests()
	if len(reqs) != 3 || len(reqs[2].Messages) != 6 {
		t.Errorf("requests = %+v", reqs)
	}
}

func TestAskUserEndsTheTurnWithAQuestion(t *testing.T) {
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "ask_user", Arguments: json.RawMessage(`{"question":"Which decade?"}`)}}}},
		{Expect: fakellm.Expect{LastUserContains: "1920s"}, Reply: fakellm.Reply{Text: "Here are some."}},
	}}, store.AIProvider{})
	if run := e.send(t, "Something old"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}
	msgs := e.messages(t)
	if got := roles(msgs); got != "user,assistant,tool,assistant" || msgs[3].Text != "Which decade?" {
		t.Fatalf("messages = %s, last %q", got, msgs[len(msgs)-1].Text)
	}
	// The answer starts the next turn, with the question in its history.
	if run := e.send(t, "The 1920s"); run.Status != store.JobSucceeded {
		t.Fatalf("second turn = %s %q", run.Status, run.Error)
	}
	if reqs := e.llm.Requests(); len(reqs[1].Messages) != 6 {
		t.Errorf("second turn sent %d messages, want the system prompt and five", len(reqs[1].Messages))
	}
}

// turnDebug is the debug the turn that answered a user message saved.
func turnDebug(t *testing.T, e *turnEnv, messageID string) chat.TurnDebug {
	t.Helper()
	a, err := e.tn.Admin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	turns, err := a.ChatDebugTurns(context.Background(), messageID)
	if err != nil {
		t.Fatal(err)
	}
	row := turns[len(turns)-1]
	var d chat.TurnDebug
	if err := json.Unmarshal(row.Debug, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestInvalidDraftGetsOneRetryThenAStructuredCall(t *testing.T) {
	ctx := context.Background()
	bad := func(items string) fakellm.Step {
		return fakellm.Step{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "draft_proposal",
			Arguments: json.RawMessage(`{"title":"Keaton","type":"director","explanation":"x","items":` + items + `}`)}}}}
	}
	tests := []struct {
		name       string
		structured string
		wantErr    string
	}{
		{name: "fixed", structured: `{"title":"Keaton","type":"director","items":[1,2],"explanation":"Two Keatons."}`},
		{name: "still invalid", structured: `{"title":"Keaton","type":"director","items":[7,8],"explanation":"x"}`,
			wantErr: "could not draft a valid proposal: no item has the alias 7"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				bad("[1, 9]"), bad("[]"),
				{Expect: fakellm.Expect{LastUserContains: "give 2 to 200 item aliases"}, Reply: fakellm.Reply{Text: tt.structured}},
			}}, store.AIProvider{})
			// The aliases an earlier turn handed out still stand.
			if err := e.tn.SaveChatAliases(ctx, e.conv.ID, e.keaton); err != nil {
				t.Fatal(err)
			}
			run := e.send(t, "Keaton please")
			msgs := e.messages(t)
			// The debug keeps all three calls; the last one sent its own
			// request instead of the conversation.
			if dbg := turnDebug(t, e, msgs[0].ID); len(dbg.Rounds) != 3 || len(dbg.Rounds[1].Request) != 0 ||
				len(dbg.Rounds[2].Request) != 1 || !strings.Contains(dbg.Rounds[2].Request[0].Text, "give 2 to 200") ||
				!strings.Contains(dbg.Error, tt.wantErr) || (tt.wantErr == "") != (dbg.Error == "") {
				t.Errorf("debug = %+v", dbg)
			}
			if tt.wantErr != "" {
				if run.Status != store.JobFailed || !strings.Contains(run.Error, tt.wantErr) || len(drafts(t, e)) != 0 {
					t.Fatalf("turn = %s %q, want it to fail with %q and no draft", run.Status, run.Error, tt.wantErr)
				}
				return
			}
			if run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q", run.Status, run.Error)
			}
			if got := roles(msgs); got != "user,assistant,tool,assistant,tool,assistant" {
				t.Fatalf("roles = %s", got)
			}
			if r := msgs[2].ToolResults[0].Output; !strings.Contains(string(r), "no item has the alias 9") {
				t.Errorf("first draft result = %s, want the error for the model", r)
			}
			d := drafts(t, e)
			if len(d) != 1 || !slices.Equal(d[0].Items, e.keaton[:2]) {
				t.Errorf("drafts = %+v, want the first two Keaton films", d)
			}
		})
	}
}

func TestSendChecksTheModelAndTheMessage(t *testing.T) {
	ctx := context.Background()
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{Text: "Hello."}},
	}}, store.AIProvider{ContextTokens: 4096, MonthlyTokenCap: 2})

	if _, _, err := e.svc.Send(ctx, e.tn, e.conv.ID, "  "); !errors.Is(err, chat.ErrEmptyMessage) {
		t.Errorf("empty message = %v", err)
	}
	if _, _, err := e.svc.Send(ctx, e.tn, e.conv.ID, strings.Repeat("long ", 2000)); !errors.Is(err, chat.ErrOverBudget) {
		t.Errorf("message over the budget = %v", err)
	}
	if run := e.send(t, "Hi"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}
	// The first turn used the provider's monthly cap; the next one fails
	// before any request.
	run := e.send(t, "Hi again")
	if run.Status != store.JobFailed || !strings.Contains(run.Error, "monthly token cap") {
		t.Errorf("turn over the cap = %s %q", run.Status, run.Error)
	}
	if msgs := e.messages(t); roles(msgs) != "user,assistant,user" {
		t.Errorf("roles = %s", roles(msgs))
	}
}

// TestManyToolCallsAtOnceDoNotFailTheTurn replays a GPT-6 round that looked
// up five known films by director and year at once, which the old cap of 4
// tool calls per reply failed, and a larger one: every call runs.
func TestManyToolCallsAtOnceDoNotFailTheTurn(t *testing.T) {
	lookups := []string{
		`{"director":"Garry Marshall","year":2011}`, `{"director":"Rob Reiner","year":1989}`,
		`{"director":"Billy Wilder","year":1960}`, `{"director":"Nancy Meyers","year":2006}`,
		`{"director":"John Landis","year":1983}`, `{"director":"Frank Capra","year":1946}`,
		`{"director":"Bob Clark","year":1983}`, `{"director":"Jon Favreau","year":2003}`,
		`{"director":"Chris Columbus","year":1990}`, `{"director":"Richard Curtis","year":2003}`,
	}
	tests := []struct {
		name  string
		calls int
	}{
		{"five at once", 5},
		{"ten at once", 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []fakellm.ToolCall
			for _, args := range lookups[:tt.calls] {
				calls = append(calls, fakellm.ToolCall{Name: "filter_library", Arguments: json.RawMessage(args)})
			}
			e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				{Reply: fakellm.Reply{ToolCalls: calls}},
				{Reply: fakellm.Reply{Text: "Here are your holiday films."}},
			}}, store.AIProvider{})
			if run := e.send(t, "Lets make a collection for Holliday movies think Christmas and new years"); run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q, want it to succeed", run.Status, run.Error)
			}
			msgs := e.messages(t)
			if got := roles(msgs); got != "user,assistant,tool,assistant" {
				t.Fatalf("roles = %s", got)
			}
			results := msgs[2].ToolResults
			if len(results) != tt.calls {
				t.Fatalf("%d results for %d calls", len(results), tt.calls)
			}
			for i, r := range results {
				var out struct{ Error string }
				if err := json.Unmarshal(r.Output, &out); err != nil || out.Error != "" {
					t.Errorf("result %d = %s, want it run", i, r.Output)
				}
			}
		})
	}
}

// A tool input over the argument budget gets an error for that call only;
// the other calls run and the turn goes on.
func TestOversizedToolInputFailsOnlyItsCall(t *testing.T) {
	// The fake chat model's window is unknown, so its turn gets the 4k
	// budget; 1000 is the turn's fixed estimate.
	big := `{"query":"` + strings.Repeat("x", chat.NewBudget(0, 1000).ToolArgument*3+30) + `"}`
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{
			{Name: "search_library", Arguments: json.RawMessage(big)},
			{Name: "filter_library", Arguments: json.RawMessage(`{"genre":"Comedy"}`)},
		}}},
		{Reply: fakellm.Reply{Text: "Here are some comedies."}},
	}}, store.AIProvider{})
	if run := e.send(t, "Comedies"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q, want it to succeed", run.Status, run.Error)
	}
	msgs := e.messages(t)
	if got := roles(msgs); got != "user,assistant,tool,assistant" {
		t.Fatalf("roles = %s", got)
	}
	results := msgs[2].ToolResults
	if len(results) != 2 || !strings.Contains(string(results[0].Output), "input too large") || strings.Contains(string(results[1].Output), `"error"`) {
		t.Errorf("results = %+v, want only the first refused", results)
	}
}

func TestDraftChecksItemsAndTarget(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name    string
		role    store.PlexRole
		args    string
		wantErr string // the tool result's error; empty when the draft is saved
		target  string
	}{
		{name: "owner gets a collection", role: store.PlexRoleOwner, args: `"items":[1,2]`, target: "collection"},
		{name: "shared user gets a playlist", role: store.PlexRoleShared, args: `"items":[1,2]`, target: "playlist"},
		{name: "shared user cannot have a collection", role: store.PlexRoleShared, args: `"items":[1,2],"target":"collection"`,
			wantErr: "only the server owner can have collections"},
		{name: "item outside the library", role: store.PlexRoleOwner, args: `"items":[1,3]`, wantErr: "item 3 is not in this library"},
		{name: "unknown type", role: store.PlexRoleOwner, args: `"items":[1,2],"type":"mood"`, wantErr: `unknown type \"mood\"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := `{"title":"Keaton","type":"director","explanation":"x",` + tt.args + `}`
			if strings.Contains(tt.args, `"type"`) {
				args = `{"title":"Keaton","explanation":"x",` + tt.args + `}`
			}
			e := setupTurnAs(t, tt.role, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "draft_proposal", Arguments: json.RawMessage(args)}}}},
				{Reply: fakellm.Reply{Text: "Done."}},
			}}, store.AIProvider{})
			// Alias 3 is an item ID no library of the user has.
			if err := e.tn.SaveChatAliases(ctx, e.conv.ID, append(e.keaton[:2:2], "item-elsewhere")); err != nil {
				t.Fatal(err)
			}
			if run := e.send(t, "Keaton please"); run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q", run.Status, run.Error)
			}
			result := string(e.messages(t)[2].ToolResults[0].Output)
			d := drafts(t, e)
			if tt.wantErr != "" {
				if len(d) != 0 || !strings.Contains(result, tt.wantErr) {
					t.Errorf("drafts = %+v, result %s; want no draft and %q", d, result, tt.wantErr)
				}
				return
			}
			if len(d) != 1 || string(d[0].Target) != tt.target || !slices.Equal(d[0].Items, e.keaton[:2]) {
				t.Errorf("drafts = %+v, want one %s of two Keaton films", d, tt.target)
			}
		})
	}
}

func TestAnAcceptedDraftResetsTheRetry(t *testing.T) {
	draft := func(items string) fakellm.Step {
		return fakellm.Step{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "draft_proposal",
			Arguments: json.RawMessage(`{"title":"Keaton","type":"director","explanation":"x","items":` + items + `}`)}}}}
	}
	// Fail, accept, fail: the last failure is a first failure again, so the
	// model gets the error and answers; no structured call follows.
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		draft("[9]"), draft("[1,2]"), draft("[9]"), {Reply: fakellm.Reply{Text: "One draft is ready."}},
	}}, store.AIProvider{})
	if err := e.tn.SaveChatAliases(context.Background(), e.conv.ID, e.keaton); err != nil {
		t.Fatal(err)
	}
	if run := e.send(t, "Keaton please"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}
	if d := drafts(t, e); len(d) != 1 {
		t.Errorf("drafts = %+v, want only the accepted one", d)
	}
	if got := roles(e.messages(t)); got != "user,assistant,tool,assistant,tool,assistant,tool,assistant" {
		t.Errorf("roles = %s", got)
	}
}

// TestTurnSearchesTheIndex checks that a turn's search_library reaches the
// embed model and the library's ready index, which the sync built.
func TestTurnSearchesTheIndex(t *testing.T) {
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: json.RawMessage(`{"query":"silent comedy","limit":2}`)}}}},
		{Reply: fakellm.Reply{Text: "Here are two."}},
	}}, store.AIProvider{})
	if run := e.send(t, "Something funny"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}
	var got chat.SearchResult
	if err := json.Unmarshal(e.messages(t)[2].ToolResults[0].Output, &got); err != nil {
		t.Fatal(err)
	}
	if got.Note != "" || strings.Count(got.Cards, "\n") != 1 {
		t.Errorf("search result = %+v, want two cards", got)
	}
}

func TestARecoveredTurnReplacesTheRoundTheRestartCutOff(t *testing.T) {
	ctx := context.Background()
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Expect: fakellm.Expect{LastUserContains: "Keaton"}, Reply: fakellm.Reply{Text: "Here is a fresh answer."}},
	}}, store.AIProvider{})
	user, run, err := e.svc.Send(ctx, e.tn, e.conv.ID, "Something with Keaton")
	if err != nil {
		t.Fatal(err)
	}
	// A previous process took the turn, saved part of its round and a
	// draft, and stopped before finishing.
	if _, ok, err := e.st.ReceiveJob(ctx); err != nil || !ok {
		t.Fatalf("ReceiveJob = %v, %v", ok, err)
	}
	call, err := e.tn.AppendChatMessage(ctx, store.NewChatMessage{
		ConversationID: e.conv.ID, Role: "assistant",
		ToolCalls: []store.ToolCall{{ID: "c1", Name: "draft_proposal", Input: json.RawMessage(`{}`)}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.SaveChatDraft(ctx, e.conv.ID, call.ID, json.RawMessage(`{"title":"Stale"}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tn.AppendChatMessage(ctx, store.NewChatMessage{
		ConversationID: e.conv.ID, Role: "tool",
		ToolResults: []store.ToolResult{{CallID: "c1", Name: "draft_proposal", Output: json.RawMessage(`{"ok":true}`)}},
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := e.runner.Recover(ctx); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if run, err = e.tn.JobRun(ctx, run.ID); err != nil || run.Status != store.JobSucceeded || run.Attempts != 2 {
		t.Fatalf("turn = %+v, %v; want success on attempt 2", run, err)
	}
	// The round shows once: the user's message and the rerun's answer.
	msgs := e.messages(t)
	if got := roles(msgs); got != "user,assistant" || msgs[0].ID != user.ID || msgs[1].Text != "Here is a fresh answer." {
		t.Fatalf("messages = %s %+v, want the user's message and one answer", got, msgs)
	}
	if d := drafts(t, e); len(d) != 0 {
		t.Errorf("drafts = %+v, want the cut-off round's draft gone", d)
	}
}

func TestSeededTurnFindsItemsLikeTheSeed(t *testing.T) {
	ctx := context.Background()
	script, err := fakellm.LoadFile("../../testdata/fakellm/chat-more-like-this.json")
	if err != nil {
		t.Fatal(err)
	}
	e := setupTurn(t, script, store.AIProvider{ContextTokens: 8192})
	seed, err := e.tn.Item(ctx, e.conv.LibraryID, e.keaton[0])
	if err != nil {
		t.Fatal(err)
	}
	if e.conv, err = e.tn.CreateSeededConversation(ctx, e.conv.LibraryID, "Seeded", store.ConversationSeed{ItemID: seed.ID}); err != nil {
		t.Fatal(err)
	}
	if run := e.send(t, "More like this"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}

	// The model is told the seed's card with alias 1 before any tool call.
	reqs := e.llm.Requests()
	if sys := reqs[0].Messages[0]; sys.Role != "system" || !strings.Contains(sys.Text, "1 | "+seed.Title) {
		t.Errorf("first request's system prompt = %+v, want the seed's card", sys)
	}
	msgs := e.messages(t)
	if got := roles(msgs); got != "user,assistant,tool,assistant,tool,assistant" {
		t.Fatalf("roles = %s", got)
	}
	var similar struct{ Cards string }
	if r := msgs[2].ToolResults; len(r) != 1 || r[0].Name != "similar_items" || json.Unmarshal(r[0].Output, &similar) != nil ||
		len(strings.Split(similar.Cards, "\n")) != 2 || strings.Contains(similar.Cards, seed.Title) {
		t.Errorf("similar_items result = %+v, want two cards without the seed", r)
	}
	d := drafts(t, e)
	if len(d) != 1 || len(d[0].Items) != 3 || d[0].Items[0] != seed.ID {
		t.Fatalf("drafts = %+v, want the seed and two similar films", d)
	}
	if ids, _ := e.tn.ChatAliases(ctx, e.conv.ID); len(ids) != 3 || ids[0] != seed.ID {
		t.Errorf("aliases = %v, want the seed first", ids)
	}
}

// pickLibraries turns on the fixture's film and TV libraries before the
// first sync, as an admin does in setup: an admin's libraries start off.
func pickLibraries(t *testing.T, tn *store.Tenant, connectionID string, fx fakeplex.Fixture) {
	t.Helper()
	for _, sec := range fx.Sections {
		if !media.Supported(sec.Type) {
			continue
		}
		if _, err := tn.SaveLibrary(context.Background(), connectionID, sec.Key, sec.Title, sec.Type, true); err != nil {
			t.Fatal(err)
		}
	}
}

// The server owner's chat can draft adding films to a managed collection;
// a shared user's chat has no such tool, and its prompt does not offer one.
func TestOwnerDraftsAnAddition(t *testing.T) {
	ctx := context.Background()
	for _, role := range []store.PlexRole{store.PlexRoleOwner, store.PlexRoleShared} {
		t.Run(string(role), func(t *testing.T) {
			e := setupTurnAs(t, role, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "draft_addition",
					Arguments: json.RawMessage(`{"collection":"keaton","items":[1,2],"explanation":"More Keaton."}`)}}}},
				{Reply: fakellm.Reply{Text: "Done."}},
			}}, store.AIProvider{})
			col, err := e.tn.AdoptOutput(ctx, store.Adoption{LibraryID: e.conv.LibraryID, Kind: "collection", RatingKey: "70", Title: "Keaton"})
			if err != nil {
				t.Fatal(err)
			}
			if err := e.tn.SaveChatAliases(ctx, e.conv.ID, e.keaton[:2]); err != nil {
				t.Fatal(err)
			}
			if run := e.send(t, "Add these to Keaton"); run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q", run.Status, run.Error)
			}
			system := e.llm.Requests()[0].Messages[0].Text
			d := drafts(t, e)
			if role == store.PlexRoleShared {
				result := string(e.messages(t)[2].ToolResults[0].Output)
				if len(d) != 0 || !strings.Contains(result, "no tool named") || strings.Contains(system, "draft_addition") {
					t.Errorf("shared user: drafts %+v, result %s; want no draft_addition tool or prompt", d, result)
				}
				return
			}
			if len(d) != 1 || d[0].OutputID != col.ID || d[0].Title != "Add 2 movies to Keaton" || !slices.Equal(d[0].Items, e.keaton[:2]) {
				t.Errorf("drafts = %+v, want one addition of two Keaton films to %s", d, col.ID)
			}
			if !strings.Contains(system, chat.AdditionPrompt) {
				t.Errorf("owner's system prompt = %q, want it to offer draft_addition", system)
			}
		})
	}
}

// A later turn is sent the earlier turns' questions and replies, however
// much their tool results took: when the results no longer fit the history
// room, their cards are cut to alias and title first, so "add both" still
// finds the two movies the last reply named, and their aliases. Before, the
// whole earlier turn was dropped and the model asked which movies the user
// meant (Mike's Christmas chat, 2026-12-20).
func TestALaterTurnKeepsTheRepliesOfABusyTurn(t *testing.T) {
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	for i := range fx.Sections[0].Movies {
		m := &fx.Sections[0].Movies[i]
		m.Cast = []string{"Actor One", "Actor Two", "Actor Three", "Actor Four"}
		m.Summary = strings.Repeat("A silent picture full of chases, stunts and quiet moments that audiences still love. ", 6)
	}
	const reply = "The General (1926) and Sherlock Jr. (1924) would suit it. Add both?"
	e := setupTurnOn(t, fx, store.PlexRoleOwner, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{
			{Name: "filter_library", Arguments: json.RawMessage(`{"limit":50}`)},
			{Name: "filter_library", Arguments: json.RawMessage(`{"limit":50,"offset":0,"decade":1920}`)},
		}}},
		{Reply: fakellm.Reply{Text: reply}},
		{Reply: fakellm.Reply{Text: "Which collection?"}},
	}}, store.AIProvider{ContextTokens: 16384})
	for _, text := range []string{"Which silent comedies should I add?", "Add both"} {
		if run := e.send(t, text); run.Status != store.JobSucceeded {
			t.Fatalf("turn %q = %s %q", text, run.Status, run.Error)
		}
	}
	// The first turn's question and results, as its second call sent them,
	// and its reply.
	full := len(reply) / 3
	for _, m := range e.llm.Requests()[1].Messages {
		if m.Role != "system" {
			full += len(m.Text) / 3
		}
	}
	if room := chat.NewBudget(16384, 1000).History; full <= room {
		t.Fatalf("the first turn is about %d tokens, within the %d of history room: the test proves nothing", full, room)
	}

	sent := e.llm.Requests()[2].Messages
	var texts []string
	var results string
	for _, m := range sent {
		texts = append(texts, m.Role+": "+m.Text)
		if m.Role == "tool" {
			results += m.Text
		}
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{"user: Which silent comedies should I add?", "assistant: " + reply, "user: Add both"} {
		if !strings.Contains(all, want) {
			t.Errorf("second turn sent:\n%s\nwant it to include %q", all, want)
		}
	}
	for _, want := range []string{e.card(t, "The General", 1926), e.card(t, "Sherlock Jr.", 1924)} {
		if !strings.Contains(results, want) {
			t.Errorf("second turn's tool results = %.400s, want the card %q", results, want)
		}
	}
	if strings.Contains(results, "quiet moments") {
		t.Errorf("second turn's tool results kept the summaries: %.400s", results)
	}
}

// card is how a shortened card of the conversation's movie with title
// starts: its alias, its title and its year.
func (e *turnEnv) card(t *testing.T, title string, year int) string {
	t.Helper()
	ctx := context.Background()
	page, err := e.tn.FilterItems(ctx, e.conv.LibraryID, store.ItemFilter{}, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := e.tn.ChatAliases(ctx, e.conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range page.Items {
		if alias := slices.Index(ids, it.ID) + 1; it.Title == title && alias > 0 {
			return fmt.Sprintf("%d | %s (%d", alias, title, year)
		}
	}
	t.Fatalf("%s has no alias in this chat", title)
	return ""
}

// A mention reaches the model as @Title with a note naming the collection,
// and the conversation's title, from the first message, shows it plainly.
func TestMentionReachesTheModel(t *testing.T) {
	ctx := context.Background()
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{Text: "Here are more."}},
		{Reply: fakellm.Reply{Text: "."}}, // no usable title: the first words stand in
	}}, store.AIProvider{})
	col, err := e.tn.AdoptOutput(ctx, store.Adoption{LibraryID: e.conv.LibraryID, Kind: "collection", RatingKey: "70", Title: "Keaton"})
	if err != nil {
		t.Fatal(err)
	}
	untitled, err := e.tn.CreateConversation(ctx, e.conv.LibraryID, "")
	if err != nil {
		t.Fatal(err)
	}
	e.conv = untitled
	if run := e.send(t, "More for @[Keaton](output:"+col.ID+") please"); run.Status != store.JobSucceeded {
		t.Fatalf("turn = %s %q", run.Status, run.Error)
	}
	msgs := e.llm.Requests()[0].Messages
	got := msgs[len(msgs)-1].Text
	want := "More for @Keaton please\n\n" + `(@Keaton is the user's collection "Keaton" in this library, with 0 movies. ` +
		`To add movies to it, call draft_addition with collection "Keaton".)`
	if got != want {
		t.Errorf("user message sent = %q\nwant %q", got, want)
	}
	if saved := e.messages(t)[0].Text; !strings.Contains(saved, "(output:"+col.ID+")") {
		t.Errorf("saved message = %q, want the mention kept", saved)
	}
	conv, err := e.tn.Conversation(ctx, e.conv.ID)
	if err != nil || conv.Title != "More for @Keaton please" {
		t.Errorf("title = %q, %v, want the mention written plainly", conv.Title, err)
	}
}

func TestALaterTurnRevisesTheChatsDraft(t *testing.T) {
	ctx := context.Background()
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
		{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "draft_proposal",
			Arguments: json.RawMessage(`{"title":"Fourth of July","type":"genre","items":[1,2],"explanation":"Fireworks."}`)}}}},
		{Reply: fakellm.Reply{Text: "Drafted."}},
		{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "revise_draft",
			Arguments: json.RawMessage(`{"draft":"Fourth of July","add":[3]}`)}}}},
		{Reply: fakellm.Reply{Text: "Added."}},
	}}, store.AIProvider{ContextTokens: 8192})
	if err := e.tn.SaveChatAliases(ctx, e.conv.ID, e.keaton); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Make a Fourth of July collection", "Add The General too"} {
		if run := e.send(t, text); run.Status != store.JobSucceeded {
			t.Fatalf("turn %q = %s %q", text, run.Status, run.Error)
		}
	}

	// The second turn's prompt lists the draft with its films, so the model
	// works on it rather than on a collection in Plex.
	reqs := e.llm.Requests()
	if first := reqs[0].Messages[0].Text; strings.Contains(first, "Fourth of July") {
		t.Errorf("first turn's prompt = %q, want no drafts yet", first)
	}
	if system := reqs[2].Messages[0].Text; !strings.Contains(system, `- "Fourth of July", a new collection, 2 movies: 1 `) {
		t.Errorf("second turn's prompt = %q, want the draft listed", system)
	}
	// Both drafts are saved at the same clock time, so their order is not
	// fixed: tell them apart by what they replace.
	saved, err := e.tn.ChatDrafts(ctx, e.conv.ID)
	if err != nil || len(saved) != 2 {
		t.Fatalf("saved drafts = %+v, %v; want two", saved, err)
	}
	d := drafts(t, e)
	first, rev := 0, 1
	if d[0].Replaces != "" {
		first, rev = 1, 0
	}
	if d[rev].Replaces != saved[first].ID || d[rev].Title != "Fourth of July" || d[rev].Explanation != "Fireworks." ||
		!slices.Equal(d[rev].Items, e.keaton) {
		t.Errorf("drafts = %+v, want one to replace the other with all three films", d)
	}
	if current := chat.CurrentDrafts(saved); len(current) != 1 || current[0].ID != saved[rev].ID {
		t.Errorf("current drafts = %+v, want only the revision", current)
	}
}

// tvFixture is the small fixture's server with one TV section of three shows
// in place of its movie section.
func tvFixture(t *testing.T) fakeplex.Fixture {
	t.Helper()
	fx, err := fakeplex.LoadFile("../../testdata/fakeplex/small.json")
	if err != nil {
		t.Fatal(err)
	}
	show := func(key, title string, year, seasons int) fakeplex.Show {
		return fakeplex.Show{RatingKey: key, GUID: "plex://show/fake-" + key, Title: title, Year: year, Studio: "Harbor Network",
			Genres: []string{"Drama"}, Summary: "Lifeguards keep a harbor town safe.", SeasonCount: seasons, EpisodeCount: 10 * seasons}
	}
	fx.Sections = []fakeplex.Section{{Key: "1", Title: "TV Shows", Type: "show", Shows: []fakeplex.Show{
		show("3000", "Harbor Patrol", 1990, 4), show("3010", "Harbor Patrol: Night Shift", 1996, 2), show("3020", "The Quiet Valley", 2005, 1),
	}}}
	return fx
}

// Chat in a TV library speaks of shows: its prompts say what an item is,
// its cards give each show's seasons, and its drafts hold shows, for a
// server owner and a shared user alike.
func TestTurnInATVLibraryDraftsShows(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		role   store.PlexRole
		target string
	}{{store.PlexRoleOwner, "collection"}, {store.PlexRoleShared, "playlist"}} {
		t.Run(string(c.role), func(t *testing.T) {
			e := setupTurnOn(t, tvFixture(t), c.role, fakellm.Script{Models: []string{"fake-chat"}, Steps: []fakellm.Step{
				{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "filter_library", Arguments: json.RawMessage(`{"studio":"Harbor Network"}`)}}}},
				{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "inspect_items", Arguments: json.RawMessage(`{"items":[1]}`)}}}},
				{Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "draft_proposal",
					Arguments: json.RawMessage(`{"title":"Harbor Patrol","type":"series","items":[1,2],"explanation":"Both Harbor Patrol shows."}`)}}}},
				{Reply: fakellm.Reply{Text: "I drafted Harbor Patrol."}},
			}}, store.AIProvider{ContextTokens: 8192})
			if run := e.send(t, "Harbor Patrol shows please"); run.Status != store.JobSucceeded {
				t.Fatalf("turn = %s %q", run.Status, run.Error)
			}

			system := e.llm.Requests()[0].Messages[0].Text
			if want := chat.SystemPromptFor(media.Show); !strings.HasPrefix(system, want) ||
				!strings.Contains(system, "never an episode") || strings.Contains(system, "movie library") {
				t.Errorf("system prompt = %q, want the TV library's", system)
			}
			if owner := c.role == store.PlexRoleOwner; owner != strings.Contains(system, chat.AdditionPromptFor(media.Show)) {
				t.Errorf("system prompt offers additions of shows = %v, want %v", !owner, owner)
			}
			msgs := e.messages(t)
			if got := roles(msgs); got != "user,assistant,tool,assistant,tool,assistant,tool,assistant" {
				t.Fatalf("roles = %s", got)
			}
			found := string(msgs[2].ToolResults[0].Output)
			if !strings.Contains(found, "Harbor Patrol (1990, 4 seasons)") || !strings.Contains(found, "Harbor Patrol: Night Shift (1996, 2 seasons)") {
				t.Errorf("filter result = %s, want show cards with their seasons", found)
			}
			if card := string(msgs[4].ToolResults[0].Output); !strings.Contains(card, "seasons: 4, episodes: 40") {
				t.Errorf("inspect result = %s, want the show's seasons and episodes", card)
			}
			d := drafts(t, e)
			if len(d) != 1 || string(d[0].Target) != c.target || len(d[0].Items) != 2 {
				t.Fatalf("drafts = %+v, want one %s of two shows", d, c.target)
			}
			for _, id := range d[0].Items {
				it, err := e.tn.Item(ctx, e.conv.LibraryID, id)
				if err != nil || it.MediaType != "show" || !strings.HasPrefix(it.Title, "Harbor Patrol") {
					t.Errorf("drafted item %s = %+v, %v; want a Harbor Patrol show", id, it, err)
				}
			}
		})
	}
}
