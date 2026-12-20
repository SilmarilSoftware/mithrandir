package chat

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/SilmarilSoftware/mithrandir/internal/ai"
	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/events"
	"github.com/SilmarilSoftware/mithrandir/internal/media"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// SystemPromptFor is what the chat model is told on every call of a turn in
// a library of the kind, followed by the kind's notes.
func SystemPromptFor(k media.Kind) string {
	p := `You help the user build collections and playlists from their own ` + k.Library + `.
Find items with the tools; never name an item you have not seen in a tool result.
Each item card starts with the item's alias, a number. Use aliases only in tool calls; in your reply, name ` + k.Many + ` by title, adding the year when two share a title, and never show an alias.
When you have a good set, call draft_proposal. It creates nothing: the user reviews the draft and stages it.
If the request is unclear, call ask_user with one short question.
Keep replies short.`
	if k.Notes != "" {
		p += "\n" + k.Notes
	}
	return p
}

// SystemPrompt is the system prompt of a film library's chat.
var SystemPrompt = SystemPromptFor(media.Movie)

// MaxRounds is the most model calls one turn makes before it gives up.
const MaxRounds = 8

// maxDraftItems is the most items one draft takes.
const maxDraftItems = 200

const draftToolName = "draft_proposal"

// ErrTooManyRounds ends a turn whose model kept calling tools.
var ErrTooManyRounds = errors.New("the model kept calling tools without answering; try asking for less in one message")

// TurnTools are the tools that end or shape a turn: ask_user,
// draft_proposal and revise_draft.
func TurnTools() []Tool { return []Tool{AskUser(), DraftProposal(), ReviseDraft()} }

// AskInput is the input of ask_user.
type AskInput struct {
	Question string `json:"question" jsonschema_description:"One short question for the user"`
}

// AskUser ends the turn with a question for the user.
func AskUser() Tool {
	return Define("ask_user", "Ask the user one question and end your turn. Use it when the request is unclear.",
		func(_ context.Context, s *Session, in AskInput) (any, error) {
			q := strings.TrimSpace(in.Question)
			if q == "" {
				return nil, errors.New("give the question to ask")
			}
			s.question = q
			return map[string]bool{"asked": true}, nil
		})
}

// DraftInput is the input of draft_proposal.
type DraftInput struct {
	Title       string `json:"title" jsonschema_description:"A short title for the collection or playlist, without the word collection or playlist: Evangelion, not Evangelion Collection"`
	Type        string `json:"type" jsonschema_description:"One of series, universe, actor, director, genre, decade, year, studio, label, plex_collection"`
	Items       []int  `json:"items" jsonschema_description:"Aliases of the items, from earlier results"`
	Explanation string `json:"explanation" jsonschema_description:"One or two sentences on why the items belong together"`
	Target      string `json:"target,omitempty" jsonschema_description:"collection or playlist; only server owners can draft a collection. Default: collection for owners, else playlist"`
}

// Draft is a validated proposal draft, as it is saved: its items are item
// IDs of the conversation's library.
type Draft struct {
	Title       string           `json:"title"`
	Type        proposals.Type   `json:"type"`
	Items       []string         `json:"items"`
	Explanation string           `json:"explanation"`
	Target      proposals.Target `json:"target"`
	// OutputID is the managed collection a draft_addition draft adds its
	// items to, and Collection that collection's title when it was drafted.
	// Both are empty for a draft of a new collection or playlist.
	OutputID   string `json:"outputId,omitempty"`
	Collection string `json:"collection,omitempty"`
	// Replaces is the ID of the draft of the same conversation this one is
	// a revision of (revise_draft). That draft can no longer be staged.
	Replaces string `json:"replaces,omitempty"`
}

// DraftProposal checks a draft and keeps it for the turn to save. It stages
// nothing.
func DraftProposal() Tool {
	return Define(draftToolName, "Draft a collection or playlist for the user to review. Nothing is created until the user stages and approves it.",
		func(ctx context.Context, s *Session, in DraftInput) (any, error) {
			d, err := s.Draft(ctx, in)
			if err == nil {
				err = s.checkNew(d)
			}
			if err != nil {
				return nil, err
			}
			s.drafts = append(s.drafts, d)
			return map[string]any{"drafted": true, "title": d.Title, "items": len(d.Items)}, nil
		})
}

// Draft checks a draft_proposal input and maps its aliases to item IDs of
// the session's library. Its title is cleaned (see proposals.CleanTitle),
// keeping a word the items' studios or labels have. Its errors are written
// for the model.
func (s *Session) Draft(ctx context.Context, in DraftInput) (Draft, error) {
	d := Draft{Title: strings.TrimSpace(in.Title), Type: proposals.Type(in.Type), Explanation: strings.TrimSpace(in.Explanation),
		Target: proposals.Target(in.Target)}
	switch {
	case d.Title == "" || utf8.RuneCountInString(d.Title) > 200:
		return Draft{}, errors.New("give a title of 1 to 200 characters")
	case !slices.Contains(proposals.Types, d.Type):
		return Draft{}, fmt.Errorf("unknown type %q", in.Type)
	case len(in.Items) < candidates.MinItems || len(in.Items) > maxDraftItems:
		return Draft{}, fmt.Errorf("give %d to %d item aliases, not %d", candidates.MinItems, maxDraftItems, len(in.Items))
	}
	switch {
	case d.Target == "" && s.Owner:
		d.Target = proposals.TargetCollection
	case d.Target == "":
		d.Target = proposals.TargetPlaylist
	case d.Target == proposals.TargetCollection && !s.Owner:
		return Draft{}, errors.New("only the server owner can have collections; draft a playlist")
	case d.Target != proposals.TargetCollection && d.Target != proposals.TargetPlaylist:
		return Draft{}, fmt.Errorf("unknown target %q; use collection or playlist", in.Target)
	}
	var names []string
	for _, alias := range in.Items {
		id, ok := s.Aliases.ID(alias)
		if !ok {
			return Draft{}, fmt.Errorf("no item has the alias %d", alias)
		}
		if slices.Contains(d.Items, id) {
			continue
		}
		it, err := s.Catalog.Item(ctx, s.LibraryID, id)
		if errors.Is(err, store.ErrNotFound) {
			return Draft{}, fmt.Errorf("item %d is not in this library", alias)
		} else if err != nil {
			return Draft{}, err
		}
		d.Items = append(d.Items, id)
		names = append(append(names, it.Studio), it.Labels...)
	}
	d.Title = proposals.CleanTitle(d.Title, names...)
	return d, nil
}

// Turn is one run of the agent loop, from the user's last message until the
// model answers, asks a question or fails.
type Turn struct {
	// System is the system prompt of every call, or empty for SystemPrompt.
	System  string
	Model   ai.Model
	Tools   *Registry
	Session *Session
	Budget  Budget
	// Save stores a message the turn added, with the usage of the model
	// call that produced it, and returns its ID.
	Save func(ctx context.Context, m ai.Message, u ai.Usage) (string, error)
	// SaveDraft stores a draft made by the message with the given ID and
	// returns the draft's ID.
	SaveDraft func(ctx context.Context, messageID string, d Draft) (string, error)
	// Emit, if set, receives each step of the turn as it happens: reply
	// text, tool calls starting and finishing, and saved drafts. The caller
	// fills in the conversation and message IDs.
	Emit func(ev events.Chat)
	// Debug is what Run sent to the model, filled as it goes.
	Debug TurnDebug
}

func (t *Turn) system() string { return cmp.Or(t.System, SystemPrompt) }

func (t *Turn) emit(ev events.Chat) {
	if t.Emit != nil {
		t.Emit(ev)
	}
}

// reply streams text the turn adds itself, such as a question, as one chunk.
func (t *Turn) reply(text string) {
	if text != "" {
		t.emit(events.Chat{Kind: events.ChatToken, Text: text})
	}
}

// saveDraft saves a draft and announces it.
func (t *Turn) saveDraft(ctx context.Context, messageID string, d Draft) error {
	id, err := t.SaveDraft(ctx, messageID, d)
	if err == nil {
		t.Session.saved(id, d)
		t.emit(events.Chat{Kind: events.ChatDraft, DraftID: id})
	}
	return err
}

// failedDraft is a draft_proposal call that did not validate.
type failedDraft struct {
	args json.RawMessage
	err  string
}

// Run answers the last user message of history, the stored conversation.
// The model gets tools only, never a schema as well; tool calls come back to
// the loop, which checks them against the budget, runs them and saves each
// call, result and reply as it goes. A draft that fails validation twice
// gets one structured call without tools. Errors are written for the user.
func (t *Turn) Run(ctx context.Context, history []ai.Message) error {
	msgs := t.Budget.FitHistory(history)
	if len(msgs) == 0 {
		return errors.New("the conversation has no message to answer")
	}
	request := msgs[len(msgs)-1].Text
	tools := t.Tools.AITools(t.Session)
	t.Debug = TurnDebug{System: t.system(), Messages: slices.Clone(msgs), Window: t.Budget.Window, History: t.Budget.History}
	for _, tool := range tools {
		t.Debug.Tools = append(t.Debug.Tools, tool.Name)
	}
	var failed []failedDraft
	for range MaxRounds {
		if err := t.Budget.CheckPrompt(msgs); err != nil {
			return err
		}
		resp, err := t.Model.Chat(ctx, ai.Request{System: t.system(), Messages: msgs, Tools: tools, ReturnToolCalls: true,
			OnText: func(chunk string) error { t.reply(chunk); return nil }})
		if err != nil {
			return &ModelError{What: "the model did not answer", Err: err}
		}
		reply := ai.Message{Role: ai.RoleAssistant, Text: resp.Text}
		if n := len(resp.Messages); n > 0 {
			reply = resp.Messages[n-1]
		}
		t.Debug.round(nil, reply, resp.Usage)
		id, err := t.Save(ctx, reply, resp.Usage)
		if err != nil {
			return err
		}
		msgs = append(msgs, reply)
		if len(reply.ToolCalls) == 0 {
			return nil
		}
		results := ai.Message{Role: ai.RoleTool}
		for _, c := range reply.ToolCalls {
			// A call the budget refuses still gets an answer, so the model
			// can go on and the saved history stays valid.
			if out := t.Budget.ToolCallError(c); out != nil {
				results.ToolResults = append(results.ToolResults, ai.ToolResult{ID: c.ID, Name: c.Name, Output: out})
				continue
			}
			t.emit(events.Chat{Kind: events.ChatToolStarted, Tool: c.Name, Summary: inputSummary(c.Input)})
			out, draftErr := t.call(ctx, c)
			t.emit(events.Chat{Kind: events.ChatToolFinished, Tool: c.Name, Summary: resultSummary(out)})
			results.ToolResults = append(results.ToolResults, ai.ToolResult{ID: c.ID, Name: c.Name, Output: t.Budget.FitToolResult(out)})
			switch {
			case draftErr != "":
				failed = append(failed, failedDraft{args: c.Input, err: draftErr})
			case c.Name == draftToolName:
				failed = nil // the retry worked; a later draft gets its own
			}
		}
		results.ToolResults = t.Budget.FitToolResults(msgs, results.ToolResults)
		t.Debug.results(results.ToolResults)
		if _, err := t.Save(ctx, results, ai.Usage{}); err != nil {
			return err
		}
		msgs = append(msgs, results)
		for _, d := range t.Session.drafts {
			if err := t.saveDraft(ctx, id, d); err != nil {
				return err
			}
		}
		t.Session.drafts = nil
		if q := t.Session.question; q != "" {
			t.Session.question = ""
			t.reply(q)
			_, err := t.Save(ctx, ai.Message{Role: ai.RoleAssistant, Text: q}, ai.Usage{})
			return err
		}
		if len(failed) >= 2 {
			return t.structuredDraft(ctx, request, failed[len(failed)-1])
		}
	}
	return ErrTooManyRounds
}

// call runs one tool call. For a draft_proposal call that did not validate,
// it also returns the error the model was given.
func (t *Turn) call(ctx context.Context, c ai.ToolCall) (out json.RawMessage, draftErr string) {
	tool, ok := t.Tools.Lookup(c.Name)
	if !ok {
		out = errorJSON(fmt.Sprintf("there is no tool named %q", c.Name))
		return out, ""
	}
	before := len(t.Session.drafts)
	out = tool.Call(ctx, t.Session, c.Input)
	if c.Name != draftToolName || len(t.Session.drafts) > before {
		return out, ""
	}
	var e errorResult
	if json.Unmarshal(out, &e) != nil || e.Error == "" {
		e.Error = "the draft was not accepted"
	}
	return out, e.Error
}

// structuredDraft is the last try at a draft: one call without tools whose
// reply must match DraftInput's schema. A valid draft is saved with a reply
// that names it.
func (t *Turn) structuredDraft(ctx context.Context, request string, f failedDraft) error {
	prompt := fmt.Sprintf("The user asked: %s\n\nYour draft_proposal arguments were rejected: %s\nArguments: %s\n\nAnswer with corrected arguments.",
		request, f.err, f.args)
	sent := []ai.Message{{Role: ai.RoleUser, Text: prompt}}
	in, resp, err := ai.Structured[DraftInput](ctx, t.Model, ai.Request{System: t.system(), Messages: sent})
	if err != nil {
		return &ModelError{What: "the model could not draft a valid proposal", Err: err}
	}
	t.Debug.round(sent, ai.Message{Role: ai.RoleAssistant, Text: resp.Text}, resp.Usage)
	d, err := t.Session.Draft(ctx, in)
	if err == nil {
		err = t.Session.checkNew(d)
	}
	if err != nil {
		return fmt.Errorf("the model could not draft a valid proposal: %w", err)
	}
	text := strings.TrimSpace(fmt.Sprintf("I drafted %s with %d items. %s", d.Title, len(d.Items), d.Explanation))
	t.reply(text)
	id, err := t.Save(ctx, ai.Message{Role: ai.RoleAssistant, Text: text}, resp.Usage)
	if err != nil {
		return err
	}
	return t.saveDraft(ctx, id, d)
}
