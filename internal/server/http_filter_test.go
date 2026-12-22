package server

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestHTTPAnalysis(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "events.db"), AdminToken: "admin-secret", AgentTokens: map[string]string{"host": "agent-secret"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	const id = "0123456789abcdef0123456789abcdef"
	if err = p.storeEvents(t.Context(), "host", []eventInput{
		{ID: "a", Kind: "http_request", Payload: json.RawMessage(`{"request_id":"` + id + `"}`)},
		{ID: "b", Kind: "http_response", Payload: json.RawMessage(`{"request_id":"` + id + `","status":404}`)},
		{ID: "c", Kind: "http_response", Payload: json.RawMessage(`{"host":"` + id + `","status":200}`)},
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query       string
		code, count int
	}{
		{"request_id=" + id, 200, 2}, {"request_id=bad", 400, 0}, {"http_status=404", 200, 1}, {"http_status=600", 400, 0}, {"http_status=200&request_id=" + id, 200, 0},
	} {
		r := httptest.NewRequest("GET", "/api/v1/events?"+tc.query, nil)
		r.Header.Set("Authorization", "Bearer admin-secret")
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		var result struct{ Items []json.RawMessage }
		if w.Code != tc.code || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Items) != tc.count {
			t.Errorf("%s: %d %s", tc.query, w.Code, w.Body.String())
		}
	}
}
