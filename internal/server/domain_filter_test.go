package server

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestConnectionDNSDomain(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "events.db"), AdminToken: "admin-secret", AgentTokens: map[string]string{"host": "agent-secret"}, MaxEvents: 100}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = p.storeEvents(t.Context(), "host", []eventInput{
		{ID: "http", Kind: "connection_summary", Payload: json.RawMessage(`{"http_host":"www.baidu.com"}`)},
		{ID: "tcp", Kind: "connection_summary", Payload: json.RawMessage(`{"dns_candidates":[{"domain":"shared.test"},{"domain":"example.com"}]}`)},
		{ID: "dns", Kind: "dns_packet", Payload: json.RawMessage(`{"questions":[{"name":"example.com."}]}`)},
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q             string
		status, count int
	}{
		{"kind=connection_summary&dns_domain=Example.COM.", 200, 1},
		{"kind=connection_summary&dns_domain=baidu&dns_match=contains", 200, 1},
		{"kind=connection_summary&dns_domain=shared.test", 200, 1},
		{"kind=connection_summary&dns_domain=AMP&dns_match=contains", 200, 1},
		{"kind=connection_summary&dns_domain=zzz&dns_match=contains", 200, 0},
		{"kind=connection_summary&dns_domain=ample.com", 200, 0},
		{"kind=connection_summary&dns_domain=example.com&dns_phase=query", 400, 0},
		{"dns_domain=example.com", 200, 1},
	} {
		r := httptest.NewRequest("GET", "/api/v1/events?"+tc.q, nil)
		r.Header.Set("Authorization", "Bearer admin-secret")
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		var result struct{ Items []json.RawMessage }
		if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != tc.count {
			t.Errorf("%s: %d %s", tc.q, w.Code, w.Body.String())
		}
	}
}
