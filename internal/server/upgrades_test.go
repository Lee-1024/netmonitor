package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeHostBindingAndTerminalStatus(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "db"), AdminToken: "admin", AgentTokens: map[string]string{"a": "agent-a", "b": "agent-b"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	request := func(method, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		return w
	}
	heartbeat := request("POST", "/api/v1/agent/heartbeat", "agent-a", `{"os":"linux","arch":"amd64"}`)
	if heartbeat.Code != 200 {
		t.Fatal(heartbeat.Body.String())
	}
	manifest := `{"version":"v1","os":"linux","arch":"amd64","url":"https://example.com/agent","sha256":"` + strings.Repeat("0", 64) + `","signature":"` + base64.StdEncoding.EncodeToString(make([]byte, 64)) + `"}`
	if w := request("POST", "/api/v1/releases", "admin", manifest); w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	restricted := strings.Replace(manifest, `"version":"v1"`, `"version":"v2","kernels":["5.4.0-216-generic"]`, 1)
	if got := request("POST", "/api/v1/releases", "admin", restricted); got.Code != 201 {
		t.Fatal(got.Body)
	}
	if got := request("POST", "/api/v1/upgrades", "admin", `{"host_id":"a","version":"v2"}`); got.Code != 409 {
		t.Fatal("missing kernel accepted", got.Body)
	}
	if got := request("POST", "/api/v1/agent/heartbeat", "agent-a", `{"os":"linux","arch":"amd64","kernel":"5.4.0-216-generic"}`); got.Code != 200 {
		t.Fatal(got.Body)
	}
	w := request("POST", "/api/v1/upgrades", "admin", `{"host_id":"a","version":"v2"}`)
	if w.Code != 201 {
		t.Fatal(w.Body.String())
	}
	var task upgrade
	_ = json.Unmarshal(w.Body.Bytes(), &task)
	if w = request("GET", "/api/v1/agent/upgrades?host_id=a", "agent-b", ""); w.Code != 403 {
		t.Fatal("不应读取其他主机任务")
	}
	if w = request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-b", `{"status":"succeeded"}`); w.Code != 404 {
		t.Fatal("不应修改其他主机任务")
	}
	if w = request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-a", `{"status":"rolled_back"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-a", `{"status":"failed"}`); w.Code != 409 {
		t.Fatal("回滚终态不应被失败覆盖")
	}
}
