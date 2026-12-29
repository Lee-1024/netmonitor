package server

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"netmonitor/internal/updater"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const healthyReport = `{"version":"v2","status":"online","capabilities":{"invocation_id":"current","queue_self_check":true,"modules":{"tcp_state":{"status":"active"},"tcp_accept":{"status":"active"},"tcp_bytes":{"status":"active"},"packet":{"status":"active"},"process":{"status":"active"}}}}`

func TestUpgradeHeartbeat(t *testing.T) {
	now := time.Now().UTC()
	for _, tc := range []struct {
		replace, with string
		age           time.Duration
	}{
		{"active", "failed", 0}, {"true", "false", 0}, {"v2", "v1", 0}, {"online", "stopped", 0}, {"current", "", 0}, {"packet", "unknown", 0}, {"", "", 46 * time.Second}, {"", "", -time.Second},
	} {
		if assessHeartbeat("v2", now.Add(-tc.age).Format(time.RFC3339Nano), strings.Replace(healthyReport, tc.replace, tc.with, 1), now).Ready {
			t.Fatal(tc)
		}
	}
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "health.db"), AdminToken: "admin", AgentTokens: map[string]string{"a": "one", "b": "two"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err = p.db.Exec("INSERT INTO upgrades(id,host_id,version,status,message,updated_at) VALUES('task','a','v2','verifying','','')"); err != nil {
		t.Fatal(err)
	}
	h := p.Handler()
	request := func(method, path, token, body string, code int) []byte {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1/agent/"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != code {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.Bytes()
	}
	request("POST", "heartbeat", "one", healthyReport, 200)
	path := "upgrades/task/health"
	request("GET", path, "two", "", 404)
	request("GET", path, "admin", "", 401)
	var health updater.Health
	if err = json.Unmarshal(request("GET", path, "one", "", 200), &health); err != nil || !health.Ready || health.Invocation != "current" {
		t.Fatal(health, err)
	}
	request("POST", "upgrades/task/status", "one", `{"status":"failed"}`, 200)
	request("GET", path, "one", "", 409)
}
