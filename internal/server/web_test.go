package server

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"

	"github.com/auth0/go-jwt-middleware/v2/validator"
)

type graphRoundTrip func(*http.Request) (*http.Response, error)

func (f graphRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func graphFixture(t *testing.T) (Config, *graphWeb, *rsa.PrivateKey) {
	t.Helper()
	c, key := testAuth(t)
	store := webStore{}
	c.WebClientID = "web-client"
	c.WebClientSecret = "server-secret"
	v, err := validator.New(func(context.Context) (interface{}, error) { return &key.PublicKey, nil }, validator.RS256, c.Issuer, []string{c.Resource}, validator.WithCustomClaims(func() validator.CustomClaims { return &claims{} }))
	if err != nil {
		t.Fatal(err)
	}
	return c, newGraphWeb(c, store, FromValidator(c, v)), key
}
func graphRequest(h http.Handler, method, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://memory.test"+path, nil)
	for _, cookie := range cookies {
		r.AddCookie(cookie)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}
func graphStart(t *testing.T, b *graphWeb) (url.Values, *http.Cookie) {
	t.Helper()
	out := graphRequest(b, "GET", "/graph/auth/login")
	location, err := url.Parse(out.Header().Get("Location"))
	if err != nil || out.Code != 302 || location.Host != "issuer.test" {
		t.Fatalf("login %d %s", out.Code, out.Body)
	}
	if len(out.Result().Cookies()) != 1 {
		t.Fatal("missing binding cookie")
	}
	return location.Query(), out.Result().Cookies()[0]
}
func graphTokenResponse(token string, expires int) *http.Response {
	body, _ := json.Marshal(map[string]any{"access_token": token, "token_type": "Bearer", "expires_in": expires})
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header)}
}
func TestGraphBrowserOAuthPKCEAndSession(t *testing.T) {
	c, b, key := graphFixture(t)
	q, binding := graphStart(t, b)
	if q.Get("scope") != "memory:read" || q.Get("audience") != c.Resource || q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != c.Origin+"/graph/auth/callback" {
		t.Fatalf("authorize parameters %v", q)
	}
	if !binding.Secure || !binding.HttpOnly || binding.Path != "/" || binding.SameSite != http.SameSiteLaxMode {
		t.Fatal("binding cookie flags")
	}
	exchanges := 0
	token := signed(t, key, c, "memory:read", nil)
	b.client.Transport = graphRoundTrip(func(r *http.Request) (*http.Response, error) {
		exchanges++
		if r.Method != "POST" || r.URL.String() != c.Issuer+"oauth/token" || r.ParseForm() != nil {
			t.Fatal("invalid exchange")
		}
		challenge := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
		if base64.RawURLEncoding.EncodeToString(challenge[:]) != q.Get("code_challenge") || r.Form.Get("client_secret") != c.WebClientSecret || r.Form.Get("code") != "test-code" || r.Form.Get("grant_type") != "authorization_code" {
			t.Fatal("PKCE/confidential exchange")
		}
		return graphTokenResponse(token, 60), nil
	})
	callback := "/graph/auth/callback?state=" + q.Get("state") + "&code=test-code"
	wrong := graphRequest(b, "GET", callback, &http.Cookie{Name: graphLoginCookie, Value: strings.Repeat("x", 43)})
	if wrong.Code != 400 || exchanges != 0 {
		t.Fatal("unbound state accepted")
	}
	out := graphRequest(b, "GET", callback, binding)
	if out.Code != 303 || out.Header().Get("Location") != "/graph/" || strings.Contains(out.Body.String(), token) {
		t.Fatalf("callback %d %s", out.Code, out.Body)
	}
	var session *http.Cookie
	for _, cookie := range out.Result().Cookies() {
		if cookie.Name == graphSessionCookie {
			session = cookie
		}
	}
	if session == nil || !session.HttpOnly || !session.Secure || session.SameSite != http.SameSiteLaxMode || session.Path != "/" || session.MaxAge > 60 || session.MaxAge < 1 {
		t.Fatalf("invalid session %+v", session)
	}
	if graphRequest(b, "GET", "/graph/api/session", session).Code != 200 {
		t.Fatal("session not authenticated")
	}
	if graphRequest(b, "GET", callback, binding).Code != 400 || exchanges != 1 {
		t.Fatal("state replay reached token endpoint")
	}
	r := httptest.NewRequest("POST", c.Origin+"/graph/auth/logout", nil)
	r.AddCookie(session)
	out = httptest.NewRecorder()
	b.ServeHTTP(out, r)
	if out.Code != 403 {
		t.Fatal("logout without same origin accepted")
	}
	r.Header.Set("Origin", c.Origin)
	out = httptest.NewRecorder()
	b.ServeHTTP(out, r)
	if out.Code != 303 || graphRequest(b, "GET", "/graph/api/session", session).Code != 401 {
		t.Fatal("logout failed to revoke session")
	}
}

func TestGraphSchemaAdministrationRequiresExplicitOAuthRequest(t *testing.T) {
	for _, manage := range []bool{false, true} {
		c, b, key := graphFixture(t)
		b.c.WebWriteEnabled = true
		path := "/graph/auth/login"
		if manage {
			path += "?manage_schema=1"
		}
		out := graphRequest(b, "GET", path)
		authorize, err := url.Parse(out.Header().Get("Location"))
		if err != nil || out.Code != 302 {
			t.Fatal("login", out.Code, err)
		}
		wantScope := "memory:read memory:write memory:delete"
		if manage {
			wantScope += " memory:admin"
		}
		if authorize.Query().Get("scope") != wantScope {
			t.Fatal("unexpected requested scope", authorize.Query().Get("scope"))
		}
		q := authorize.Query()
		binding := out.Result().Cookies()[0]
		// Simulate an authorization server returning admin even when it was not
		// requested; that grant alone must never enable schema administration.
		token := signed(t, key, c, "memory:read memory:write memory:admin", nil)
		b.client.Transport = graphRoundTrip(func(*http.Request) (*http.Response, error) { return graphTokenResponse(token, 60), nil })
		callback := graphRequest(b, "GET", "/graph/auth/callback?state="+url.QueryEscape(q.Get("state"))+"&code=fixture", binding)
		if callback.Code != 303 {
			t.Fatal("callback", callback.Code, callback.Body)
		}
		var session *http.Cookie
		for _, cookie := range callback.Result().Cookies() {
			if cookie.Name == graphSessionCookie {
				session = cookie
			}
		}
		if session == nil {
			t.Fatal("missing graph session")
		}
		var state map[string]bool
		read := graphRequest(b, "GET", "/graph/api/session", session)
		if err = json.Unmarshal(read.Body.Bytes(), &state); err != nil || state["can_manage_schema"] != manage || !state["can_write"] {
			t.Fatal("scope request/session mismatch", manage, read.Body, err)
		}
	}
}
func TestGraphCallbackRejectsInvalidDelegation(t *testing.T) {
	c, b, key := graphFixture(t)
	for _, tc := range []struct {
		name, scope string
		override    map[string]any
	}{
		{"wrong-owner", "memory:read", map[string]any{"sub": "other"}},
		{"wrong-audience", "memory:read", map[string]any{"aud": "other"}},
		{"wrong-issuer", "memory:read", map[string]any{"iss": "https://other.test/"}},
		{"expired", "memory:read", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}},
		{"permissions-not-scope", "memory:write", map[string]any{"permissions": []string{"memory:read"}}},
		{"missing-expiry", "memory:read", map[string]any{"exp": nil}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, cookie := graphStart(t, b)
			b.client.Transport = graphRoundTrip(func(*http.Request) (*http.Response, error) {
				return graphTokenResponse(signed(t, key, c, tc.scope, tc.override), 600), nil
			})
			out := graphRequest(b, "GET", "/graph/auth/callback?state="+q.Get("state")+"&code=test", cookie)
			if out.Code != 403 || len(b.sessions) != 0 {
				t.Fatalf("invalid token accepted: %d %s", out.Code, out.Body)
			}
		})
	}
	q, cookie := graphStart(t, b)
	login := b.pending[q.Get("state")]
	login.expires = time.Now().Add(-time.Second)
	b.pending[q.Get("state")] = login
	if graphRequest(b, "GET", "/graph/auth/callback?state="+q.Get("state")+"&code=test", cookie).Code != 400 {
		t.Fatal("expired state accepted")
	}
	if graphRequest(b, "GET", "/graph/auth/callback?state=a&state=b&code=test", cookie).Code != 400 {
		t.Fatal("ambiguous callback accepted")
	}
}
func TestGraphRoutesArePrivateBoundedAndReadOnly(t *testing.T) {
	c, b, _ := graphFixture(t)
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "graph.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(context.Background())
	ctx := context.Background()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	first, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: "Alpha", Kind: "person"}, memory.Source{OriginalText: "Alpha"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: "Bravo", Kind: "person"}, memory.Source{OriginalText: "Bravo"})
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := createEntity(ctx, store, "other", memory.DomainNewEntity{Name: "Secret", Kind: "person"}, memory.Source{OriginalText: "Secret"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = defineType(ctx, store, c.Subject, memory.GraphType{Category: "attribute", Name: "NOTE", Description: "Note", SubjectKinds: []string{"person"}, ValueType: "string"}, memory.Source{OriginalText: "Note"})
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Premier souvenir", "Second souvenir"} {
		_, err = store.Remember(ctx, c.Subject, "fact", memory.Write{RequestKey: memory.UUID(), Text: text, Entities: []memory.Entity{{ID: first.ID, Name: first.Name, Kind: first.Kind, Role: "subject"}}, Source: memory.Source{OriginalText: text}})
		if err != nil {
			t.Fatal(err)
		}
		_, err = store.RememberAssertion(ctx, c.Subject, memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "attribute", Type: "NOTE", SubjectID: first.ID, Value: text, Source: memory.Source{OriginalText: text}})
		if err != nil {
			t.Fatal(err)
		}
	}
	session := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("s", 43)}
	b.sessions[session.Value] = graphSession{expires: time.Now().Add(time.Minute)}
	for _, path := range []string{"/graph/api/session", "/graph/api/schema", "/graph/api/entities", "/graph/api/entities/" + first.ID, "/graph/api/entities/" + first.ID + "/neighbors", "/graph/api/entities/" + first.ID + "/family"} {
		if out := graphRequest(b, "GET", path); out.Code != 401 || out.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("private route %s %d", path, out.Code)
		}
		if out := graphRequest(b, "GET", path, session); out.Code != 200 {
			t.Fatalf("read route %s %d %s", path, out.Code, out.Body)
		}
		if out := graphRequest(b, "POST", path, session); out.Code != 405 {
			t.Fatalf("write route %s accepted", path)
		}
	}
	for _, query := range []string{"?after=bad", "?limit=1", "?after=" + first.ID + "&after=" + foreign.ID} {
		if out := graphRequest(b, "GET", "/graph/api/entities/"+first.ID+"/family"+query, session); out.Code != 400 {
			t.Fatalf("invalid family query accepted: %s %d", query, out.Code)
		}
	}
	if out := graphRequest(b, "GET", "/graph/api/entities/"+foreign.ID+"/family", session); out.Code != 404 {
		t.Fatal("foreign family exposed")
	}
	if out := graphRequest(b, "GET", "/graph/api/entities/"+foreign.ID+"/neighbors", session); out.Code != 404 {
		t.Fatal("foreign neighborhood exposed")
	}
	if out := graphRequest(b, "GET", "/graph/api/entities/"+first.ID+"/neighbors?limit=1", session); out.Code != 400 {
		t.Fatal("unknown neighborhood parameter accepted")
	}
	out := graphRequest(b, "GET", "/graph/api/entities?limit=1", session)
	var page memory.EntityPage
	if json.Unmarshal(out.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].ID != first.ID || page.NextCursor == "" {
		t.Fatalf("pagination %s", out.Body)
	}
	out = graphRequest(b, "GET", "/graph/api/entities?limit=1&cursor="+url.QueryEscape(page.NextCursor), session)
	if json.Unmarshal(out.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.Items[0].Name != "Bravo" {
		t.Fatalf("continuation %s", out.Body)
	}
	profilePath := "/graph/api/entities/" + first.ID + "?limit=1&graph_limit=1"
	profileResponse := graphRequest(b, "GET", profilePath, session)
	var profile memory.EntityDetail
	if json.Unmarshal(profileResponse.Body.Bytes(), &profile) != nil || len(profile.Memories.Items) != 1 || profile.Assertions == nil || len(profile.Assertions.Items) != 1 || profile.Memories.NextCursor == "" || profile.Assertions.NextCursor == "" {
		t.Fatalf("profile pagination %s", profileResponse.Body)
	}
	firstMemory, firstAssertion := profile.Memories.Items[0].ID, profile.Assertions.Items[0].ID
	profileResponse = graphRequest(b, "GET", profilePath+"&cursor="+url.QueryEscape(profile.Memories.NextCursor)+"&graph_cursor="+url.QueryEscape(profile.Assertions.NextCursor), session)
	if json.Unmarshal(profileResponse.Body.Bytes(), &profile) != nil || len(profile.Memories.Items) != 1 || profile.Assertions == nil || len(profile.Assertions.Items) != 1 || profile.Memories.Items[0].ID == firstMemory || profile.Assertions.Items[0].ID == firstAssertion {
		t.Fatalf("independent profile continuations %s", profileResponse.Body)
	}
	_, err = defineType(ctx, store, c.Subject, memory.GraphType{Category: "attribute", Name: "PRECISE_NUMBER", Description: "Precise number", SubjectKinds: []string{"person"}, ValueType: "number"}, memory.Source{OriginalText: "Precise number"})
	if err != nil {
		t.Fatal(err)
	}
	exactValues := map[string]bool{"9007199254740993": false, "123.12345678901234567890123456789": false}
	for number := range exactValues {
		_, err = store.RememberAssertion(ctx, c.Subject, memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "attribute", Type: "PRECISE_NUMBER", SubjectID: first.ID, Value: json.Number(number), Source: memory.Source{OriginalText: number}})
		if err != nil {
			t.Fatal(err)
		}
	}
	profileResponse = graphRequest(b, "GET", "/graph/api/entities/"+first.ID+"?graph_limit=50", session)
	var exactProfile struct {
		Assertions struct {
			Items []struct {
				Type         string `json:"type"`
				ValueDisplay string `json:"value_display"`
			} `json:"items"`
		} `json:"assertions"`
	}
	if json.Unmarshal(profileResponse.Body.Bytes(), &exactProfile) != nil {
		t.Fatal("invalid precise profile")
	}
	for _, a := range exactProfile.Assertions.Items {
		if a.Type == "PRECISE_NUMBER" {
			if _, ok := exactValues[a.ValueDisplay]; !ok {
				t.Fatalf("number spelling lost: %q", a.ValueDisplay)
			}
			exactValues[a.ValueDisplay] = true
		}
	}
	for number, found := range exactValues {
		if !found {
			t.Fatalf("numeric display missing: %s", number)
		}
	}
	if graphRequest(b, "GET", "/graph/api/entities/"+foreign.ID, session).Code != 404 {
		t.Fatal("foreign identity leaked")
	}
	for _, query := range []string{"limit=51", "limit=0", "limit=-1", "limit=no", "limit=1&limit=2", "owner=other", "include_retracted=true", "cursor=%ZZ"} {
		if out := graphRequest(b, "GET", "/graph/api/entities?"+query, session); out.Code != 400 {
			t.Fatalf("invalid query %q %d", query, out.Code)
		}
	}
	for _, path := range []string{"/graph/api/entities/" + first.ID + "?graph_limit=100", "/graph/api/schema?limit=100", "/graph/api/entities/invalid"} {
		if graphRequest(b, "GET", path, session).Code != 400 {
			t.Fatalf("unbounded path %s accepted", path)
		}
	}
	for _, header := range []string{"Origin", "Sec-Fetch-Site"} {
		r := httptest.NewRequest("GET", c.Origin+"/graph/api/entities", nil)
		r.AddCookie(session)
		value := "https://evil.test"
		if header == "Sec-Fetch-Site" {
			value = "cross-site"
		}
		r.Header.Set(header, value)
		out = httptest.NewRecorder()
		b.ServeHTTP(out, r)
		if out.Code != 403 {
			t.Fatal("cross-site API request accepted")
		}
	}
	r := httptest.NewRequest("GET", "https://evil.test/graph/auth/login", nil)
	out = httptest.NewRecorder()
	b.ServeHTTP(out, r)
	if out.Code != 403 {
		t.Fatal("foreign host accepted")
	}
	b.sessions[session.Value] = graphSession{expires: time.Now().Add(-time.Second)}
	if graphRequest(b, "GET", "/graph/api/session", session).Code != 401 {
		t.Fatal("expired session accepted")
	}
}
func TestGraphAssetsAndSessionCapacity(t *testing.T) {
	_, b, _ := graphFixture(t)
	for _, path := range []string{"/graph/", "/graph/share/", "/graph/assets/app.js", "/graph/assets/share-view.js", "/graph/assets/gift-view.js", "/graph/assets/home-view.js", "/graph/assets/quality-view.js", "/graph/assets/graph-layout.js", "/graph/assets/family-model.js", "/graph/assets/graph-state.js", "/graph/assets/graph-api.js", "/graph/assets/graph-editor.js", "/graph/assets/family-view.js", "/graph/assets/family-pdf.js", "/graph/assets/vendor/jspdf-4.2.1.umd.min.js", "/graph/assets/vendor/DejaVuSans.ttf", "/graph/assets/app.css", "/graph/assets/icon-16.png", "/graph/assets/icon-32.png", "/graph/assets/icon-180.png", "/graph/assets/icon-192.png", "/graph/assets/icon-512.png"} {
		out := graphRequest(b, "GET", path)
		if out.Code != 200 || out.Header().Get("Content-Security-Policy") == "" || out.Header().Get("Referrer-Policy") != "no-referrer" {
			t.Fatalf("asset %s %d", path, out.Code)
		}
		if strings.HasSuffix(path, ".png") && (out.Header().Get("Content-Type") != "image/png" || !bytes.HasPrefix(out.Body.Bytes(), []byte("\x89PNG\r\n\x1a\n"))) {
			t.Fatalf("invalid icon response %s", path)
		}
		if strings.HasSuffix(path, ".js") && out.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
			t.Fatalf("invalid script content type %s", path)
		}
		if strings.HasSuffix(path, ".ttf") && (out.Header().Get("Content-Type") != "font/ttf" || !bytes.HasPrefix(out.Body.Bytes(), []byte{0, 1, 0, 0})) {
			t.Fatalf("invalid PDF font response %s", path)
		}
	}
	if graphRequest(b, "GET", "/graph/assets/../../config.go").Code != 404 {
		t.Fatal("asset traversal")
	}
	for i := 0; i < 128; i++ {
		b.pending[memory.UUID()] = graphLogin{expires: time.Now().Add(time.Minute)}
	}
	if graphRequest(b, "GET", "/graph/auth/login").Code != 429 {
		t.Fatal("pending map is unbounded")
	}
}

func TestGraphWebConfigurationIsOptIn(t *testing.T) {
	t.Setenv("MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp")
	t.Setenv("MEMORY_OAUTH_ISSUER", "https://issuer.test/")
	t.Setenv("MEMORY_ALLOWED_SUBJECT", "owner")
	t.Setenv("MEMORY_STORE", "sqlite")
	t.Setenv("MEMORY_WEB_CLIENT_ID", "")
	t.Setenv("MEMORY_WEB_CLIENT_SECRET", "")
	c, err := Load()
	if err != nil || c.WebClientID != "" {
		t.Fatalf("disabled web config: %v", err)
	}
	_, handler, _, _ := fixture(t)
	if graphRequest(handler, "GET", "/graph/").Code != 404 {
		t.Fatal("web enabled without configuration")
	}
	t.Setenv("MEMORY_WEB_CLIENT_ID", "web-client")
	if _, err = Load(); err == nil {
		t.Fatal("partial web configuration accepted")
	}
	t.Setenv("MEMORY_WEB_CLIENT_SECRET", "secret")
	c, err = Load()
	if err != nil || c.WebClientID != "web-client" || c.WebClientSecret != "secret" {
		t.Fatal("complete web configuration rejected")
	}
	t.Setenv("MEMORY_WEB_CLIENT_ID", "")
	if _, err = Load(); err == nil {
		t.Fatal("secret without client accepted")
	}
}
