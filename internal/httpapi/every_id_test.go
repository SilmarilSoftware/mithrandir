package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/fakellm"
	"github.com/SilmarilSoftware/mithrandir/internal/outputs"
	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

// walkSkips are operations the walks over every operation leave out: the
// event stream never ends, and signing out would end the walk's session.
var walkSkips = map[string]bool{
	"GET /api/v1/events":       true,
	"POST /api/v1/auth/logout": true,
}

// everyID is an admin with a row behind each kind of path ID.
type everyID struct {
	admin  reviewer
	byPath map[string]string
}

func (ids everyID) url(op operation) string {
	segs := strings.Split(op.path, "/")
	for i, s := range segs {
		if !strings.HasPrefix(s, "{") {
			continue
		}
		name := strings.Trim(s, "{}")
		switch {
		case op.fixed[name] != "":
			segs[i] = op.fixed[name]
		case ids.byPath[name] != "":
			segs[i] = ids.byPath[name]
		case i > 0 && ids.byPath[segs[i-1]] != "":
			segs[i] = ids.byPath[segs[i-1]]
		default:
			segs[i] = missingID
		}
	}
	return strings.Join(segs, "/")
}

// rowsForEveryID signs in an admin who owns a library with a staged
// playlist, an applied collection, a conversation, a model provider, an
// invitation and a member, and maps each path ID to one of them, by the
// parameter's name or the path segment before it.
func (e *authEnv) rowsForEveryID(t *testing.T) everyID {
	t.Helper()
	ctx := context.Background()
	r := e.newReviewerAs(t, "plex-admin", fakeAccountToken, store.RoleAdmin)
	o := e.applyCollection(t, r)
	lib, err := r.tn.Library(ctx, r.libraryID)
	if err != nil {
		t.Fatal(err)
	}
	apply, err := r.tn.LatestJobRun(ctx, outputs.ApplyJobType, []byte(r.collection))
	if err != nil {
		t.Fatal(err)
	}
	url, _ := startFakeLLM(t, fakellm.Script{Models: []string{"fake-chat"}, Fallback: &noneReply})
	provider := e.createProvider(t, r.s, `{"type":"openai_compatible","name":"Fake","baseUrl":"`+url+`/v1"}`)
	_, conv := e.review(t, r.s, "POST", "/api/v1/libraries/"+r.libraryID+"/conversations", map[string]any{})
	_, inv := e.review(t, r.s, "POST", "/api/v1/admin/invitations", nil)
	member := e.signIn(t, "plex-member", store.RoleMember)
	return everyID{admin: r, byPath: map[string]string{
		"libraries":       r.libraryID,
		"itemId":          r.items[0],
		"items":           r.items[0],
		"outputId":        o.ID,
		"outputs":         o.ID,
		"proposals":       r.playlist,
		"proposal-runs":   r.runID,
		"connections":     lib.ConnectionID,
		"conversations":   str(conv["id"]),
		"jobs":            apply.ID,
		"model-providers": provider,
		"invitations":     str(inv["id"]),
		"users":           member.Session.UserID,
	}}
}

func str(v any) string { s, _ := v.(string); return s }
