package httpapi

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/SilmarilSoftware/mithrandir/internal/store"
)

func TestPeoplePickTheChatModelTheirMessagesGoTo(t *testing.T) {
	t.Parallel()
	e := newAuthEnv(t, testOrigin)
	admin := e.signIn(t, "plex-admin", store.RoleAdmin)
	provider := e.createProvider(t, admin, `{"type":"openai_compatible","name":"Home server","baseUrl":"http://127.0.0.1:9/v1",
		"capabilities":{"tools":true,"jsonSchema":false,"streaming":false,"contextTokens":8192}}`)
	if code, out := e.send(t, admin, "PUT", "/api/v1/admin/model-roles/chat", `{"providerId":"`+provider+`","model":"fake-chat"}`); code != http.StatusNoContent {
		t.Fatalf("pick chat role = %d %v", code, out)
	}
	code, big := e.send(t, admin, "POST", chatModelsPath, `{"providerId":"`+provider+`","model":"fake-big","name":"Big","note":"Slower, sharper"}`)
	if code != http.StatusCreated {
		t.Fatalf("offer = %d %v", code, big)
	}
	bigID := fmt.Sprint(big["id"])

	member := e.newReviewer(t, "plex-member", fakeAccountToken)
	choices := func() []map[string]any {
		t.Helper()
		status, out := e.review(t, member.s, "GET", "/api/v1/chat/models", nil)
		if status != http.StatusOK {
			t.Fatalf("list = %d %v", status, out)
		}
		var list []map[string]any
		for _, m := range out["models"].([]any) {
			list = append(list, m.(map[string]any))
		}
		return list
	}
	list := choices()
	if len(list) != 2 {
		t.Fatalf("choices = %v", list)
	}
	if m := list[0]; m["name"] != "Big" || m["note"] != "Slower, sharper" || m["provider"] != "Home server" || m["local"] != true || m["default"] != false || m["picked"] != false {
		t.Errorf("first choice = %v", m)
	}
	if m := list[1]; m["name"] != "fake-chat" || m["default"] != true || m["picked"] != false {
		t.Errorf("second choice = %v", m)
	}
	for _, m := range list {
		for _, key := range []string{"model", "providerId", "baseUrl"} {
			if _, ok := m[key]; ok {
				t.Errorf("a choice shows people its %s: %v", key, m)
			}
		}
	}

	for _, bad := range []string{"999", "abc"} {
		if status, out := e.review(t, member.s, "PUT", "/api/v1/chat/model", map[string]any{"id": bad}); status != http.StatusNotFound {
			t.Errorf("pick %q = %d %v, want 404", bad, status, out)
		}
	}
	if status, out := e.review(t, member.s, "PUT", "/api/v1/chat/model", map[string]any{"id": bigID}); status != http.StatusNoContent {
		t.Fatalf("pick = %d %v", status, out)
	}
	if list := choices(); list[0]["picked"] != true || list[1]["picked"] != false {
		t.Errorf("choices after picking = %v", list)
	}

	// The message goes to the pick, and says so by its name.
	_, conv := e.review(t, member.s, "POST", "/api/v1/libraries/"+member.libraryID+"/conversations", map[string]any{})
	status, sent := e.review(t, member.s, "POST", "/api/v1/conversations/"+conv["id"].(string)+"/messages", map[string]any{"text": "Westerns?"})
	if status != http.StatusAccepted || sent["message"].(map[string]any)["chatModel"] != "Big" {
		t.Fatalf("send = %d %v", status, sent)
	}
	_, got := e.review(t, member.s, "GET", "/api/v1/conversations/"+conv["id"].(string), nil)
	if msgs := got["messages"].([]any); len(msgs) != 1 || msgs[0].(map[string]any)["chatModel"] != "Big" {
		t.Errorf("conversation messages = %v", msgs)
	}
}
