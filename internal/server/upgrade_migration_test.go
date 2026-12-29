package server

import (
	"database/sql"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUpgradeMigrationAndClaimRace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("CREATE TABLE upgrades(id TEXT PRIMARY KEY,host_id TEXT NOT NULL,version TEXT NOT NULL,status TEXT NOT NULL,message TEXT NOT NULL,updated_at TEXT NOT NULL); INSERT INTO upgrades VALUES('old','host','v1','pending','','')")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	opts := PlatformOptions{DBPath: path, AdminToken: "admin", AgentTokens: map[string]string{"host": "agent"}}
	p, err := OpenPlatform(opts, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.db.Exec("INSERT INTO hosts VALUES('host',?,?);", time.Now().UTC().Format(time.RFC3339Nano), `{"os":"linux","arch":"amd64","status":"online"}`); err != nil {
		t.Fatal(err)
	}
	if _, err = p.db.Exec("INSERT INTO releases VALUES('v1',?)", `{"os":"linux","arch":"amd64","version":"v1"}`); err != nil {
		t.Fatal(err)
	}
	h := p.Handler()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/api/v1/agent/upgrades"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer agent")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := call("GET", "", ""); !strings.Contains(w.Body.String(), `"id":"old"`) {
		t.Fatal(w.Body)
	}
	if w := call("POST", "/old/status", `{"status":"failed"}`); w.Code != 200 {
		t.Fatal(w.Body)
	}
	if _, err = p.db.Exec("INSERT INTO upgrades(id,host_id,version,status,message,updated_at,expires_at) VALUES('new','host','v1','pending','','',?)", time.Now().UTC().Add(time.Hour).Format(taskTime)); err != nil {
		t.Fatal(err)
	}
	results := make(chan int, 8)
	for i := range 8 {
		go func() {
			w := call("POST", "/claim", fmt.Sprintf(`{"claim_id":"%032x"}`, i))
			if w.Code != 200 {
				t.Error(w.Body)
			}
			if strings.Contains(w.Body.String(), `"id":"new"`) {
				results <- i
			} else {
				results <- -1
			}
		}()
	}
	var winners []int
	for range 8 {
		if n := <-results; n >= 0 {
			winners = append(winners, n)
		}
	}
	if len(winners) != 1 {
		t.Fatal(winners)
	}
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	p, err = OpenPlatform(opts, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	h = p.Handler()
	if w := call("POST", "/claim", fmt.Sprintf(`{"claim_id":"%032x"}`, winners[0])); !strings.Contains(w.Body.String(), `"id":"new"`) {
		t.Fatal(w.Body)
	}
}
