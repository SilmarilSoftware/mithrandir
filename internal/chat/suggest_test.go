package chat

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/candidates"
	"github.com/SilmarilSoftware/mithrandir/internal/categorize"
	"github.com/SilmarilSoftware/mithrandir/internal/proposals"
)

// engineGroups is what auto-categorization's candidate engine finds in the
// library.
func engineGroups(t *testing.T, tl tenantLibrary) []candidates.Group {
	t.Helper()
	lib, err := categorize.LibraryInput(context.Background(), tl.tn, tl.lib.ID)
	if err != nil {
		t.Fatal(err)
	}
	return candidates.Discover(lib)
}

func TestSuggestCandidates(t *testing.T) {
	a, _, _ := fixture(t)
	want := engineGroups(t, a)
	if len(want) < 2 {
		t.Fatalf("the fixture gives %d groups; the test needs at least 2", len(want))
	}

	s := NewSession(a.tn, a.lib.ID, 200_000, nil)
	got, errMsg := call[SuggestResult](t, SuggestCandidates(), s, `{"limit":50}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if got.Total != len(want) || len(got.Groups) != min(len(want), maxSuggestLimit) {
		t.Fatalf("total %d, %d groups; want %d found and %d shown", got.Total, len(got.Groups), len(want), min(len(want), maxSuggestLimit))
	}
	for i, g := range got.Groups {
		w := want[i]
		if g.Type != string(w.Type) || g.Evidence != w.Evidence {
			t.Errorf("group %d = %s %q, want %s %q", i, g.Type, g.Evidence, w.Type, w.Evidence)
		}
		var wantTitles []string
		for _, id := range w.Items {
			d, err := a.tn.Item(context.Background(), a.lib.ID, id)
			if err != nil {
				t.Fatal(err)
			}
			wantTitles = append(wantTitles, d.Title)
		}
		if titles := cardTitles(t, s, a, g.Items); !slices.Equal(titles, wantTitles) {
			t.Errorf("group %d items = %v, want %v", i, titles, wantTitles)
		}
	}

	// Narrowed by type.
	typ := want[len(want)-1].Type
	got, errMsg = call[SuggestResult](t, SuggestCandidates(), s, `{"type":"`+strings.ToUpper(string(typ))+`"}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	n := 0
	for _, w := range want {
		if w.Type == typ {
			n++
		}
	}
	if got.Total != n || len(got.Groups) == 0 {
		t.Errorf("type %s: total %d with %d shown, want %d", typ, got.Total, len(got.Groups), n)
	}
	for _, g := range got.Groups {
		if g.Type != string(typ) {
			t.Errorf("type %s returned a %s group", typ, g.Type)
		}
	}
	if got, errMsg := call[SuggestResult](t, SuggestCandidates(), s, `{"type":"`+string(proposals.TypeDecade)+`"}`); errMsg != "" || got.Total != 0 || len(got.Groups) != 0 {
		t.Errorf("a type with no groups = %+v, %q; want none", got, errMsg)
	}

	for _, tt := range []struct{ name, input, wantErr string }{
		{"unknown type", `{"type":"mood"}`, "unknown type"},
		{"negative limit", `{"limit":-1}`, "negative"},
	} {
		if _, errMsg := call[SuggestResult](t, SuggestCandidates(), s, tt.input); !strings.Contains(errMsg, tt.wantErr) {
			t.Errorf("%s: error = %q, want %q", tt.name, errMsg, tt.wantErr)
		}
	}
}

func TestSuggestCandidatesFitsTheItemBudget(t *testing.T) {
	a, b, _ := fixture(t)
	want := engineGroups(t, a)

	s := NewSession(a.tn, a.lib.ID, 200_000, nil)
	full, _ := call[SuggestResult](t, SuggestCandidates(), s, `{}`)
	first := candidates.EstimateTokens(full.Groups[0].Type + full.Groups[0].Evidence + full.Groups[0].Items)

	s = NewSession(a.tn, a.lib.ID, 200_000, nil)
	s.ItemTokens = first + first/2 // the first group, not the second
	got, errMsg := call[SuggestResult](t, SuggestCandidates(), s, `{}`)
	if errMsg != "" {
		t.Fatal(errMsg)
	}
	if got.Total != len(want) || len(got.Groups) != 1 {
		t.Fatalf("total %d with %d shown, want %d found and 1 shown", got.Total, len(got.Groups), len(want))
	}
	if n := len(s.Aliases.IDs()); n != len(want[0].Items) {
		t.Errorf("aliases handed out = %d, want only the %d items shown", n, len(want[0].Items))
	}

	s.ItemTokens = 1
	if _, errMsg := call[SuggestResult](t, SuggestCandidates(), s, `{}`); !strings.Contains(errMsg, "budget") {
		t.Errorf("error = %q, want the budget is too small", errMsg)
	}

	// Another user's library gives nothing.
	s = NewSession(b.tn, a.lib.ID, 200_000, nil)
	if got, errMsg := call[SuggestResult](t, SuggestCandidates(), s, `{}`); errMsg != "" || got.Total != 0 {
		t.Errorf("B suggesting on A's library = %+v, %q; want nothing", got, errMsg)
	}
}
