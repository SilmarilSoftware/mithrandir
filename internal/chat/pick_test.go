package chat_test

import (
	"context"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// offer has the admin offer model on the test provider and returns its ID.
func (e *turnEnv) offer(t *testing.T, model, name string) int64 {
	t.Helper()
	ctx := context.Background()
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m, err := a.AddChatModel(ctx, store.ChatModel{ProviderID: "prov-1", Model: model, Name: name})
	if err != nil {
		t.Fatal(err)
	}
	return m.ID
}

// models lists the models the fake was asked for, in order.
func models(f *fakellm.Fake) []string {
	var out []string
	for _, r := range f.Requests() {
		out = append(out, r.Model)
	}
	return out
}

func TestATurnAnswersWithThePersonsPick(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	e := setupTurn(t, fakellm.Script{Models: []string{"fake-chat", "fake-big"}, Steps: []fakellm.Step{
		{Expect: fakellm.Expect{Model: "fake-chat"}, Reply: fakellm.Reply{Text: "From the default."}},
		{Expect: fakellm.Expect{Model: "fake-big"}, Reply: fakellm.Reply{Text: "From the big one."}},
		{Expect: fakellm.Expect{Model: "fake-chat"}, Reply: fakellm.Reply{Text: "The default again."}},
	}}, store.AIProvider{})
	big := e.offer(t, "fake-big", "Big model")

	// With no pick, the default answers.
	if run := e.send(t, "Hello"); run.Status != store.JobSucceeded {
		t.Fatalf("first turn = %s %q", run.Status, run.Error)
	}
	if err := e.tn.PickChatModel(ctx, big); err != nil {
		t.Fatal(err)
	}
	if run := e.send(t, "And now?"); run.Status != store.JobSucceeded {
		t.Fatalf("second turn = %s %q", run.Status, run.Error)
	}

	// A model the admin stops offering after the message was sent does not
	// answer it: the default does.
	_, run, err := e.svc.Send(ctx, e.tn, e.conv.ID, "Once more")
	if err != nil {
		t.Fatal(err)
	}
	a, err := e.tn.Admin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.RemoveChatModel(ctx, big); err != nil {
		t.Fatal(err)
	}
	e.drain(t)
	if run, err = e.tn.JobRun(ctx, run.ID); err != nil || run.Status != store.JobSucceeded {
		t.Fatalf("third turn = %+v, %v", run, err)
	}

	if got := models(e.llm); len(got) != 3 || got[0] != "fake-chat" || got[1] != "fake-big" || got[2] != "fake-chat" {
		t.Errorf("models asked = %q, want the default, the pick, then the default", got)
	}
	// Each message keeps the model it was sent to, by its name then.
	var sent []string
	for _, m := range e.messages(t) {
		if m.Role == "user" {
			sent = append(sent, m.Model.Name)
		}
	}
	if len(sent) != 3 || sent[0] != "fake-chat" || sent[1] != "Big model" || sent[2] != "Big model" {
		t.Errorf("messages sent to = %q", sent)
	}
	// The pick went with the model, so the next message goes to the default.
	if pick, err := e.tn.ChatModelPick(ctx); err != nil || pick.Model != "fake-chat" {
		t.Errorf("pick after removal = %+v, %v, want the default", pick, err)
	}
}
