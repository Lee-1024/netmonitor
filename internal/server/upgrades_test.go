package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	const claim = "0123456789abcdef0123456789abcdef"
	poll := func(id string, expected bool) {
		t.Helper()
		w := request("POST", "/api/v1/agent/upgrades/claim", "agent-a", fmt.Sprintf(`{"claim_id":"%s"}`, id))
		if w.Code != 200 || strings.Contains(w.Body.String(), task.ID) != expected {
			t.Fatal(w.Code, w.Body)
		}
	}
	report := func(status string, revision, want int) {
		t.Helper()
		w := request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-a", fmt.Sprintf(`{"status":"%s","state_version":%d,"claim_id":"%s","invocation_id":"current"}`, status, revision, claim))
		if w.Code != want {
			t.Fatal(status, w.Code, w.Body)
		}
	}
	if w = request("GET", "/api/v1/agent/upgrades", "agent-a", ""); strings.Contains(w.Body.String(), task.ID) {
		t.Fatal("legacy bypass")
	}
	set := func(query string, value string) {
		t.Helper()
		if _, err := p.db.Exec(query, value); err != nil {
			t.Fatal(err)
		}
	}
	set("UPDATE upgrades SET not_before=?", time.Now().UTC().Add(time.Hour).Format(taskTime))
	poll(claim, false)
	set("UPDATE upgrades SET not_before=?", time.Now().UTC().Add(-time.Hour).Format(taskTime))
	set("UPDATE hosts SET last_seen=?", time.Now().UTC().Add(-time.Hour).Format(taskTime))
	poll(claim, false)
	set("UPDATE hosts SET last_seen=?", time.Now().UTC().Format(taskTime))
	if _, err = p.db.Exec("CREATE TRIGGER block_audit BEFORE INSERT ON audit BEGIN SELECT RAISE(ABORT,'audit disabled'); END"); err != nil {
		t.Fatal(err)
	}
	if got := request("POST", "/api/v1/agent/upgrades/claim", "agent-a", `{"claim_id":"`+claim+`"}`); got.Code != 500 {
		t.Fatal(got.Body)
	}
	var status string
	if err = p.db.QueryRow("SELECT status FROM upgrades WHERE id=?", task.ID).Scan(&status); err != nil || status != "pending" {
		t.Fatal(status, err)
	}
	if _, err = p.db.Exec("DROP TRIGGER block_audit"); err != nil {
		t.Fatal(err)
	}
	poll(claim, true)
	poll(claim, true)
	poll(strings.Repeat("f", 32), false)
	if got := request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-a", `{"status":"downloading","state_version":2,"claim_id":"ffffffffffffffffffffffffffffffff"}`); got.Code != 409 {
		t.Fatal(got.Body)
	}
	report("downloading", 1, 409)
	report("downloading", 2, 200)
	report("downloading", 2, 200)
	var count int
	if err = p.db.QueryRow("SELECT COUNT(*) FROM audit WHERE action='upgrade_status'").Scan(&count); err != nil || count != 2 {
		t.Fatal("duplicate audit", count, err)
	}
	set("UPDATE upgrades SET expires_at=?", time.Now().UTC().Add(-time.Second).Format(taskTime))
	report("switching", 3, 409)
	report("failed", 7, 200)
	if w = request("GET", "/api/v1/upgrades", "admin", ""); !strings.Contains(w.Body.String(), "expired") {
		t.Fatal(w.Body)
	}
	create := func() {
		w = request("POST", "/api/v1/upgrades", "admin", `{"host_id":"a","version":"v2"}`)
		if w.Code != 201 || json.Unmarshal(w.Body.Bytes(), &task) != nil {
			t.Fatal(w.Body)
		}
		poll(claim, true)
		report("switching", 3, 200)
		poll(claim, false)
		report("downloading", 2, 409)
		report("verifying", 4, 200)
	}
	create()
	report("succeeded", 7, 409)
	report("confirmed", 5, 409)
	if w = request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-a", `{"status":"rolled_back","state_version":7,"claim_id":"`+claim+`"}`); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	if w = request("POST", "/api/v1/agent/upgrades/"+task.ID+"/status", "agent-a", `{"status":"failed"}`); w.Code != 409 {
		t.Fatal("回滚终态不应被失败覆盖")
	}
	report("failed", 7, 409)
	create()
	request("POST", "/api/v1/agent/heartbeat", "agent-a", healthyReport)
	set("UPDATE upgrades SET expires_at=?", time.Now().UTC().Add(-time.Minute).Format(taskTime))
	report("confirmed", 5, 200)
	report("succeeded", 7, 200)
	report("succeeded", 7, 200)
	report("rolled_back", 7, 409)

}
