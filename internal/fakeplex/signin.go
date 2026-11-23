package fakeplex

import (
	"html/template"
	"net/http"
)

// The fake of app.plex.tv/auth: the page a person opens to approve a PIN.
// The PIN code arrives in the URL fragment, as with real Plex, so a script
// copies it into the form. Each account in the fixture gets a button.
var authTemplate = template.Must(template.New("auth").Parse(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><title>Fake Plex sign-in</title></head>
<body>
<h1>Fake Plex sign-in</h1>
{{if .Approved}}
<p role="status">Signed in to Plex as {{.Approved}}. You can close this window.</p>
{{else}}
<p>Choose the demo Plex account to sign in with.</p>
<form method="post">
<input type="hidden" name="code" id="code">
<script>
// Runs before the buttons below exist, so none can submit without the code.
document.getElementById('code').value =
	new URLSearchParams(location.hash.replace(/^#\??/, '')).get('code') || '';
</script>
{{range .Accounts}}<button type="submit" name="account" value="{{.UUID}}">{{.Title}}</button>
{{end}}</form>
{{end}}
</body>
</html>
`))

type authPageData struct {
	Accounts []User
	Approved string
}

func (f *Fake) authPage(w http.ResponseWriter, _ *http.Request) {
	f.writeAuthPage(w, http.StatusOK, authPageData{Accounts: append([]User{f.fx.User}, f.fx.Members...)})
}

// approve signs the PIN with the posted code in as the chosen account.
func (f *Fake) approve(w http.ResponseWriter, r *http.Request) {
	code, uuid := r.PostFormValue("code"), r.PostFormValue("account")
	var account *User
	for _, u := range append([]User{f.fx.User}, f.fx.Members...) {
		if u.UUID == uuid {
			account = &u
		}
	}
	f.mu.Lock()
	var found *pin
	for _, p := range f.pins {
		if code != "" && p.code == code {
			found = p
		}
	}
	if found != nil && account != nil {
		found.token = account.AuthToken
	}
	f.mu.Unlock()
	if found == nil || account == nil {
		http.Error(w, "unknown PIN or account", http.StatusNotFound)
		return
	}
	f.writeAuthPage(w, http.StatusOK, authPageData{Approved: account.Title})
}

func (f *Fake) writeAuthPage(w http.ResponseWriter, status int, data authPageData) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_ = authTemplate.Execute(w, data)
}

// AuthPage serves the fake approval page on whatever path it is mounted at:
// GET shows it, POST approves a PIN.
func (f *Fake) AuthPage() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet:
			f.wrap("GET /auth", http.HandlerFunc(f.authPage)).ServeHTTP(w, r)
		case http.MethodPost:
			f.wrap("POST /auth", http.HandlerFunc(f.approve)).ServeHTTP(w, r)
		default:
			w.Header().Set("Allow", "GET, POST")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	})
}
