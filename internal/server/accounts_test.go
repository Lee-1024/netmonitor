package server

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestAccountSessionLifecycle(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{
		DBPath: filepath.Join(t.TempDir(), "test.db"), Accounts: true,
		BootstrapPassword: "test-password-12", AdminToken: "legacy",
		AgentTokens: map[string]string{"host": "agent"},
	}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	handler := p.Handler()
	request := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer legacy")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/api/v1/users", "", nil); w.Code != 401 {
		t.Fatalf("账号模式应拒绝旧管理令牌，状态 %d", w.Code)
	}
	login := request("POST", "/api/v1/login", `{"username":"admin","password":"test-password-12"}`, nil)
	cookies := login.Result().Cookies()
	if login.Code != 200 || len(cookies) != 1 || !cookies[0].HttpOnly {
		t.Fatalf("登录失败，状态 %d", login.Code)
	}
	cookie := cookies[0]
	if w := request("POST", "/api/v1/users", `{"username":"operator","password":"another-test-password"}`, cookie); w.Code != 201 {
		t.Fatalf("无法添加账号，状态 %d", w.Code)
	}
	if w := request("POST", "/api/v1/logout", "", cookie); w.Code != 204 {
		t.Fatalf("退出失败，状态 %d", w.Code)
	}
	if w := request("GET", "/api/v1/users", "", cookie); w.Code != 401 {
		t.Fatalf("退出后旧会话仍可使用，状态 %d", w.Code)
	}
}

func TestRoleExportAndAudit(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "test.db"), Accounts: true, BootstrapPassword: "test-password-12", AgentTokens: map[string]string{"host": "agent"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	h := p.Handler()
	call := func(cookie *http.Cookie, method, path, body string, want int) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/"+path, strings.NewReader(body))
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s got %d want %d: %s", path, w.Code, want, w.Body.String())
		}
		return w
	}
	login := func(name string) *http.Cookie {
		return call(nil, "POST", "login", `{"username":"`+name+`","password":"test-password-12"}`, 200).Result().Cookies()[0]
	}
	admin := login("admin")
	call(admin, "POST", "users", `{"username":"bad","password":"test-password-12","role":"root"}`, 400)
	call(admin, "POST", "users", `{"username":"reader","password":"test-password-12"}`, 201)
	call(admin, "POST", "users", `{"username":"review","password":"test-password-12","role":"analyst"}`, 201)
	reader, review := login("reader"), login("review")
	for _, cookie := range []*http.Cookie{reader, review} {
		call(cookie, "GET", "events", "", 200)
		call(cookie, "GET", "users", "", 403)
		call(cookie, "POST", "upgrades", "{}", 403)
		call(cookie, "PUT", "agent-config?host_id=host", "{}", 403)
	}
	call(reader, "GET", "events?export=json", "", 403)
	for _, q := range []string{"unknown=x", "limit=1&limit=2", "from=2026-01-01T00:00:00Z&to=2026-03-01T00:00:00Z", "export=invalid"} {
		call(review, "GET", "events?"+q, "", 400)
	}
	w := call(review, "GET", "events?export=json&q=private-keyword", "", 200)
	if w.Header().Get("Content-Disposition") == "" {
		t.Fatal("missing attachment")
	}
	var count int
	var object string
	if err = p.db.QueryRow("SELECT count(*),max(object) FROM audit WHERE action='events_export'").Scan(&count, &object); err != nil || count != 1 || !strings.Contains(object, "review") || strings.Contains(object, "private-keyword") {
		t.Fatal(count, object, err)
	}
	if _, err = p.db.Exec("DROP TABLE audit"); err != nil {
		t.Fatal(err)
	}
	call(admin, "GET", "events?export=json", "", 500)
}
