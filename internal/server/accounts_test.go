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
