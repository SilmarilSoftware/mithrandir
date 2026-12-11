package loadtest

import (
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"time"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
)

// The fakellm models the app is pointed at.
const (
	modelChat  = "load-chat"
	modelEmbed = "load-embed"
)

// chatSteps is how many chat turns the fakellm script can answer with a
// search; later turns get the fallback text.
const chatSteps = 2000

// script answers each probe chat turn with a search_library call and then
// a line of text, and every other request, such as a categorize question,
// with a "keep: false" verdict. Vectors have the builtin model's 384
// dimensions, so the database holds what a real index holds.
func script() fakellm.Script {
	s := fakellm.Script{
		Unordered: true, Models: []string{modelChat, modelEmbed}, EmbeddingDimensions: 384,
		Fallback: &fakellm.Reply{Text: `{"keep": false, "members": [], "title": "", "type": "genre", "reason": "Load test."}`},
	}
	for i := 1; i <= chatSteps; i++ {
		match := fakellm.Expect{Model: modelChat, LastUserContains: chatPrefix(i)}
		s.Steps = append(s.Steps,
			fakellm.Step{Expect: match, Reply: fakellm.Reply{ToolCalls: []fakellm.ToolCall{{Name: "search_library", Arguments: []byte(`{"query":"quiet films about grief and memory"}`)}}}},
			fakellm.Step{Expect: match, Reply: fakellm.Reply{Text: "Here are a few quiet films about grief."}},
		)
	}
	return s
}

func chatPrefix(i int) string { return fmt.Sprintf("probe %d:", i) }

// searchTerms are what the search probe types: common and rare words, and
// one that matches nothing.
var searchTerms = []string{"the", "river", "silent harbor", "of", "crown", "zzqx"}

// probes are the API calls a person's browser makes, each on a beat. Each
// measures one thing that must stay fast while the app works.
func (r *runner) probes() []probe {
	lib := "/api/v1/libraries/" + r.libraryID
	get := func(path string) func(context.Context) error {
		return func(ctx context.Context) error { return r.c.do(ctx, http.MethodGet, path, nil, nil) }
	}
	rnd := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: a seeded generator, so probe runs repeat exactly
	return []probe{
		// Every page load checks the session; once a minute it writes.
		{name: "session", every: 500 * time.Millisecond, call: get("/api/v1/auth/session")},
		{name: "home", every: 2 * time.Second, call: get("/api/v1/home")},
		{name: "browse first page", every: time.Second, call: get(lib + "/items?limit=60")},
		{name: "browse search", every: time.Second, call: func(ctx context.Context) error {
			q := searchTerms[rnd.IntN(len(searchTerms))]
			return r.c.do(ctx, http.MethodGet, lib+"/items?limit=60&q="+url.QueryEscape(q), nil, nil)
		}},
		{name: "browse deep page", every: 3 * time.Second, call: get(lib + "/items?limit=60&offset=" + itoa(r.o.Movies*9/10))},
		{name: "browse genre filter", every: 3 * time.Second, call: get(lib + "/items?limit=60&genre=Western")},
		{name: "categorize status", every: 5 * time.Second, call: get(lib + "/categorize")},
		{name: "index status", every: 2 * time.Second, call: get(lib + "/index")},
		// A small write, as saving a setting or touching a session does.
		{name: "small write", every: 2 * time.Second, call: func(ctx context.Context) error {
			return r.c.do(ctx, http.MethodPut, "/api/v1/admin/categorize-settings", map[string]bool{"afterSync": false}, nil)
		}},
		// A new sign-in writes a session.
		{name: "sign-in", every: 10 * time.Second, call: func(ctx context.Context) error {
			return newClient(r.app.url).signIn(ctx)
		}},
		// A chat turn is a job: this is how long a person waits for a reply.
		{name: "chat turn", every: 10 * time.Second, call: r.chat},
	}
}

// chat sends one message and waits for its turn to finish.
func (r *runner) chat(ctx context.Context) error {
	r.chatTurn++
	var out struct{ Job job }
	text := chatPrefix(r.chatTurn) + " find quiet films about grief"
	if err := r.c.do(ctx, http.MethodPost, "/api/v1/conversations/"+r.conversationID+"/messages", map[string]string{"text": text}, &out); err != nil {
		return err
	}
	_, err := r.c.waitJob(ctx, out.Job.ID, 100*time.Millisecond, nil)
	return err
}
