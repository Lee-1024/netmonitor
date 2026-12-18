package server

import (
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func TestProcessFiltersMatchSameParticipant(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "events.db"), AdminToken: "admin-secret", AgentTokens: map[string]string{"host": "agent-secret"}, MaxEvents: 100}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for kind, payload := range map[string]string{
		"connection_summary": `{"initiator":{"pid":42,"comm":"curl","process_key":"a"},"receiver":{"pid":55,"comm":"server","process_key":"b"}}`,
		"tcp_snapshot":       `{"owners":[{"pid":42,"comm":"new","process_key":"c"},{"pid":55,"comm":"server","process_key":"b"}]}`,
		"udp_flow":           `{"owner_candidates":[{"pid":42,"comm":"new","process_key":"c"}]}`,
		"tcp_accept":         `{"pid":55,"comm":"server","process_key":"b"}`,
	} {
		if err := p.storeEvents(t.Context(), "host", []eventInput{{ID: kind, Kind: kind, Payload: json.RawMessage(payload)}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		key, process string
		want         int
	}{
		{"a", "55", 0}, {"b", "curl", 0}, {"b", "42", 0}, {"c", "server", 0}, {"c", "42", 2}, {"a", "42", 1}, {"", "42", 3}, {"", "server", 3}, {"b", "", 3}, {"a", "new", 0},
	} {
		rows, _, err := p.queryEvents(t.Context(), [2]time.Time{}, map[string]string{"process_key": tc.key, "process": tc.process}, nil, 0, "", 10)
		if err != nil || len(rows) != tc.want {
			t.Errorf("%+v: got %d, err %v", tc, len(rows), err)
		}
	}
}
